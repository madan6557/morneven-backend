import { EntityType, Prisma, Role } from '@prisma/client';
import { Request, RequestHandler, Response, Router } from 'express';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { auth, canModerateDiscussion } from '../../middleware/auth.js';
import { AuthUser } from '../../types/auth.js';
import { writeAudit } from '../../utils/audit.js';
import { fail, ok } from '../../utils/response.js';
import { emitToMatchingClients, emitToUser } from '../../realtime/events.js';
import { AuthorshipError, AuthorshipKey, authorshipTransaction, getAuthorship, markAiPlaceholder } from './service.js';
import { authorshipIdSchema, authorshipTypeSchema, queueQuery, readAuthorshipQueue } from './queue.js';

export const contentAuthorshipRouter = Router();
const paramsSchema = z.object({ entityType: authorshipTypeSchema, entityId: authorshipIdSchema });
const evidence = z.string().trim().min(10).max(3000);
const versionHash = z.string().regex(/^[a-f0-9]{64}$/);
const reviewInput = z.object({ approved: z.boolean(), note: evidence, revision: versionHash, submissionVersion: versionHash });

export const authorshipRoute = (handler: (req: Request, res: Response) => Promise<unknown>): RequestHandler =>
  (req, res, next) => {
    void handler(req, res).catch((error: unknown) => {
      if (error instanceof AuthorshipError) return fail(res, error.status, error.message, error.code);
      next(error);
    });
  };

export const interactionRoute = (handler: (req: Request, res: Response) => Promise<unknown>) =>
  authorshipRoute(async (req, res) => {
    if (req.user!.role === Role.guest) return fail(res, 403, 'Interaksi memerlukan akun member.', 'FORBIDDEN');
    return handler(req, res);
  });

const canReview = (viewer: AuthUser, opId: string | null) => viewer.role !== Role.guest && canModerateDiscussion(viewer) && viewer.id !== opId;
const requireOp = (viewer: AuthUser, opId: string | null) => {
  if (!opId || viewer.id !== opId || viewer.role === Role.guest) {
    throw new AuthorshipError(403, 'CONTENT_OP_REQUIRED', 'Hanya OP yang tercatat dapat mengajukan karya ini.');
  }
};
const readKey = (req: Request): AuthorshipKey => {
  const parsed = paramsSchema.safeParse(req.params);
  if (!parsed.success) throw new AuthorshipError(422, 'VALIDATION_ERROR', 'Jenis atau ID konten tidak valid.');
  return parsed.data;
};

contentAuthorshipRouter.use(auth, (_req, res, next) => {
  res.setHeader('Cache-Control', 'no-store');
  next();
});

contentAuthorshipRouter.get('/queue', authorshipRoute(async (req, res) => {
  const viewer = req.user!;
  if (!canReview(viewer, null)) return fail(res, 403, 'Antrean verifikasi memerlukan moderator PL6 atau PL7.', 'FORBIDDEN');
  const filter = queueQuery.safeParse(req.query);
  if (!filter.success) return fail(res, 422, 'Filter antrean tidak valid.', 'VALIDATION_ERROR');
  return ok(res, await readAuthorshipQueue(viewer.id, filter.data));
}));

contentAuthorshipRouter.get('/queue/:entityType/:entityId', authorshipRoute(async (req, res) => {
  const viewer = req.user!;
  if (!canReview(viewer, null)) return fail(res, 403, 'Antrean verifikasi memerlukan moderator PL6 atau PL7.', 'FORBIDDEN');
  const key = readKey(req);
  const submission = await prisma.$transaction(async db => {
    const entry = await getAuthorship(db, key);
    if (!entry?.opId || !canReview(viewer, entry.opId) || entry.status !== 'pending-review' || !entry.review?.evidence) return null;
    const op = await db.user.findUnique({ where: { id: entry.opId }, select: { username: true } });
    return op && { ...key, title: entry.title, opUsername: op.username, submittedAt: entry.review.updatedAt,
      revision: entry.revision, submissionVersion: entry.submissionVersion, evidence: entry.review.evidence };
  }, { isolationLevel: Prisma.TransactionIsolationLevel.RepeatableRead });
  if (!submission) {
    return fail(res, 404, 'Pengajuan ini sudah diproses, isi kontennya berubah, atau berada di luar antreanmu.', 'NOT_FOUND');
  }
  return ok(res, submission);
}));

