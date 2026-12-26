import { AccountStatus, EntityType, MapStatus, MediaType, Prisma, ProjectStatus, Role } from '@prisma/client';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { prisma } from '../../config/prisma.js';
import { readContentRevisions, type AuthorshipKey } from '../content-authorship/service.js';
import { appendSyncChange } from '../sync/service.js';
import { normalizeLoreMetadata, normalizeProjectMeta } from '../../utils/lore-contract.js';
import { entityTypeToCategory, serializeGalleryItem, serializeLoreItem, serializeProject, publicAuthor } from '../../utils/serializers.js';

const DEFAULT_SEED_DIR = path.resolve(process.cwd(), 'src', 'seeds');
const EVIDENCE_TEXT = 'Morneven 64 YAR Canonical Archive & World Pulse Registry';
const REVIEW_NOTE = 'Verified canonical baseline.';

const text = (v: unknown) => String(v ?? '').trim();

const toMediaType = (value: unknown): MediaType => {
  const n = text(value).toLowerCase();
  if (n === 'video') return MediaType.video;
  if (n === 'link') return MediaType.link;
  if (n === 'file') return MediaType.file;
  return MediaType.image;
};

const toProjectStatus = (value: unknown): ProjectStatus => {
  const n = text(value).toLowerCase();
  if (n === 'planning') return ProjectStatus.Planning;
  if (n === 'on hold' || n === 'onhold') return ProjectStatus.OnHold;
  if (n === 'completed') return ProjectStatus.Completed;
  if (n === 'canceled' || n === 'cancelled') return ProjectStatus.Canceled;
  return ProjectStatus.OnProgress;
};

const toEntityType = (category: string): EntityType => {
  if (category === 'characters') return EntityType.character;
  if (category === 'places') return EntityType.place;
  if (category === 'technology') return EntityType.technology;
  if (category === 'creatures') return EntityType.creature;
  if (category === 'events') return EntityType.event;
  return EntityType.other;
};

const toMapStatus = (value: unknown): MapStatus => {
  const n = text(value).toLowerCase();
  if (n === 'caution') return MapStatus.caution;
  if (n === 'danger') return MapStatus.danger;
  if (n === 'restricted') return MapStatus.restricted;
  if (n === 'mission') return MapStatus.mission;
  return MapStatus.safe;
};

async function loadSeed<T>(seedDir: string, filename: string): Promise<T> {
  const raw = await readFile(path.join(seedDir, filename), 'utf-8');
  return JSON.parse(raw) as T;
}

export type CanonSyncResult = {
  authorUsername: string;
  projects: number;
  lore: number;
  news: number;
  gallery: number;
  markers: number;
  authorshipVerified: number;
  syncChangesAppended: number;
};

export async function verifyCanonicalAuthorship(
  db: Prisma.TransactionClient,
  keys: AuthorshipKey[],
  reviewerId: string,
  evidence = EVIDENCE_TEXT,
  reviewNote = REVIEW_NOTE
): Promise<number> {
  if (!keys.length) return 0;
  const revisions = await readContentRevisions(db, keys);
  let count = 0;
  const now = new Date();
  for (const key of keys) {
    const rev = revisions.get(`${key.entityType}:${key.entityId}`);
    if (!rev) continue;
    await db.contentAuthorship.upsert({
      where: { entityType_entityId: { entityType: key.entityType, entityId: key.entityId } },
      create: {
        entityType: key.entityType,
        entityId: key.entityId,
        placeholderRevision: null,
        reviewRevision: rev.revision,
        reviewStatus: 'verified',
        evidence,
        reviewedById: reviewerId,
        reviewedAt: now,
        reviewNote
      },
      update: {
        placeholderRevision: null,
        reviewRevision: rev.revision,
        reviewStatus: 'verified',
        evidence,
        reviewedById: reviewerId,
        reviewedAt: now,
        reviewNote
      }
    });
    count += 1;
  }
  return count;
}

async function resolveCanonAuthor(actorUsername?: string) {
  if (actorUsername) {
    const match = await prisma.user.findFirst({
      where: { username: { equals: actorUsername, mode: 'insensitive' }, accountStatus: AccountStatus.active }
    });
    if (match) return match;
  }
  const author = await prisma.user.findFirst({
    where: { username: { equals: 'author', mode: 'insensitive' } }
  });
  if (author) return author;
  const elevated = await prisma.user.findFirst({
    where: { OR: [{ role: Role.author }, { level: 7 }], accountStatus: AccountStatus.active },
    orderBy: [{ level: 'desc' }, { createdAt: 'asc' }]
  });
  if (!elevated) {
    throw new Error('No author/admin user exists in database to own canonical content.');
  }
  return elevated;
}

