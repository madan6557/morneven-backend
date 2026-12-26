import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import test from 'node:test';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('existing content gets one verified owner, once', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  process.env.JWT_ACCESS_SECRET = 'assign-owner-access-key';
  process.env.JWT_REFRESH_SECRET = 'assign-owner-refresh-key';
  process.env.STORAGE_DRIVER = 'local';
  const { prisma } = await import('../../config/prisma.js');
  const { assignExistingContent } = await import('./assign-owner.js');
  const { getAuthorship } = await import('./service.js');
  const id = `owner-${randomUUID()}`;
  const action = 'authorship.owner-assigned';
  const user = (name: string) => prisma.user.create({ data: { username: `${name}-${id}`, email: `${name}-${id}@example.invalid`,
    level: 7, track: 'executive', role: 'author', passwordHash: 'test-fixture' } });
  const [owner, other] = [await user('owner'), await user('other')];
  const day = new Date('2026-01-02T00:00:00Z');
  const authorship = (entityType: 'project' | 'character' | 'gallery' | 'news', entityId = id) =>
    prisma.$transaction((db) => getAuthorship(db, { entityType, entityId }));
  try {
    await prisma.project.create({ data: { id, title: 'Project', status: 'Planning', shortDesc: 'S', fullDesc: 'F', updatedAt: day } });
    await prisma.loreItem.create({ data: { id, category: 'character', name: 'Character', shortDesc: 'S', fullDesc: 'F', updatedAt: day } });
    await prisma.galleryItem.create({ data: { id, type: 'image', title: 'Picture', caption: 'C', uploadedBy: other.id, uploadDate: day } });
    await prisma.news.create({ data: { id, text: 'News', authorId: other.id, publishDate: day } });

    assert.equal(await assignExistingContent('nobody-with-this-name'), 0);
    assert.equal((await authorship('character'))!.status, 'unverified');

    assert((await assignExistingContent(owner.username.toUpperCase())) >= 4);
    for (const type of ['project', 'character', 'gallery', 'news'] as const) {
      const entry = (await authorship(type))!;
      assert.deepEqual([type, entry.opId, entry.status], [type, owner.id, 'verified']);
    }
    assert.equal((await prisma.loreItem.findUniqueOrThrow({ where: { id } })).updatedAt.getTime(), day.getTime());
    const audit = await prisma.auditLog.findFirstOrThrow({ where: { action } });
    const { previous } = audit.metadata as { previous: { entityType: string; entityId: string; previous: string | null }[] };
    assert.equal(previous.find((item) => item.entityType === 'gallery' && item.entityId === id)!.previous, other.id);
    const change = await prisma.syncChange.findFirstOrThrow({ where: { entityId: id } });
    assert.equal((change.record as { uploadedBy: string }).uploadedBy, owner.username);

    await prisma.loreItem.update({ where: { id }, data: { fullDesc: 'Edited' } });
    assert.equal(await assignExistingContent(owner.username), 0);
    assert.equal((await authorship('character'))!.status, 'unverified');
  } finally {
    await prisma.auditLog.deleteMany({ where: { action } });
    await prisma.syncChange.deleteMany({ where: { entityId: id } });
    await prisma.contentAuthorship.deleteMany({ where: { entityId: id } });
    await prisma.project.deleteMany({ where: { id } });
    await prisma.loreItem.deleteMany({ where: { id } });
    await prisma.galleryItem.deleteMany({ where: { id } });
    await prisma.news.deleteMany({ where: { id } });
    await prisma.user.deleteMany({ where: { id: { in: [owner.id, other.id] } } });
    await prisma.$disconnect();
  }
});