contentAuthorshipRouter.get('/:entityType/:entityId', authorshipRoute(async (req, res) => {
  const entry = await getAuthorship(prisma, readKey(req));
  if (!entry) return fail(res, 404, 'Konten tidak ditemukan.', 'NOT_FOUND');
  const viewer = req.user!;
  const isOp = viewer.role !== Role.guest && viewer.id === entry.opId;
  const reviewer = canReview(viewer, entry.opId);
  const review = isOp || reviewer ? entry.review : null;
  const reviewMatches = review?.reviewRevision === entry.revision;
  return ok(res, {
    status: entry.status, interactionsEnabled: entry.status === 'verified', revision: entry.revision,
    hasRecordedOp: Boolean(entry.opId), canSubmit: isOp, canReview: reviewer && Boolean(entry.opId),
    canAttribute: reviewer && !entry.opId,
    submissionVersion: reviewer ? entry.submissionVersion : undefined,
    evidence: reviewMatches ? review?.evidence : undefined,
    reviewNote: reviewMatches ? review?.reviewNote : undefined
  });
}));

contentAuthorshipRouter.post('/:entityType/:entityId/placeholder', authorshipRoute(async (req, res) => {
  const key = readKey(req);
  const pendingOpId = await authorshipTransaction(async db => {
    const entry = await getAuthorship(db, key);
    if (!entry) throw new AuthorshipError(404, 'NOT_FOUND', 'Konten tidak ditemukan.');
    requireOp(req.user!, entry.opId);
    await markAiPlaceholder(db, key);
    await writeAudit(db, { actor: req.user!.username, entity: 'ContentAuthorship', entityId: key.entityId,
      action: 'authorship.ai-placeholder', metadata: { entityType: key.entityType } });
    return entry.status === 'pending-review' ? entry.opId : null;
  });
  if (pendingOpId) emitToMatchingClients(viewer => canReview(viewer, pendingOpId), 'authorship.queue.updated', key);
  return ok(res, { status: 'ai-placeholder' });
}));

contentAuthorshipRouter.post('/:entityType/:entityId/submit', authorshipRoute(async (req, res) => {
  const key = readKey(req);
  const input = z.object({ revision: versionHash, evidence }).safeParse(req.body);
  if (!input.success) return fail(res, 422, 'Sertakan bukti proses pembuatan atau sumber karya.', 'VALIDATION_ERROR');
  const notifications = await authorshipTransaction(async db => {
    const entry = await getAuthorship(db, key);
    if (!entry) throw new AuthorshipError(404, 'NOT_FOUND', 'Konten tidak ditemukan.');
    requireOp(req.user!, entry.opId);
    if (input.data.revision !== entry.revision) throw new AuthorshipError(409, 'CONTENT_REVISION_CONFLICT', 'Konten berubah. Muat ulang dan coba lagi.');
    if (entry.status === 'ai-placeholder') throw new AuthorshipError(409, 'AI_PLACEHOLDER', 'Ganti placeholder dengan karya OP sebelum mengajukan verifikasi.');
    if (entry.status === 'verified' || entry.status === 'pending-review') {
      throw new AuthorshipError(409, 'AUTHORSHIP_ALREADY_SUBMITTED', 'Versi ini sudah diajukan atau diverifikasi.');
    }
    const submission = { reviewStatus: 'pending-review', reviewRevision: entry.revision, evidence: input.data.evidence,
      reviewedById: null, reviewedAt: null, reviewNote: null };
    await db.contentAuthorship.upsert({ where: { entityType_entityId: key }, create: { ...key, ...submission }, update: submission });
    await writeAudit(db, { actor: req.user!.username, entity: 'ContentAuthorship', entityId: key.entityId,
      action: 'authorship.submitted', metadata: { entityType: key.entityType, revision: entry.revision } });
    const moderators = await db.user.findMany({ where: { id: { not: req.user!.id }, level: { gte: 6 },
      accountStatus: 'active', isBot: false, role: { not: Role.guest } }, select: { username: true } });
    const link = `/management?tab=authorship&review=${encodeURIComponent(`${key.entityType}~${key.entityId}`)}`;
    return moderators.length ? db.notification.createManyAndReturn({ data: moderators.map(({ username }) => ({
      kind: 'request', title: 'Pengajuan verifikasi OP baru', body: `@${req.user!.username} mengajukan bukti karya asli.`,
      recipient: username, sender: req.user!.username, link
    })) }) : [];
  });
  for (const notification of notifications) emitToUser(notification.recipient, 'notification.created', { notification });
  return ok(res, { status: 'pending-review' });
}));

