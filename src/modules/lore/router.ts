import { EntityType, MediaType, Prisma } from '@prisma/client';
import { Router } from 'express';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { auth, canModerateDiscussion, canWriteLore, isDelegatedBotContent } from '../../middleware/auth.js';
import { interactionRoute } from '../content-authorship/router.js';
import { markAiPlaceholder, verifiedInteraction } from '../content-authorship/service.js';
import { writeAudit } from '../../utils/audit.js';
import { normalizeLoreMetadata } from '../../utils/lore-contract.js';
import { getSearchQuery, paginated, parseIds, parsePagination } from '../../utils/pagination.js';
import { fail, ok } from '../../utils/response.js';
import { publicAuthor, categoryToEntityType, serializeDiscussionComments, serializeLoreItem } from '../../utils/serializers.js';
import { forReader, hasLockedNotice, LOCKED_COPY_MESSAGE, readableMatches } from '../../utils/restricted-lore.js';
import { cleanupUnreferencedStoragePaths, collectLoreStoragePathSet, diffStoragePaths } from '../../utils/storage-cleanup.js';
import { appendSyncChange } from '../sync/service.js';
import {
  engagementFor,
  loadContentMetrics,
  loadViewerEngagement,
  metricFor,
  recordContentView,
  setLoreStar,
  viewIdentityFromRequest
} from '../../utils/content-metrics.js';

export const loreRouter = Router();

type LoreDocInput = { type?: string; url?: string; thumbnail?: string; caption?: string; date?: string };

const resolveCategory = (category: string) => categoryToEntityType(category);
const isNameTraitSearch = (value: unknown) => value === 'name-traits';
const likePattern = (value: string) => `%${value.replace(/[\\%_]/g, '\\$&')}%`;

const findTraitMatchedIds = async (entityType: EntityType, q: string) => {
  if (entityType !== EntityType.character || !q.trim()) return [];
  const rows = await prisma.$queryRaw<Array<{ id: string }>>(Prisma.sql`
    SELECT id
    FROM "LoreItem"
    WHERE category::text = ${entityType}
      AND EXISTS (
        SELECT 1
        FROM jsonb_array_elements_text(
          CASE
            WHEN jsonb_typeof(metadata->'traits') = 'array' THEN metadata->'traits'
            ELSE '[]'::jsonb
          END
        ) AS trait(value)
        WHERE trait.value ILIKE ${likePattern(q)} ESCAPE '\'
      )
  `);
  return rows.map((row) => row.id);
};

const loadDocs = async (items: Array<{ id: string }>) => {
  const docs = await prisma.entityDoc.findMany({ where: { entityId: { in: items.map((item) => item.id) } } });
  const grouped = new Map<string, typeof docs>();
  for (const doc of docs) {
    const key = `${doc.entityType}:${doc.entityId}`;
    grouped.set(key, [...(grouped.get(key) ?? []), doc]);
  }
  return grouped;
};

const loadDiscussionComments = async (entityType: EntityType, entityId: string) =>
  prisma.comment.findMany({
    where: { entityType, entityId },
    include: { author: publicAuthor, replies: { include: { author: publicAuthor }, orderBy: { createdAt: 'desc' } } },
    orderBy: { createdAt: 'desc' }
  });

const persistDocs = async (
  tx: Prisma.TransactionClient,
  entityType: EntityType,
  entityId: string,
  docs: LoreDocInput[] | undefined
) => {
  if (!docs) return;
  await tx.entityDoc.deleteMany({ where: { entityType, entityId } });
  if (!docs.length) return;
  await tx.entityDoc.createMany({
    data: docs.map((doc) => ({
      entityType,
      entityId,
      type: doc.type === 'video' ? MediaType.video : doc.type === 'file' ? MediaType.file : MediaType.image,
      url: doc.url ?? '',
      thumbnail: doc.thumbnail ?? null,
      caption: doc.caption ?? '',
      date: doc.date ?? null
    }))
  });
};

const loadLoreDetail = async (entityType: EntityType, id: string) => {
  const item = await prisma.loreItem.findFirst({ where: { id, category: entityType } });
  if (!item) return null;
  const [docs, discussions] = await Promise.all([
    prisma.entityDoc.findMany({ where: { entityType, entityId: item.id } }),
    loadDiscussionComments(entityType, item.id)
  ]);
  return { item, docs, discussions };
};