/**
 * Non-destructive idempotent upsert of Morneven 64 YAR canon seeds.
 * Never deletes users, sessions, chats, member bots, user comments, or custom non-seed records.
 */
export async function syncCanonContent(options?: {
  seedDir?: string;
  actorUsername?: string;
}): Promise<CanonSyncResult> {
  const seedDir = options?.seedDir ?? DEFAULT_SEED_DIR;
  const authorUser = await resolveCanonAuthor(options?.actorUsername);

  const [
    projects,
    news,
    gallery,
    characters,
    places,
    technology,
    creatures,
    other,
    events,
    mapData
  ] = await Promise.all([
    loadSeed<any[]>(seedDir, 'projects.json'),
    loadSeed<any[]>(seedDir, 'news.json'),
    loadSeed<any[]>(seedDir, 'gallery.json'),
    loadSeed<any[]>(seedDir, 'characters.json'),
    loadSeed<any[]>(seedDir, 'places.json'),
    loadSeed<any[]>(seedDir, 'technology.json'),
    loadSeed<any[]>(seedDir, 'creatures.json'),
    loadSeed<any[]>(seedDir, 'other.json'),
    loadSeed<any[]>(seedDir, 'events.json'),
    loadSeed<{ mapImage: string; markers: any[] }>(seedDir, 'map.json')
  ]);

  const users = await prisma.user.findMany({ select: { id: true, username: true } });
  const usersByUsername = new Map(users.map((u) => [u.username.toLowerCase(), u.id]));

  let syncChangesAppended = 0;
  let authorshipVerified = 0;

  await prisma.$transaction(async (tx) => {
    const authorshipKeys: AuthorshipKey[] = [];
    const existingKeysBefore = await readContentRevisions(tx, [
      ...projects.map((p) => ({ entityType: 'project' as AuthorshipKey['entityType'], entityId: String(p.id) })),
      ...news.map((n) => ({ entityType: 'news' as AuthorshipKey['entityType'], entityId: String(n.id) })),
      ...gallery.map((g) => ({ entityType: 'gallery' as AuthorshipKey['entityType'], entityId: String(g.id) })),
      ...[
        ['characters', characters],
        ['places', places],
        ['technology', technology],
        ['creatures', creatures],
        ['other', other],
        ['events', events]
      ].flatMap(([cat, list]) =>
        (list as any[]).map((item) => ({ entityType: toEntityType(cat as string), entityId: String(item.id) }))
      )
    ]);

    const seedDiscussionIfMissing = async (entityType: EntityType, entityId: string, comments: any[]) => {
      for (const comment of comments ?? []) {
        if (!comment?.id) continue;
        const found = await tx.comment.findUnique({ where: { id: comment.id }, select: { id: true } });
        if (!found) {
          await tx.comment.create({
            data: {
              id: comment.id,
              entityType,
              entityId,
              authorId: usersByUsername.get(text(comment.author).toLowerCase()) ?? authorUser.id,
              text: String(comment.text ?? ''),
              createdAt: comment.date ? new Date(comment.date) : new Date()
            }
          });
        }
        for (const reply of comment.replies ?? []) {
          if (!reply?.id) continue;
          const foundReply = await tx.reply.findUnique({ where: { id: reply.id }, select: { id: true } });
          if (!foundReply) {
            await tx.reply.create({
              data: {
                id: reply.id,
                commentId: comment.id,
                authorId: usersByUsername.get(text(reply.author).toLowerCase()) ?? authorUser.id,
                text: String(reply.text ?? ''),
                createdAt: reply.date ? new Date(reply.date) : new Date()
              }
            });
          }
        }
      }
    };

    // 1. Projects
    for (const item of projects) {
      const existing = await tx.project.findUnique({ where: { id: item.id }, select: { id: true, creatorId: true } });
      const metaInput = {
        ...(item.meta ?? {}),
        ...(item.regionId ? { regionId: item.regionId } : {}),
        ...(item.regionIds ? { regionIds: item.regionIds } : {}),
        ...(item.compactId ? { compactId: item.compactId } : {}),
        ...(item.routeIds ? { routeIds: item.routeIds } : {})
      };
      const meta = normalizeProjectMeta(metaInput, item.features, item.headerImage) as Prisma.InputJsonValue;
      const data = {
        title: item.title,
        status: toProjectStatus(item.status),
        thumbnail: item.thumbnail || '',
        shortDesc: item.shortDesc,
        fullDesc: item.fullDesc,
        docs: (item.docs ?? []) as Prisma.InputJsonValue,
        archived: Boolean(item.archived),
        contributor: text(item.contributor) || 'author',
        creatorId: existing?.creatorId ?? authorUser.id,
        meta
      };
      if (existing) await tx.project.update({ where: { id: item.id }, data });
      else await tx.project.create({ data: { id: item.id, ...data } });

      await tx.projectPatch.deleteMany({ where: { projectId: item.id } });
      if (Array.isArray(item.patches) && item.patches.length > 0) {
        await tx.projectPatch.createMany({
          data: item.patches.map((p: any) => ({
            projectId: item.id,
            version: String(p.version ?? '1.0'),
            patchDate: new Date(p.date || Date.now()),
            notes: String(p.notes ?? '')
          }))
        });
      }
      authorshipKeys.push({ entityType: 'project', entityId: item.id });
    }

    // 2. Lore Items
    const loreGroups: Array<{ category: string; items: any[] }> = [
      { category: 'characters', items: characters },
      { category: 'places', items: places },
      { category: 'technology', items: technology },
      { category: 'creatures', items: creatures },
      { category: 'other', items: other },
      { category: 'events', items: events }
    ];
    for (const group of loreGroups) {
      const entityType = toEntityType(group.category);
      for (const item of group.items) {
        const existing = await tx.loreItem.findUnique({ where: { id: item.id }, select: { id: true, creatorId: true } });
        const metadata = normalizeLoreMetadata(entityType, item) as Prisma.InputJsonValue;
        const data = {
          category: entityType,
          creatorId: existing?.creatorId ?? authorUser.id,
          name: item.name ?? item.title,
          type: item.type ?? item.category ?? item.classification ?? item.era ?? null,
          thumbnail: item.thumbnail || '',
          shortDesc: item.shortDesc,
          fullDesc: item.fullDesc,
          metadata
        };
        if (existing) await tx.loreItem.update({ where: { id: item.id }, data });
        else await tx.loreItem.create({ data: { id: item.id, ...data } });

        await tx.entityDoc.deleteMany({ where: { entityType, entityId: item.id } });
        const validDocs = (item.docs ?? []).filter((d: any) => text(d?.url) && !String(d.url).includes('placeholder.local'));
        if (validDocs.length > 0) {
          await tx.entityDoc.createMany({
            data: validDocs.map((doc: any) => ({
              entityType,
              entityId: item.id,
              type: toMediaType(doc.type),
              url: String(doc.url).trim(),
              thumbnail: doc.thumbnail || null,
              caption: doc.caption || '',
              date: doc.date || null
            }))
          });
        }

        await tx.contentMetric.upsert({
          where: { entityType_entityId: { entityType, entityId: item.id } },
          create: { id: `metric-${entityType}-${item.id}`, entityType, entityId: item.id },
          update: {}
        });

        await seedDiscussionIfMissing(entityType, item.id, item.discussions ?? []);
        authorshipKeys.push({ entityType, entityId: item.id });
      }
    }

    // 3. News (upsert canonical items without deleting synced Pulse news or custom user news)
    for (const item of news) {
      const existing = await tx.news.findUnique({ where: { id: item.id }, select: { id: true, authorId: true } });
      const data = {
        authorId: existing?.authorId ?? authorUser.id,
        text: item.text,
        publishDate: new Date(item.date || Date.now()),
        hasDetail: Boolean(item.hasDetail),
        thumbnail: item.thumbnail || null,
        body: item.body || null
      };
      if (existing) await tx.news.update({ where: { id: item.id }, data });
      else await tx.news.create({ data: { id: item.id, ...data } });

      await tx.newsAttachment.deleteMany({ where: { newsId: item.id } });
      if (Array.isArray(item.attachments) && item.attachments.length > 0) {
        await tx.newsAttachment.createMany({
          data: item.attachments.map((a: any) => ({
            newsId: item.id,
            type: toMediaType(a.type),
            url: String(a.url),
            caption: a.caption || null
          }))
        });
      }
      authorshipKeys.push({ entityType: 'news', entityId: item.id });
    }

    // 4. Gallery
    for (const item of gallery) {
      const existing = await tx.galleryItem.findUnique({ where: { id: item.id }, select: { id: true, uploadedBy: true } });
      const mediaType = toMediaType(item.type);
      const uploader = existing?.uploadedBy ?? usersByUsername.get(text(item.uploadedBy).toLowerCase()) ?? authorUser.id;
      const data = {
        type: mediaType,
        title: item.title,
        thumbnail: item.thumbnail || '',
        mediaUrl: item.mediaUrl || null,
        caption: item.caption,
        videoUrl: item.videoUrl || null,
        uploadDate: item.date ? new Date(item.date) : new Date(),
        uploadedBy: uploader
      };
      if (existing) await tx.galleryItem.update({ where: { id: item.id }, data });
      else await tx.galleryItem.create({ data: { id: item.id, ...data } });

      await tx.galleryTag.deleteMany({ where: { galleryItemId: item.id } });
      if (Array.isArray(item.tags) && item.tags.length > 0) {
        await tx.galleryTag.createMany({
          data: item.tags.map((tag: string) => ({ galleryItemId: item.id, tag: String(tag) }))
        });
      }
      await tx.contentMetric.upsert({
        where: { entityType_entityId: { entityType: EntityType.gallery, entityId: item.id } },
        create: { id: `metric-${EntityType.gallery}-${item.id}`, entityType: EntityType.gallery, entityId: item.id },
        update: {}
      });
      await seedDiscussionIfMissing(EntityType.gallery, item.id, item.comments ?? []);
      authorshipKeys.push({ entityType: 'gallery', entityId: item.id });
    }

    // 5. Map Markers (upsert canonical IDs; preserve custom non-seed markers)
    for (const m of mapData.markers ?? []) {
      await tx.mapMarker.upsert({
        where: { id: m.id },
        create: {
          id: m.id,
          name: m.name,
          status: toMapStatus(m.status),
          x: Number(m.x),
          y: Number(m.y),
          description: m.description || '',
          loreLink: m.loreLink || null
        },
        update: {
          name: m.name,
          status: toMapStatus(m.status),
          x: Number(m.x),
          y: Number(m.y),
          description: m.description || '',
          loreLink: m.loreLink || null
        }
      });
    }

    // 6. Verify ContentAuthorship revisions for all canon records
    authorshipVerified = await verifyCanonicalAuthorship(tx, authorshipKeys, authorUser.id);

    // 7. Append SyncChange entries only for changed revisions (keeps desktop sync accurate)
    const afterRevisions = await readContentRevisions(tx, authorshipKeys);
    for (const key of authorshipKeys) {
      if (key.entityType === 'news') continue;
      const mapKey = `${key.entityType}:${key.entityId}`;
      const before = existingKeysBefore.get(mapKey)?.revision;
      const after = afterRevisions.get(mapKey)?.revision;
      if (before === after) continue;

      if (key.entityType === 'project') {
        const proj = await tx.project.findUnique({ where: { id: key.entityId }, include: { patches: true } });
        if (proj) {
          await appendSyncChange(tx, { entity: 'project', id: proj.id, action: 'upsert', record: serializeProject(proj), actorId: authorUser.id });
          syncChangesAppended += 1;
        }
      } else if (key.entityType === 'gallery') {
        const gal = await tx.galleryItem.findUnique({ where: { id: key.entityId }, include: { tags: true, uploader: publicAuthor } });
        if (gal) {
          await appendSyncChange(tx, { entity: 'gallery', id: gal.id, action: 'upsert', record: serializeGalleryItem(gal), actorId: authorUser.id });
          syncChangesAppended += 1;
        }
      } else {
        const lore = await tx.loreItem.findUnique({ where: { id: key.entityId } });
        if (lore) {
          const docs = await tx.entityDoc.findMany({ where: { entityType: lore.category, entityId: lore.id } });
          await appendSyncChange(tx, {
            entity: 'lore',
            id: lore.id,
            action: 'upsert',
            record: { ...serializeLoreItem(lore, docs), loreCategory: entityTypeToCategory(lore.category) },
            actorId: authorUser.id
          });
          syncChangesAppended += 1;
        }
      }
    }
  }, { maxWait: 15_000, timeout: 60_000 });

  return {
    authorUsername: authorUser.username,
    projects: projects.length,
    lore: characters.length + places.length + technology.length + creatures.length + other.length + events.length,
    news: news.length,
    gallery: gallery.length,
    markers: (mapData.markers ?? []).length,
    authorshipVerified,
    syncChangesAppended
  };
}