contentAuthorshipRouter.post('/:entityType/:entityId/review', authorshipRoute(async (req, res) => {
  const key = readKey(req);
  const input = reviewInput.safeParse(req.body);
  if (!input.success) return fail(res, 422, 'Sertakan catatan pemeriksaan bukti.', 'VALIDATION_ERROR');
  const reviewer = req.user!;
  const status = input.data.approved ? 'verified' : 'rejected';
  const opId = await authorshipTransaction(async db => {
    const entry = await getAuthorship(db, key);
    if (!entry) throw new AuthorshipError(404, 'NOT_FOUND', 'Konten tidak ditemukan.');
    if (!entry.opId || !canReview(reviewer, entry.opId)) throw new AuthorshipError(403, 'AUTHORSHIP_REVIEW_FORBIDDEN', 'Verifikasi memerlukan moderator PL6 atau PL7 yang bukan OP.');
    if (entry.status !== 'pending-review' || input.data.revision !== entry.revision || input.data.submissionVersion !== entry.submissionVersion) {
      throw new AuthorshipError(409, 'CONTENT_REVISION_CONFLICT', 'Pengajuan sudah berubah atau diproses. Periksa bukti terbaru sebelum memberi keputusan.');
    }
    await db.contentAuthorship.update({ where: { entityType_entityId: key },
      data: { reviewStatus: status, reviewedById: reviewer.id, reviewedAt: new Date(), reviewNote: input.data.note } });
    await writeAudit(db, { actor: reviewer.username, entity: 'ContentAuthorship', entityId: key.entityId,
      action: `authorship.${status}`, metadata: { entityType: key.entityType, revision: entry.revision, opId: entry.opId } });
    return entry.opId;
  });
  emitToMatchingClients(viewer => canReview(viewer, opId), 'authorship.queue.updated', key);
  return ok(res, { status });
}));

contentAuthorshipRouter.post('/:entityType/:entityId/attribute', authorshipRoute(async (req, res) => {
  const key = readKey(req);
  const reviewer = req.user!;
  if (!canReview(reviewer, null)) return fail(res, 403, 'Atribusi memerlukan moderator PL6 atau PL7.', 'FORBIDDEN');
  const input = z.object({ username: z.string().trim().min(1).max(80), note: evidence }).safeParse(req.body);
  if (!input.success) return fail(res, 422, 'Masukkan username OP dan bukti atribusi.', 'VALIDATION_ERROR');
  await authorshipTransaction(async db => {
    const entry = await getAuthorship(db, key);
    if (!entry) throw new AuthorshipError(404, 'NOT_FOUND', 'Konten tidak ditemukan.');
    if (entry.opId) throw new AuthorshipError(409, 'OP_ALREADY_RECORDED', 'OP sudah tercatat.');
    const author = await db.user.findFirst({ where: { username: { equals: input.data.username, mode: 'insensitive' },
      id: { not: reviewer.id }, isBot: false, accountStatus: 'active', role: { not: Role.guest } }, select: { id: true } });
    if (!author) throw new AuthorshipError(422, 'OP_NOT_FOUND', 'Akun OP aktif tidak ditemukan.');
    if (key.entityType === EntityType.project) await db.project.update({ where: { id: key.entityId }, data: { creatorId: author.id } });
    else if (key.entityType !== EntityType.gallery && key.entityType !== 'news') {
      await db.loreItem.update({ where: { id: key.entityId, category: key.entityType }, data: { creatorId: author.id } });
    }
    if (entry.status === 'ai-placeholder') await markAiPlaceholder(db, key);
    await writeAudit(db, { actor: reviewer.username, entity: 'ContentAuthorship', entityId: key.entityId,
      action: 'authorship.op-attributed', metadata: { entityType: key.entityType, opId: author.id, note: input.data.note } });
  });
  return ok(res, { attributed: true });
}));