const respondWithLoreDetail = async (
  res: Parameters<typeof ok>[0],
  entityType: EntityType,
  id: string,
  viewer: Express.Request['user']
) => {
  const detail = await loadLoreDetail(entityType, id);
  if (!detail) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');
  const key = { entityType, entityId: id };
  const [metrics, engagement] = await Promise.all([loadContentMetrics([key]), loadViewerEngagement([key], viewer!.id)]);
  return ok(res, forReader(
    serializeLoreItem(detail.item, detail.docs, detail.discussions, metricFor(metrics, key), engagementFor(engagement, key)),
    viewer!.level
  ));
};

loreRouter.get('/:category', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');

  const ids = parseIds(req.query.ids);
  const { page, pageSize, skip, take } = parsePagination(req, { pageSize: 24, maxPageSize: 100 });
  const q = getSearchQuery(req);
  const nameTraitSearch = entityType === EntityType.character && isNameTraitSearch(req.query.searchScope);
  const traitMatchedIds = nameTraitSearch ? await findTraitMatchedIds(entityType, q) : [];
  const readableIds = q && !nameTraitSearch
    ? readableMatches(await prisma.loreItem.findMany({
        where: { category: entityType, fullDesc: { contains: q, mode: 'insensitive' } }, select: { id: true, fullDesc: true }
      }), q, req.user!.level)
    : [];
  const searchOr: Prisma.LoreItemWhereInput[] = nameTraitSearch
    ? [
        { name: { contains: q, mode: 'insensitive' } },
        ...(traitMatchedIds.length ? [{ id: { in: traitMatchedIds } }] : [])
      ]
    : [
        { name: { contains: q, mode: 'insensitive' } },
        { type: { contains: q, mode: 'insensitive' } },
        { shortDesc: { contains: q, mode: 'insensitive' } },
        { id: { in: readableIds } }
      ];
  const where: Prisma.LoreItemWhereInput = {
    category: entityType,
    ...(ids.length ? { id: { in: ids } } : {}),
    ...(q
      ? {
          OR: searchOr
        }
      : {})
  };
  const orderBy = req.query.sort === 'name-desc' ? { name: 'desc' as const } : { name: 'asc' as const };

  const [items, total] = await Promise.all([
    prisma.loreItem.findMany({ where, orderBy, skip, take }),
    prisma.loreItem.count({ where })
  ]);
  const keys = items.map((item) => ({ entityType: item.category, entityId: item.id }));
  const [docs, metrics, engagement] = await Promise.all([
    loadDocs(items),
    loadContentMetrics(keys),
    loadViewerEngagement(keys, req.user?.id)
  ]);

  return ok(
    res,
    paginated(
      items.map((item) =>
        forReader(serializeLoreItem(
          item,
          docs.get(`${item.category}:${item.id}`) ?? [],
          undefined,
          metricFor(metrics, { entityType: item.category, entityId: item.id }),
          engagementFor(engagement, { entityType: item.category, entityId: item.id })
        ), req.user!.level)
      ),
      page,
      pageSize,
      total
    )
  );
});

loreRouter.get('/:category/:id', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const target = await prisma.loreItem.findFirst({ where: { id: req.params.id, category: entityType }, select: { id: true } });
  if (!target) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');
  await recordContentView(entityType, req.params.id, viewIdentityFromRequest(req));
  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
});

loreRouter.post('/:category/:id/star', auth, interactionRoute(async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const target = await prisma.loreItem.findFirst({ where: { id: req.params.id, category: entityType }, select: { id: true } });
  if (!target) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');

  const parsed = z.object({ starred: z.boolean() }).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const metric = await verifiedInteraction({ entityType, entityId: req.params.id },
    db => setLoreStar(req.user!.id, entityType, req.params.id, parsed.data.starred, db));
  return ok(res, {
    views: metric.views,
    stars: metric.stars,
    viewerStarred: parsed.data.starred
  });
}));

