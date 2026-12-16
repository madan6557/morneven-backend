import { Router } from 'express';
import { AccountStatus, EntityType, MediaType, Prisma } from '@prisma/client';
import { z } from 'zod';
import { auth, allow, canModerateDiscussion, canWriteGallery, isDelegatedBotContent } from '../../middleware/auth.js';
import { interactionRoute } from '../content-authorship/router.js';
import { markAiPlaceholder, verifiedInteraction } from '../content-authorship/service.js';
import { prisma } from '../../config/prisma.js';
import { fail, ok } from '../../utils/response.js';
import { getSearchQuery, paginated, parseIds, parsePagination } from '../../utils/pagination.js';
import { publicAuthor, dateOnly, serializeGalleryItem } from '../../utils/serializers.js';
import { writeAudit } from '../../utils/audit.js';
import { cleanupUnreferencedStoragePaths, collectGalleryStoragePathSet, diffStoragePaths } from '../../utils/storage-cleanup.js';
import { appendSyncChange } from '../sync/service.js';
import {
  engagementFor,
  loadContentMetrics,
  loadViewerEngagement,
  metricFor,
  recordContentView,
  viewIdentityFromRequest,
  setGalleryReaction
} from '../../utils/content-metrics.js';

export const galleryRouter = Router();

const gallerySchema = z.object({
  type: z.enum(['image', 'video']).default('image'),
  title: z.string().min(1).max(160),
  thumbnail: z.string().optional().default(''),
  mediaUrl: z.string().optional().nullable(),
  videoUrl: z.string().optional(),
  caption: z.string().min(1),
  tags: z.array(z.string()).optional().default([]),
  date: z.string().optional(),
  uploadedBy: z.string().optional()
});

const galleryUpdateSchema = gallerySchema.partial();

const serializeComments = (
  comments: Prisma.CommentGetPayload<{ include: { author: typeof publicAuthor; replies: { include: { author: typeof publicAuthor } } } }>[]
) =>
  comments.map((comment) => ({
    id: comment.id,
    author: comment.author.accountStatus === AccountStatus.deleted ? 'Deleted User' : comment.author.username,
    text: comment.text,
    date: dateOnly(comment.createdAt),
    mentions: [],
    replies: comment.replies.map((reply) => ({
      id: reply.id,
      author: reply.author.accountStatus === AccountStatus.deleted ? 'Deleted User' : reply.author.username,
      text: reply.text,
      date: dateOnly(reply.createdAt),
      mentions: []
    }))
  }));

const respondWithGalleryDetail = async (res: Parameters<typeof ok>[0], id: string, viewerId?: string) => {
  const item = await prisma.galleryItem.findUnique({
    where: { id },
    include: { tags: true, uploader: publicAuthor }
  });
  if (!item) return fail(res, 404, 'Gallery item not found', 'NOT_FOUND');
  const key = { entityType: EntityType.gallery, entityId: item.id };
  const [comments, metrics, engagement] = await Promise.all([
    prisma.comment.findMany({
      where: { entityType: EntityType.gallery, entityId: item.id },
      include: { author: publicAuthor, replies: { include: { author: publicAuthor }, orderBy: { createdAt: 'desc' } } },
      orderBy: { createdAt: 'desc' }
    }),
    loadContentMetrics([key]),
    loadViewerEngagement([key], viewerId)
  ]);
  return ok(res, serializeGalleryItem(item, serializeComments(comments), metricFor(metrics, key), engagementFor(engagement, key)));
};

