import { Role } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { writeAudit } from '../../utils/audit.js';
import { appendSyncChange, readRecord } from '../sync/service.js';
import { authorshipKeyId, readContentRevisions, type AuthorshipKey } from './service.js';

const ACTION = 'authorship.owner-assigned';
const NOTE = 'Pemilik situs menetapkan OP untuk semua konten yang ada pada 26 Desember 2026.';

/**
 * Records one member as the OP of all content that exists now, and marks that
 * content as verified. Imported pages had no OP, so nobody could submit them.
 *
 * Runs once per database: the audit entry it writes is also its marker, and
 * keeps the previous owners. Content made or edited later follows the normal
 * review. The revision is computed here because SQL cannot reproduce its hash.
 */
export async function assignExistingContent(username: string) {
  return prisma.$transaction(async (db) => {
    await db.$executeRaw`SELECT pg_advisory_xact_lock(hashtext(${ACTION}))`;
    if (await db.auditLog.findFirst({ where: { action: ACTION }, select: { id: true } })) return 0;
    const owner = await db.user.findFirst({ where: { username: { equals: username, mode: 'insensitive' },
      isBot: false, accountStatus: 'active', role: { not: Role.guest } }, select: { id: true } });
    if (!owner) return 0;

    const [projects, lore, gallery, news] = await Promise.all([
      db.project.findMany({ select: { id: true, creatorId: true } }),
      db.loreItem.findMany({ select: { id: true, category: true, creatorId: true } }),
      db.galleryItem.findMany({ select: { id: true, uploadedBy: true } }),
      db.news.findMany({ select: { id: true, authorId: true } })
    ]);
    const content: (AuthorshipKey & { previous: string | null })[] = [
      ...projects.map((item) => ({ entityType: 'project' as const, entityId: item.id, previous: item.creatorId })),
      ...lore.map((item) => ({ entityType: item.category, entityId: item.id, previous: item.creatorId })),
      ...gallery.map((item) => ({ entityType: 'gallery' as const, entityId: item.id, previous: item.uploadedBy })),
      ...news.map((item) => ({ entityType: 'news' as const, entityId: item.id, previous: item.authorId }))
    ];
    if (!content.length) return 0;

    // Plain SQL, so that "last updated" keeps its meaning. Only the rows read above:
    // the server already takes requests, and new content is not part of this.
    await db.$executeRaw`UPDATE "Project" SET "creatorId" = ${owner.id} WHERE "id" = ANY(${projects.map(({ id }) => id)})`;
    await db.$executeRaw`UPDATE "LoreItem" SET "creatorId" = ${owner.id} WHERE "id" = ANY(${lore.map(({ id }) => id)})`;
    await db.$executeRaw`UPDATE "GalleryItem" SET "uploadedBy" = ${owner.id} WHERE "id" = ANY(${gallery.map(({ id }) => id)})`;
    await db.$executeRaw`UPDATE "News" SET "authorId" = ${owner.id} WHERE "id" = ANY(${news.map(({ id }) => id)})`;

    const revisions = await readContentRevisions(db, content);
    for (const { entityType, entityId } of content) {
      const key = { entityType, entityId };
      const review = { placeholderRevision: null, reviewStatus: 'verified', reviewRevision: revisions.get(authorshipKeyId(key))!.revision,
        evidence: NOTE, reviewedById: null, reviewedAt: new Date(), reviewNote: NOTE };
      await db.contentAuthorship.upsert({ where: { entityType_entityId: key }, create: { ...key, ...review }, update: review });
    }
    // The desktop app shows who uploaded a picture.
    for (const { id, uploadedBy } of gallery) {
      if (uploadedBy !== owner.id) await appendSyncChange(db, { entity: 'gallery', id, action: 'upsert', record: await readRecord('gallery', id, db) });
    }
    await writeAudit(db, { action: ACTION, entity: 'ContentAuthorship', metadata: { opId: owner.id, note: NOTE,
      previous: content.filter(({ previous }) => previous !== owner.id).map(({ entityType, entityId, previous }) => ({ entityType, entityId, previous })) } });
    return content.length;
  }, { timeout: 60_000 });
}
