import { EntityType, Prisma } from '@prisma/client';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { AuthorshipError, type AuthorshipKey, authorshipKeyId, readContentRevisions } from './service.js';

export const authorshipTypeSchema = z.union([z.nativeEnum(EntityType), z.literal('news')]);
export const authorshipIdSchema = z.string().min(1).max(180).regex(/^[\w.-]+$/);
const cursorSchema = z.object({ time: z.string().datetime(), entityType: authorshipTypeSchema, entityId: authorshipIdSchema });
type QueueCursor = z.infer<typeof cursorSchema>;

const decodeCursor = (encoded?: string): QueueCursor | undefined => {
  if (!encoded) return undefined;
  try {
    return cursorSchema.parse(JSON.parse(Buffer.from(encoded, 'base64url').toString('utf8')));
  } catch {
    throw new AuthorshipError(422, 'INVALID_CURSOR', 'Halaman antrean tidak valid. Muat ulang dari awal.');
  }
};

type QueueItem = AuthorshipKey & { title: string; opUsername: string; submittedAt: Date };
type Candidate = QueueItem & { opId: string; reviewRevision: string };
const asCursor = ({ submittedAt, entityType, entityId }: QueueItem): QueueCursor => ({ time: submittedAt.toISOString(), entityType, entityId });
const encodeCursor = (cursor: QueueCursor) => Buffer.from(JSON.stringify(cursor)).toString('base64url');

export const queueQuery = z.object({
  cursor: z.string().min(1).max(512).optional(),
  entityType: authorshipTypeSchema.optional(),
  q: z.string().trim().max(120).transform(value => value.replace(/^@/, '').trim()).optional()
});

const pageSize = 16;

async function readCandidates(db: Prisma.TransactionClient, viewerId: string, filter: z.infer<typeof queueQuery>, after: QueueCursor | undefined, take: number) {
  return db.$queryRaw<Candidate[]>`
    SELECT a."entityType", a."entityId", a."reviewRevision", a."updatedAt" AS "submittedAt",
      LEFT(COALESCE(p.title, g.title, l.name, n.text), 160) AS title, u.username AS "opUsername", u.id AS "opId"
    FROM "ContentAuthorship" a
    LEFT JOIN "Project" p ON a."entityType" = 'project' AND a."entityId" = p.id
    LEFT JOIN "GalleryItem" g ON a."entityType" = 'gallery' AND a."entityId" = g.id
    LEFT JOIN "LoreItem" l ON a."entityType" = l.category::text AND a."entityId" = l.id
    LEFT JOIN "News" n ON a."entityType" = 'news' AND a."entityId" = n.id
    JOIN "User" u ON u.id = COALESCE(p."creatorId", g."uploadedBy", l."creatorId", n."authorId")
    WHERE a."reviewStatus" = 'pending-review'
      AND a."reviewRevision" IS NOT NULL AND a.evidence IS NOT NULL
      AND a."placeholderRevision" IS DISTINCT FROM a."reviewRevision"
      AND u.id <> ${viewerId}
      ${filter.entityType ? Prisma.sql`AND a."entityType" = ${filter.entityType}` : Prisma.empty}
      ${filter.q ? Prisma.sql`AND (strpos(lower(COALESCE(p.title, g.title, l.name, n.text)), lower(${filter.q})) > 0
        OR strpos(lower(u.username), lower(${filter.q})) > 0)` : Prisma.empty}
      ${after ? Prisma.sql`AND (a."updatedAt", a."entityType", a."entityId") > (${after.time}::timestamp, ${after.entityType}, ${after.entityId})` : Prisma.empty}
    ORDER BY a."updatedAt", a."entityType", a."entityId"
    LIMIT ${take}
  `;
}

export async function readAuthorshipQueue(viewerId: string, filter: z.infer<typeof queueQuery>) {
  let after = decodeCursor(filter.cursor);
  // Keep the candidates and the live revision fields in the same snapshot.
  return prisma.$transaction(async db => {
    const items: QueueItem[] = [];
    for (let batch = 0; batch < 3; batch++) {
      const candidates = await readCandidates(db, viewerId, filter, after, pageSize + 1);
      const scanned = candidates.slice(0, pageSize);
      const revisions = await readContentRevisions(db, scanned);
      for (const [index, { opId, reviewRevision, ...item }] of scanned.entries()) {
        after = asCursor(item);
        const revision = revisions.get(authorshipKeyId(item));
        if (revision?.opId !== opId || revision.revision !== reviewRevision) continue;
        items.push(item);
        if (items.length === pageSize) {
          return { items, nextCursor: index + 1 < candidates.length ? encodeCursor(after) : null };
        }
      }
      if (candidates.length <= pageSize) return { items, nextCursor: null };
    }
    return { items, nextCursor: after ? encodeCursor(after) : null };
  }, { isolationLevel: Prisma.TransactionIsolationLevel.RepeatableRead });
}