galleryRouter.get('/', auth, async (req, res) => {
  const ids = parseIds(req.query.ids);
  const { page, pageSize, skip, take } = parsePagination(req, { pageSize: 24, maxPageSize: 100 });
  const q = getSearchQuery(req);
  const type = req.query.type && req.query.type !== 'All' ? String(req.query.type) : undefined;
  const uploadedBy = req.query.uploadedBy ? String(req.query.uploadedBy) : undefined;

  const where: Prisma.GalleryItemWhereInput = {
    ...(ids.length ? { id: { in: ids } } : {}),
    ...(type ? { type: type === 'video' ? MediaType.video : MediaType.image } : { type: { in: [MediaType.image, MediaType.video] } }),
    ...(uploadedBy ? { uploader: { username: uploadedBy } } : {}),
    ...(q
      ? {
          OR: [
            { title: { contains: q, mode: 'insensitive' } },
            { caption: { contains: q, mode: 'insensitive' } },
            { tags: { some: { tag: { contains: q, mode: 'insensitive' } } } }
          ]
        }
      : {})
  };

  const orderBy =
    req.query.sort === 'oldest'
      ? { uploadDate: 'asc' as const }
      : req.query.sort === 'title'
        ? { title: 'asc' as const }
        : { uploadDate: 'desc' as const };

  const [items, total] = await Promise.all([
    prisma.galleryItem.findMany({ where, include: { tags: true, uploader: publicAuthor }, orderBy, skip, take }),
    prisma.galleryItem.count({ where })
  ]);
  const keys = items.map((item) => ({ entityType: EntityType.gallery, entityId: item.id }));
  const [metrics, engagement] = await Promise.all([
    loadContentMetrics(keys),
    loadViewerEngagement(keys, req.user?.id)
  ]);
  return ok(
    res,
    paginated(
      items.map((item) =>
        serializeGalleryItem(
          item,
          [],
          metricFor(metrics, { entityType: EntityType.gallery, entityId: item.id }),
          engagementFor(engagement, { entityType: EntityType.gallery, entityId: item.id })
        )
      ),
      page,
      pageSize,
      total
    )
  );
});

galleryRouter.get('/:id', auth, async (req, res) => {
  const item = await prisma.galleryItem.findUnique({
    where: { id: req.params.id },
    include: { tags: true, uploader: publicAuthor }
  });
  if (!item) return fail(res, 404, 'Gallery item not found', 'NOT_FOUND');
  const [metric, comments, engagement] = await Promise.all([
    recordContentView(EntityType.gallery, item.id, viewIdentityFromRequest(req)),
    prisma.comment.findMany({
      where: { entityType: EntityType.gallery, entityId: item.id },
      include: { author: publicAuthor, replies: { include: { author: publicAuthor }, orderBy: { createdAt: 'desc' } } },
      orderBy: { createdAt: 'desc' }
    }),
    loadViewerEngagement([{ entityType: EntityType.gallery, entityId: item.id }], req.user?.id)
  ]);
  return ok(
    res,
    serializeGalleryItem(
      item,
      serializeComments(comments),
      metric,
      engagementFor(engagement, { entityType: EntityType.gallery, entityId: item.id })
    )
  );
});

galleryRouter.post('/:id/reaction', auth, interactionRoute(async (req, res) => {
  const item = await prisma.galleryItem.findUnique({ where: { id: req.params.id } });
  if (!item) return fail(res, 404, 'Gallery item not found', 'NOT_FOUND');

  const parsed = z.object({ reaction: z.enum(['like', 'dislike']).nullable() }).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const metric = await verifiedInteraction({ entityType: 'gallery', entityId: item.id },
    db => setGalleryReaction(req.user!.id, item.id, parsed.data.reaction, db));
  return ok(res, {
    views: metric.views,
    likes: metric.likes,
    dislikes: metric.dislikes,
    viewerReaction: parsed.data.reaction
  });
}));

galleryRouter.post('/', auth, allow(canWriteGallery), async (req, res) => {
  const parsed = gallerySchema.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const item = await prisma.$transaction(async (tx) => {
    const next = await tx.galleryItem.create({
      data: {
        type: parsed.data.type === 'video' ? MediaType.video : MediaType.image,
        title: parsed.data.title,
        thumbnail: parsed.data.thumbnail,
        mediaUrl: parsed.data.mediaUrl || null,
        videoUrl: parsed.data.videoUrl,
        caption: parsed.data.caption,
        uploadDate: parsed.data.date ? new Date(parsed.data.date) : new Date(),
        uploadedBy: req.user!.id,
        tags: { create: parsed.data.tags.map((tag) => ({ tag })) }
      },
      include: { tags: true, uploader: publicAuthor }
    });
    await tx.contentMetric.create({
      data: { id: `metric-${EntityType.gallery}-${next.id}`, entityType: EntityType.gallery, entityId: next.id }
    });
    if (isDelegatedBotContent(req)) await markAiPlaceholder(tx, { entityType: 'gallery', entityId: next.id });
    await appendSyncChange(tx, { entity: 'gallery', id: next.id, action: 'upsert', record: serializeGalleryItem(next), actorId: req.user!.id });
    await writeAudit(tx, { actor: req.user!.username, action: 'gallery.create', entity: 'GalleryItem', entityId: next.id });
    return next;
  });
  return res.status(201).json({ success: true, data: serializeGalleryItem(item) });
});

