import { createHash } from 'node:crypto';
import { EntityType, Prisma } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { entityTypeToCategory } from '../../utils/serializers.js';

export type AuthorshipType = EntityType | 'news';
export type AuthorshipKey = { entityType: AuthorshipType; entityId: string };
export type AuthorshipStatus = 'unverified' | 'ai-placeholder' | 'pending-review' | 'verified' | 'rejected';
type Db = Prisma.TransactionClient;

function canonical(value: unknown): unknown {
  if (value instanceof Date) return value.toISOString();
  if (Array.isArray(value)) return value.map(canonical);
  if (value && typeof value === 'object') {
    const entries = Object.entries(value).sort(([left], [right]) => left < right ? -1 : left > right ? 1 : 0);
    return Object.fromEntries(entries.map(([key, field]) => [key, canonical(field)]));
  }
  return value;
}

const revisionOf = (value: unknown) => createHash('sha256').update(JSON.stringify(canonical(value))).digest('hex');

export const authorshipKeyId = ({ entityType, entityId }: AuthorshipKey) => `${entityType}:${entityId}`;
const layoutKind = (type: AuthorshipType) => type === 'technology' ? 'tech' : type === 'news' ? 'news' : entityTypeToCategory(type);
type ContentRevision = { opId: string | null; title: string; revision: string };

// The queue and single-content checks share the same revision calculation.
// Fetching each kind in one query per table keeps work bounded by the kinds
// present on a page, without copying revision fields into the queue.
export async function readContentRevisions(db: Db, keys: AuthorshipKey[]) {
  const revisions = new Map<string, ContentRevision>();
  if (!keys.length) return revisions;

  const idsFor = (type: AuthorshipType) => keys.filter(key => key.entityType === type).map(key => key.entityId);
  const projectIds = idsFor('project');
  const galleryIds = idsFor('gallery');
  const newsIds = idsFor('news');
  const loreKeys = keys.filter((key): key is AuthorshipKey & { entityType: EntityType } =>
    key.entityType !== 'project' && key.entityType !== 'gallery' && key.entityType !== 'news');
  const [projects, gallery, news, lore, docs, pages] = await Promise.all([
    projectIds.length ? db.project.findMany({ where: { id: { in: projectIds } }, select: { id: true,
      creatorId: true, title: true, thumbnail: true, shortDesc: true, fullDesc: true, docs: true, meta: true, contributor: true,
      patches: { orderBy: [{ patchDate: 'asc' }, { version: 'asc' }, { notes: 'asc' }], select: { patchDate: true, version: true, notes: true } },
      workspace: { select: { published: true } } } }) : [],
    galleryIds.length ? db.galleryItem.findMany({ where: { id: { in: galleryIds } }, select: { id: true,
      uploadedBy: true, type: true, title: true, thumbnail: true, mediaUrl: true, videoUrl: true, caption: true,
      tags: { orderBy: { tag: 'asc' }, select: { tag: true } } } }) : [],
    newsIds.length ? db.news.findMany({ where: { id: { in: newsIds } }, select: { id: true,
      authorId: true, text: true, body: true, thumbnail: true, hasDetail: true,
      attachments: { orderBy: [{ url: 'asc' }, { type: 'asc' }, { caption: 'asc' }], select: { url: true, caption: true, type: true } } } }) : [],
    loreKeys.length ? db.loreItem.findMany({ where: { OR: loreKeys.map(({ entityId, entityType }) => ({ id: entityId, category: entityType })) },
      select: { id: true, category: true, creatorId: true, name: true, type: true, thumbnail: true, shortDesc: true, fullDesc: true, metadata: true } }) : [],
    loreKeys.length ? db.entityDoc.findMany({ where: { OR: loreKeys.map(({ entityType, entityId }) => ({ entityType, entityId })) },
      orderBy: [{ url: 'asc' }, { type: 'asc' }, { caption: 'asc' }, { thumbnail: 'asc' }, { date: 'asc' }],
      select: { entityType: true, entityId: true, url: true, thumbnail: true, caption: true, type: true, date: true } }) : [],
    db.contentLayout.findMany({ where: { OR: keys.map(({ entityType, entityId }) => ({ kind: layoutKind(entityType), entityId })) },
      select: { kind: true, entityId: true, published: true } })
  ]);
  const publishedByContent = new Map(pages.map(page => [`${page.kind}:${page.entityId}`, page.published]));
  const docsByContent = new Map<string, Omit<(typeof docs)[number], 'entityType' | 'entityId'>[]>();
  for (const { entityType, entityId, ...doc } of docs) {
    const id = authorshipKeyId({ entityType, entityId });
    const grouped = docsByContent.get(id) ?? [];
    grouped.push(doc);
    docsByContent.set(id, grouped);
  }
  const add = (entityType: AuthorshipType, entityId: string, opId: string | null, title: string, content: object, loreDocs?: object[]) => {
    const key = authorshipKeyId({ entityType, entityId });
    const layout = publishedByContent.get(`${layoutKind(entityType)}:${entityId}`) ?? null;
    const revision = revisionOf(loreDocs ? [opId, content, loreDocs, layout] : [opId, content, layout]);
    revisions.set(key, { opId, title, revision });
  };
  for (const { id, creatorId, ...content } of projects) add('project', id, creatorId, content.title, content);
  for (const { id, uploadedBy, ...content } of gallery) add('gallery', id, uploadedBy, content.title, content);
  for (const { id, authorId, ...content } of news) add('news', id, authorId, content.text.slice(0, 160), content);
  for (const { id, category, creatorId, ...content } of lore) {
    add(category, id, creatorId, content.name, content, docsByContent.get(authorshipKeyId({ entityType: category, entityId: id })) ?? []);
  }
  return revisions;
}

