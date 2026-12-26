import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import test from 'node:test';
import type { AuthUser } from '../../types/auth.js';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('the sync keeps the likes and dislikes of a character and still drops reaction counts', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  process.env.JWT_ACCESS_SECRET = 'sync-lists-access-key';
  process.env.JWT_REFRESH_SECRET = 'sync-lists-refresh-key';
  process.env.STORAGE_DRIVER = 'local';
  const { prisma } = await import('../../config/prisma.js');
  const { bootstrapSnapshot, listChanges, pushChanges, syncRecord } = await import('./service.js');
  const id = `sync-lists-${randomUUID()}`;
  const writer = await prisma.user.create({ data: { username: id, email: `${id}@example.invalid`, level: 7, track: 'executive',
    role: 'author', passwordHash: 'test-fixture' } });
  const user = { id: writer.id, username: writer.username, role: writer.role, level: 7, track: writer.track } as AuthUser;
  const push = async (fields: object, baseSequence: string | null) => {
    const result = await pushChanges(user, 'desktop', [{ opId: randomUUID(), entity: 'lore', id, action: 'upsert', baseSequence,
      record: { loreCategory: 'characters', name: 'Fixture', shortDesc: 'Short', fullDesc: 'Full', ...fields } }]);
    assert.deepEqual([result.conflicts, result.rejected], [[], []]);
    return result.applied[0] as { sequence: string; record: { likes?: unknown; dislikes?: unknown; shortDesc: string } };
  };
  try {
    assert.deepEqual(syncRecord({ likes: 4, dislikes: 1, views: 9, title: 'Picture' }), { title: 'Picture' });

    const first = await push({ likes: ['Tea'], dislikes: ['Noise'] }, null);
    assert.deepEqual([first.record.likes, first.record.dislikes], [['Tea'], ['Noise']]);

    const old = await push({ shortDesc: 'Edited by an older app' }, first.sequence);
    assert.equal(old.record.shortDesc, 'Edited by an older app');
    assert.deepEqual([old.record.likes, old.record.dislikes], [['Tea'], ['Noise']]);

    const cleared = await push({ likes: [], dislikes: ['Rain'] }, old.sequence);
    assert.deepEqual([cleared.record.likes, cleared.record.dislikes], [[], ['Rain']]);

    const { changes } = await listChanges(old.sequence, 500, 7);
    const pulled = changes.find((change) => change.id === id)!.record as { dislikes: unknown };
    assert.deepEqual(pulled.dislikes, ['Rain']);
    const lore = (await bootstrapSnapshot(7)).lore as { id: string; dislikes: unknown }[];
    assert.deepEqual(lore.find((item) => item.id === id)!.dislikes, ['Rain']);
  } finally {
    await prisma.syncChange.deleteMany({ where: { entityId: id } });
    await prisma.contentMetric.deleteMany({ where: { entityId: id } });
    await prisma.loreItem.deleteMany({ where: { id } });
    await prisma.user.delete({ where: { id: writer.id } });
    await prisma.$disconnect();
  }
});
