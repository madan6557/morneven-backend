import { Prisma } from '@prisma/client';
import { Router } from 'express';
import { prisma } from '../../config/prisma.js';
import { allow, auth, isPl7Author } from '../../middleware/auth.js';
import { writeAudit } from '../../utils/audit.js';
import { fail, ok } from '../../utils/response.js';
import { noEdits, publishSchema } from './atlas-edits.js';

const KEPT_REVISIONS = 100;
const live = { revision: true, edits: true, createdAt: true } as const;
type LiveRevision = Prisma.MapAtlasRevisionGetPayload<{ select: typeof live }>;
const published = (row: LiveRevision | null) => ({
  revision: row?.revision ?? 0,
  updatedAt: row?.createdAt ?? null,
  edits: row?.edits ?? noEdits()
});
const latest = () => prisma.mapAtlasRevision.findFirst({ orderBy: { revision: 'desc' }, select: live });

export const atlasRouter = Router();

atlasRouter.get('/', async (_req, res) => {
  // Browsers may keep a copy but must check it, so a published map shows on the next visit.
  res.set('Cache-Control', 'no-cache');
  return ok(res, published(await latest()));
});

atlasRouter.put('/', auth, allow(isPl7Author), async (req, res) => {
  const parsed = publishSchema.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());
  const { baseRevision, edits, note } = parsed.data;
  const user = req.user!;
  const conflict = () => fail(res, 409, 'A newer map version was published', 'MAP_REVISION_CONFLICT');
  if (((await latest())?.revision ?? 0) !== baseRevision) return conflict();

  const revision = baseRevision + 1;
  try {
    const row = await prisma.$transaction(async (tx) => {
      const created = await tx.mapAtlasRevision.create({
        data: { revision, edits, note, authorId: user.id, authorName: user.username },
        select: live
      });
      await tx.mapAtlasRevision.deleteMany({ where: { revision: { lte: revision - KEPT_REVISIONS } } });
      await writeAudit(tx, {
        actor: user.username,
        action: 'map.atlas.publish',
        entity: 'map',
        entityId: String(revision),
        metadata: { note }
      });
      return created;
    });
    return ok(res, published(row));
  } catch (error) {
    // Two authors published at the same moment, and the other one was first.
    if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002') return conflict();
    throw error;
  }
});

atlasRouter.get('/history', auth, allow(isPl7Author), async (_req, res) =>
  ok(res, await prisma.mapAtlasRevision.findMany({
    orderBy: { revision: 'desc' },
    select: { revision: true, note: true, authorName: true, createdAt: true }
  }))
);

atlasRouter.get('/history/:revision', auth, allow(isPl7Author), async (req, res) => {
  const revision = Number(req.params.revision);
  const row = Number.isSafeInteger(revision) && revision > 0 && revision < 2 ** 31
    ? await prisma.mapAtlasRevision.findUnique({ where: { revision }, select: live })
    : null;
  return row ? ok(res, published(row)) : fail(res, 404, 'Map version not found', 'NOT_FOUND');
});