async function contentRevision(db: Db, key: AuthorshipKey) {
  return (await readContentRevisions(db, [key])).get(authorshipKeyId(key));
}

export async function getAuthorship(db: Db, key: AuthorshipKey) {
  const [version, review] = await Promise.all([
    contentRevision(db, key), db.contentAuthorship.findUnique({ where: { entityType_entityId: key } })
  ]);
  if (!version) return null;
  let status: AuthorshipStatus = 'unverified';
  if (review?.placeholderRevision === version.revision) status = 'ai-placeholder';
  else if (review?.reviewRevision === version.revision) {
    if (review.reviewStatus === 'pending-review' || review.reviewStatus === 'verified' || review.reviewStatus === 'rejected') status = review.reviewStatus;
  }
  const submissionVersion = status === 'pending-review' && review
    ? revisionOf([review.reviewRevision, review.updatedAt, review.evidence])
    : undefined;
  return { ...version, status, review, submissionVersion };
}

export async function markAiPlaceholder(db: Db, key: AuthorshipKey) {
  const version = await contentRevision(db, key);
  if (!version) return;
  await db.contentAuthorship.upsert({ where: { entityType_entityId: key },
    create: { ...key, placeholderRevision: version.revision }, update: { placeholderRevision: version.revision }
  });
}

export class AuthorshipError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) { super(message); }
}

export function authorshipTransaction<T>(action: (db: Db) => Promise<T>) {
  return prisma.$transaction(action, { isolationLevel: Prisma.TransactionIsolationLevel.Serializable }).catch((error: unknown) => {
    if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2034') {
      throw new AuthorshipError(409, 'CONTENT_REVISION_CONFLICT', 'Konten berubah. Muat ulang dan coba lagi.');
    }
    throw error;
  });
}

export function verifiedInteraction<T>(key: AuthorshipKey, action: (db: Db) => Promise<T>) {
  return authorshipTransaction(async db => {
    const authorship = await getAuthorship(db, key);
    if (!authorship) throw new AuthorshipError(404, 'NOT_FOUND', 'Konten tidak ditemukan.');
    if (authorship.status !== 'verified') throw new AuthorshipError(403, 'CONTENT_AUTHORSHIP_UNVERIFIED', 'Interaksi tersedia setelah karya asli OP terverifikasi.');
    return action(db);
  });
}
