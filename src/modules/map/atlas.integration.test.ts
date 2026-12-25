import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import test from 'node:test';
import express from 'express';
import jwt from 'jsonwebtoken';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('only a PL-7 author publishes the atlas, and a stale draft never overwrites a newer map', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  const accessSecret = 'morneven-atlas-fixture-access-key';
  process.env.JWT_ACCESS_SECRET = accessSecret;
  process.env.JWT_REFRESH_SECRET = 'morneven-atlas-fixture-refresh-key';
  process.env.STORAGE_DRIVER = 'local';
  process.env.S3_ENDPOINT = 'http://127.0.0.1:9000';
  const { prisma } = await import('../../config/prisma.js');
  const { mapRouter } = await import('./router.js');
  const { noEdits } = await import('./atlas-edits.js');
  const before = await prisma.mapAtlasRevision.findMany();
  assert.equal(before.length, 0, 'this test needs a database without a published atlas');

  const app = express();
  app.use(express.json({ limit: '1mb' }));
  app.use('/map', mapRouter);
  const server = app.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  assert(address && typeof address === 'object');
  const base = `http://127.0.0.1:${address.port}/map`;
  const users: string[] = [];
  const account = async (role: 'author' | 'admin', level: number) => {
    const name = `atlas-${randomUUID().slice(0, 8)}`;
    const user = await prisma.user.create({
      data: { username: name, email: `${name}@example.invalid`, passwordHash: 'fixture', role, level }
    });
    users.push(user.id);
    return jwt.sign({ sub: user.id }, accessSecret, { algorithm: 'HS256', expiresIn: '5m' });
  };
  const call = async (path: string, token?: string, body?: unknown) => {
    const res = await fetch(base + path, {
      method: body ? 'PUT' : 'GET',
      headers: { 'content-type': 'application/json', ...(token ? { authorization: `Bearer ${token}` } : {}) },
      body: body ? JSON.stringify(body) : undefined
    });
    return { status: res.status, body: (await res.json()) as any };
  };

  try {
    const author = await account('author', 7);
    const admin = await account('admin', 7);
    const junior = await account('author', 6);
    const edits = { ...noEdits(), land: { set: [{ id: 'land-new', d: 'M0,0 10,0 10,10Z' }], del: ['land-old'] } };

    const empty = await call('/atlas');
    assert.deepEqual([empty.status, empty.body.data.revision, empty.body.data.edits], [200, 0, noEdits()]);

    assert.equal((await call('/atlas', undefined, { baseRevision: 0, edits })).status, 401);
    for (const token of [admin, junior]) {
      assert.equal((await call('/atlas', token, { baseRevision: 0, edits })).status, 403);
      assert.equal((await call('/atlas/history', token)).status, 403);
    }
    assert.equal((await call('/atlas', author, { baseRevision: 0, edits: { land: 1 } })).status, 422);

    const first = await call('/atlas', author, { baseRevision: 0, edits, note: 'New island' });
    assert.deepEqual([first.status, first.body.data.revision], [200, 1]);
    assert.deepEqual((await call('/atlas')).body.data.edits, edits);
    assert.equal('authorName' in (await call('/atlas')).body.data, false);

    const stale = await call('/atlas', author, { baseRevision: 0, edits: noEdits() });
    assert.deepEqual([stale.status, stale.body.errorCode], [409, 'MAP_REVISION_CONFLICT']);
    const race = await Promise.all([1, 2, 3].map(() => call('/atlas', author, { baseRevision: 1, edits: noEdits() })));
    assert.deepEqual(race.map((r) => r.status).sort(), [200, 409, 409]);

    const history = (await call('/atlas/history', author)).body.data;
    assert.deepEqual(history.map((r: any) => [r.revision, r.note]), [[2, ''], [1, 'New island']]);
    assert.deepEqual((await call('/atlas/history/1', author)).body.data.edits, edits);
    assert.equal((await call('/atlas/history/99', author)).status, 404);
    assert.equal((await call('/atlas/history/abc', author)).status, 404);
  } finally {
    server.close();
    await prisma.mapAtlasRevision.deleteMany();
    await prisma.auditLog.deleteMany({ where: { action: 'map.atlas.publish' } });
    await prisma.user.deleteMany({ where: { id: { in: users } } });
    await prisma.$disconnect();
  }
});