loreRouter.post('/:category', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  if (!canWriteLore(req.user!, req.params.category)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');

  const docs = Array.isArray(req.body.docs) ? (req.body.docs as LoreDocInput[]) : [];
  const name = req.body.name ?? req.body.title;
  if (!name || !req.body.shortDesc || !req.body.fullDesc) {
    return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', {
      fieldErrors: { name: ['name or title is required'], shortDesc: ['Required'], fullDesc: ['Required'] }
    });
  }

  const created = await prisma.$transaction(async (tx) => {
    const lore = await tx.loreItem.create({
      data: {
        name,
        category: entityType,
        creatorId: req.user!.id,
        type: req.body.type ?? req.body.category ?? req.body.classification ?? null,
        thumbnail: req.body.thumbnail ?? '',
        shortDesc: req.body.shortDesc,
        fullDesc: req.body.fullDesc,
        metadata: normalizeLoreMetadata(entityType, req.body as Record<string, unknown>) as Prisma.InputJsonObject
      }
    });

    await persistDocs(tx, entityType, lore.id, docs);
    if (isDelegatedBotContent(req)) await markAiPlaceholder(tx, { entityType, entityId: lore.id });
    await tx.contentMetric.create({
      data: { id: `metric-${entityType}-${lore.id}`, entityType, entityId: lore.id }
    });
    const syncDocs = await tx.entityDoc.findMany({ where: { entityType, entityId: lore.id } });
    await appendSyncChange(tx, {
      entity: 'lore',
      id: lore.id,
      action: 'upsert',
      record: { ...serializeLoreItem(lore, syncDocs), loreCategory: req.params.category },
      actorId: req.user!.id
    });
    await writeAudit(tx, { actor: req.user!.username, action: 'lore.create', entity: 'LoreItem', entityId: lore.id });
    return lore;
  });

  const entityDocs = await prisma.entityDoc.findMany({ where: { entityType, entityId: created.id } });
  return res.status(201).json({ success: true, data: forReader(serializeLoreItem(created, entityDocs), req.user!.level) });
});

loreRouter.put('/:category/:id', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  if (!canWriteLore(req.user!, req.params.category)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');
  if (hasLockedNotice(req.body.fullDesc)) return fail(res, 409, LOCKED_COPY_MESSAGE, 'LOCKED_COPY');

  const existing = await prisma.loreItem.findFirst({ where: { id: req.params.id, category: entityType } });
  if (!existing) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');
  const existingDocs = await prisma.entityDoc.findMany({ where: { entityType, entityId: req.params.id }, select: { url: true, thumbnail: true } });
  const previousPaths = collectLoreStoragePathSet(existing, existingDocs);
  const docs = Array.isArray(req.body.docs) ? (req.body.docs as LoreDocInput[]) : undefined;

  const updated = await prisma.$transaction(async (tx) => {
    await persistDocs(tx, entityType, req.params.id, docs);

    const name = req.body.name ?? req.body.title;
    const item = await tx.loreItem.update({
      where: { id: req.params.id },
      data: {
        ...(name ? { name } : {}),
        ...(req.body.type || req.body.category || req.body.classification
          ? { type: req.body.type ?? req.body.category ?? req.body.classification }
          : {}),
        ...(req.body.thumbnail !== undefined ? { thumbnail: req.body.thumbnail } : {}),
        ...(req.body.shortDesc !== undefined ? { shortDesc: req.body.shortDesc } : {}),
        ...(req.body.fullDesc !== undefined ? { fullDesc: req.body.fullDesc } : {}),
        metadata: normalizeLoreMetadata(
          entityType,
          req.body as Record<string, unknown>,
          existing.metadata
        ) as Prisma.InputJsonObject
      }
    });
    const syncDocs = await tx.entityDoc.findMany({ where: { entityType, entityId: item.id } });
    if (isDelegatedBotContent(req)) await markAiPlaceholder(tx, { entityType, entityId: item.id });
    await appendSyncChange(tx, {
      entity: 'lore',
      id: item.id,
      action: 'upsert',
      record: { ...serializeLoreItem(item, syncDocs), loreCategory: req.params.category },
      actorId: req.user!.id
    });
    await writeAudit(tx, { actor: req.user!.username, action: 'lore.update', entity: 'LoreItem', entityId: item.id });
    return item;
  });

  const detail = await loadLoreDetail(entityType, updated.id);
  await cleanupUnreferencedStoragePaths(diffStoragePaths(previousPaths, collectLoreStoragePathSet(detail!.item, detail!.docs)));
  return ok(res, forReader(serializeLoreItem(detail!.item, detail!.docs, detail!.discussions), req.user!.level));
});

loreRouter.delete('/:category/:id', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  if (!canWriteLore(req.user!, req.params.category)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');

  const existing = await prisma.loreItem.findFirst({ where: { id: req.params.id, category: entityType } });
  if (!existing) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');
  const existingDocs = await prisma.entityDoc.findMany({ where: { entityType, entityId: req.params.id }, select: { url: true, thumbnail: true } });
  const previousPaths = collectLoreStoragePathSet(existing, existingDocs);

  await prisma.$transaction(async (tx) => {
    await tx.entityDoc.deleteMany({ where: { entityType, entityId: req.params.id } });
    await tx.comment.deleteMany({ where: { entityType, entityId: req.params.id } });
    await tx.contentReaction.deleteMany({ where: { entityType, entityId: req.params.id } });
    await tx.contentMetric.deleteMany({ where: { entityType, entityId: req.params.id } });
    await tx.contentLayout.deleteMany({ where: { entityId: req.params.id } });
    await tx.loreItem.delete({ where: { id: req.params.id } });
    await tx.contentAuthorship.deleteMany({ where: { entityType, entityId: req.params.id } });
    await appendSyncChange(tx, { entity: 'lore', id: req.params.id, action: 'delete', record: null, actorId: req.user!.id });
    await writeAudit(tx, { actor: req.user!.username, action: 'lore.delete', entity: 'LoreItem', entityId: req.params.id });
  });
  await cleanupUnreferencedStoragePaths(previousPaths);
  return ok(res, { deleted: true });
});