galleryRouter.put('/:id', auth, async (req, res) => {
  const item = await prisma.galleryItem.findUnique({ where: { id: req.params.id } });
  if (!item) return fail(res, 404, 'Not found', 'NOT_FOUND');
  if (!(req.user!.level === 7 || item.uploadedBy === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');

  const parsed = galleryUpdateSchema.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());
  const previousPaths = collectGalleryStoragePathSet(item);

  const updated = await prisma.$transaction(async (tx) => {
    if (parsed.data.tags) {
      await tx.galleryTag.deleteMany({ where: { galleryItemId: req.params.id } });
      await tx.galleryTag.createMany({
        data: parsed.data.tags.map((tag) => ({ galleryItemId: req.params.id, tag }))
      });
    }

    const next = await tx.galleryItem.update({
      where: { id: req.params.id },
      data: {
        ...(parsed.data.type ? { type: parsed.data.type === 'video' ? MediaType.video : MediaType.image } : {}),
        ...(parsed.data.title !== undefined ? { title: parsed.data.title } : {}),
        ...(parsed.data.thumbnail !== undefined ? { thumbnail: parsed.data.thumbnail } : {}),
        ...(parsed.data.mediaUrl !== undefined ? { mediaUrl: parsed.data.mediaUrl || null } : {}),
        ...(parsed.data.videoUrl !== undefined ? { videoUrl: parsed.data.videoUrl } : {}),
        ...(parsed.data.caption !== undefined ? { caption: parsed.data.caption } : {}),
        ...(parsed.data.date !== undefined ? { uploadDate: new Date(parsed.data.date) } : {})
      },
      include: { tags: true, uploader: publicAuthor }
    });
    if (isDelegatedBotContent(req)) await markAiPlaceholder(tx, { entityType: 'gallery', entityId: next.id });
    await appendSyncChange(tx, { entity: 'gallery', id: next.id, action: 'upsert', record: serializeGalleryItem(next), actorId: req.user!.id });
    await writeAudit(tx, { actor: req.user!.username, action: 'gallery.update', entity: 'GalleryItem', entityId: next.id });
    return next;
  });

  await cleanupUnreferencedStoragePaths(diffStoragePaths(previousPaths, collectGalleryStoragePathSet(updated)));
  return ok(res, serializeGalleryItem(updated));
});

galleryRouter.delete('/:id', auth, async (req, res) => {
  const item = await prisma.galleryItem.findUnique({ where: { id: req.params.id } });
  if (!item) return fail(res, 404, 'Not found', 'NOT_FOUND');
  if (!(req.user!.level === 7 || item.uploadedBy === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');
  const previousPaths = collectGalleryStoragePathSet(item);
  await prisma.$transaction(async (tx) => {
    await tx.comment.deleteMany({ where: { entityType: EntityType.gallery, entityId: req.params.id } });
    await tx.contentReaction.deleteMany({ where: { entityType: EntityType.gallery, entityId: req.params.id } });
    await tx.contentMetric.deleteMany({ where: { entityType: EntityType.gallery, entityId: req.params.id } });
    await tx.contentLayout.deleteMany({ where: { entityId: req.params.id, kind: 'gallery' } });
    await tx.galleryItem.delete({ where: { id: req.params.id } });
    await tx.contentAuthorship.deleteMany({ where: { entityType: 'gallery', entityId: req.params.id } });
    await appendSyncChange(tx, { entity: 'gallery', id: req.params.id, action: 'delete', record: null, actorId: req.user!.id });
    await writeAudit(tx, { actor: req.user!.username, action: 'gallery.delete', entity: 'GalleryItem', entityId: req.params.id });
  });
  await cleanupUnreferencedStoragePaths(previousPaths);
  return ok(res, { deleted: true });
});

galleryRouter.post('/:id/comments', auth, interactionRoute(async (req, res) =>
  {
    const target = await prisma.galleryItem.findUnique({ where: { id: req.params.id }, select: { id: true } });
    if (!target) return fail(res, 404, 'Gallery item not found', 'NOT_FOUND');
    if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Comment text is required', 'VALIDATION_ERROR');
    await verifiedInteraction({ entityType: 'gallery', entityId: req.params.id }, db => db.comment.create({
      data: { entityType: EntityType.gallery, entityId: req.params.id, authorId: req.user!.id, text: String(req.body.text).trim() }
    }));
    return respondWithGalleryDetail(res, req.params.id, req.user?.id);
  }
));

galleryRouter.post('/:id/comments/:commentId/replies', auth, interactionRoute(async (req, res) =>
  {
    const comment = await prisma.comment.findFirst({
      where: { id: req.params.commentId, entityType: EntityType.gallery, entityId: req.params.id }
    });
    if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');
    if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Reply text is required', 'VALIDATION_ERROR');
    await verifiedInteraction({ entityType: 'gallery', entityId: req.params.id }, db => db.reply.create({
      data: { commentId: req.params.commentId, authorId: req.user!.id, text: String(req.body.text).trim() }
    }));
    return respondWithGalleryDetail(res, req.params.id, req.user?.id);
  }
));

galleryRouter.put('/:id/comments/:commentId', auth, interactionRoute(async (req, res) => {
  const comment = await prisma.comment.findFirst({
    where: { id: req.params.commentId, entityType: EntityType.gallery, entityId: req.params.id }
  });
  if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');
  if (comment.authorId !== req.user!.id) return fail(res, 403, 'Only the comment owner can edit this discussion item', 'FORBIDDEN');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Comment text is required', 'VALIDATION_ERROR');
  await verifiedInteraction({ entityType: 'gallery', entityId: req.params.id }, db =>
    db.comment.update({ where: { id: comment.id }, data: { text: String(req.body.text).trim() } }));
  return respondWithGalleryDetail(res, req.params.id, req.user?.id);
}));

galleryRouter.delete('/:id/comments/:commentId', auth, async (req, res) => {
  const comment = await prisma.comment.findFirst({
    where: { id: req.params.commentId, entityType: EntityType.gallery, entityId: req.params.id }
  });
  if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');
  if (!(canModerateDiscussion(req.user!) || comment.authorId === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');
  await prisma.comment.delete({ where: { id: comment.id } });
  return respondWithGalleryDetail(res, req.params.id, req.user?.id);
});

galleryRouter.put('/:id/comments/:commentId/replies/:replyId', auth, interactionRoute(async (req, res) => {
  const reply = await prisma.reply.findUnique({ where: { id: req.params.replyId }, include: { comment: true } });
  if (!reply || reply.comment.entityType !== EntityType.gallery || reply.comment.entityId !== req.params.id || reply.commentId !== req.params.commentId) {
    return fail(res, 404, 'Reply not found', 'NOT_FOUND');
  }
  if (reply.authorId !== req.user!.id) return fail(res, 403, 'Only the reply owner can edit this discussion item', 'FORBIDDEN');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Reply text is required', 'VALIDATION_ERROR');
  await verifiedInteraction({ entityType: 'gallery', entityId: req.params.id }, db =>
    db.reply.update({ where: { id: reply.id }, data: { text: String(req.body.text).trim() } }));
  return respondWithGalleryDetail(res, req.params.id, req.user?.id);
}));

galleryRouter.delete('/:id/comments/:commentId/replies/:replyId', auth, async (req, res) => {
  const reply = await prisma.reply.findUnique({ where: { id: req.params.replyId }, include: { comment: true } });
  if (!reply || reply.comment.entityType !== EntityType.gallery || reply.comment.entityId !== req.params.id || reply.commentId !== req.params.commentId) {
    return fail(res, 404, 'Reply not found', 'NOT_FOUND');
  }
  if (!(canModerateDiscussion(req.user!) || reply.authorId === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');
  await prisma.reply.delete({ where: { id: reply.id } });
  return respondWithGalleryDetail(res, req.params.id, req.user?.id);
});