loreRouter.post('/:category/:id/comments', auth, interactionRoute(async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');

  const target = await prisma.loreItem.findFirst({ where: { id: req.params.id, category: entityType } });
  if (!target) return fail(res, 404, 'Lore item not found', 'NOT_FOUND');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Comment text is required', 'VALIDATION_ERROR');

  await verifiedInteraction({ entityType, entityId: req.params.id }, db => db.comment.create({
    data: { entityType, entityId: req.params.id, authorId: req.user!.id, text: String(req.body.text).trim() }
  }));

  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
}));

loreRouter.post('/:category/:id/comments/:commentId/replies', auth, interactionRoute(async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Reply text is required', 'VALIDATION_ERROR');

  const comment = await prisma.comment.findFirst({
    where: { id: req.params.commentId, entityType, entityId: req.params.id }
  });
  if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');

  await verifiedInteraction({ entityType, entityId: req.params.id }, db => db.reply.create({
    data: { commentId: req.params.commentId, authorId: req.user!.id, text: String(req.body.text).trim() }
  }));

  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
}));

loreRouter.put('/:category/:id/comments/:commentId', auth, interactionRoute(async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const comment = await prisma.comment.findFirst({
    where: { id: req.params.commentId, entityType, entityId: req.params.id }
  });
  if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');
  if (comment.authorId !== req.user!.id) return fail(res, 403, 'Only the comment owner can edit this discussion item', 'FORBIDDEN');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Comment text is required', 'VALIDATION_ERROR');

  await verifiedInteraction({ entityType, entityId: req.params.id }, db =>
    db.comment.update({ where: { id: comment.id }, data: { text: String(req.body.text).trim() } }));
  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
}));

loreRouter.delete('/:category/:id/comments/:commentId', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const comment = await prisma.comment.findFirst({
    where: { id: req.params.commentId, entityType, entityId: req.params.id }
  });
  if (!comment) return fail(res, 404, 'Comment not found', 'NOT_FOUND');
  if (!(canModerateDiscussion(req.user!) || comment.authorId === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');

  await prisma.comment.delete({ where: { id: comment.id } });
  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
});

loreRouter.put('/:category/:id/comments/:commentId/replies/:replyId', auth, interactionRoute(async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const reply = await prisma.reply.findUnique({ where: { id: req.params.replyId }, include: { comment: true } });
  if (!reply || reply.comment.entityType !== entityType || reply.comment.entityId !== req.params.id || reply.commentId !== req.params.commentId) {
    return fail(res, 404, 'Reply not found', 'NOT_FOUND');
  }
  if (reply.authorId !== req.user!.id) return fail(res, 403, 'Only the reply owner can edit this discussion item', 'FORBIDDEN');
  if (!String(req.body.text ?? '').trim()) return fail(res, 422, 'Reply text is required', 'VALIDATION_ERROR');

  await verifiedInteraction({ entityType, entityId: req.params.id }, db =>
    db.reply.update({ where: { id: reply.id }, data: { text: String(req.body.text).trim() } }));
  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
}));

loreRouter.delete('/:category/:id/comments/:commentId/replies/:replyId', auth, async (req, res) => {
  const entityType = resolveCategory(req.params.category);
  if (!entityType) return fail(res, 400, 'Unsupported lore category', 'BAD_REQUEST');
  const reply = await prisma.reply.findUnique({ where: { id: req.params.replyId }, include: { comment: true } });
  if (!reply || reply.comment.entityType !== entityType || reply.comment.entityId !== req.params.id || reply.commentId !== req.params.commentId) {
    return fail(res, 404, 'Reply not found', 'NOT_FOUND');
  }
  if (!(canModerateDiscussion(req.user!) || reply.authorId === req.user!.id)) return fail(res, 403, 'Forbidden', 'FORBIDDEN');

  await prisma.reply.delete({ where: { id: reply.id } });
  return respondWithLoreDetail(res, entityType, req.params.id, req.user);
});
