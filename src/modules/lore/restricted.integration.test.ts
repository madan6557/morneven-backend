import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import test from 'node:test';
import express from 'express';
import jwt from 'jsonwebtoken';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('restricted lore never reaches a reader below its level', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  const accessSecret = 'restricted-lore-access-key';
  process.env.JWT_ACCESS_SECRET = accessSecret;
  process.env.JWT_REFRESH_SECRET = 'restricted-lore-refresh-key';
  process.env.SECURITY_LEVEL = '0';
  process.env.STORAGE_DRIVER = 'local';
  const { prisma } = await import('../../config/prisma.js');
  const { loreRouter } = await import('./router.js');
  const { projectsRouter } = await import('../projects/router.js');
  const { syncRouter } = await import('../sync/router.js');
  const { commandCenterRouter } = await import('../command-center/router.js');
  const { activityRouter } = await import('../activity/router.js');
  const app = express();
  app.use(express.json());
  app.use('/lore', loreRouter);
  app.use('/projects', projectsRouter);
  app.use('/sync', syncRouter);
  app.use('/command-center', commandCenterRouter);
  app.use('/activity', activityRouter);
  const server = app.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  assert(address && typeof address === 'object');
  const origin = `http://127.0.0.1:${address.port}`;

  const suffix = randomUUID().slice(0, 8);
  const low = `lowsecret${suffix}`;
  const high = `highsecret${suffix}`;
  const open = `openword${suffix}`;
  const fullDesc = `${open} [L3+]${low}[/L3+] [L5+ track=field]${high}[/L5+]`;
  const users = await Promise.all([2, 4, 6].map((level) => prisma.user.create({ data: {
    username: `restricted-${level}-${suffix}`, email: `restricted-${level}-${suffix}@example.invalid`,
    level, track: 'executive', role: 'personel', passwordHash: 'test-fixture'
  } })));
  const [member, lead, writer] = users.map((user) => jwt.sign({ sub: user.id }, accessSecret));
  const guest = jwt.sign({ sub: 'guest', role: 'guest', level: 0, track: 'executive' }, accessSecret);
  const readers = [
    { name: 'guest', token: guest, low: false, high: false },
    { name: 'L2', token: member, low: false, high: false },
    { name: 'L4', token: lead, low: true, high: false },
    { name: 'L6', token: writer, low: true, high: true }
  ];
  const ids: string[] = [];
  const api = async (path: string, token: string, method = 'GET', body?: unknown, expected = 200) => {
    const response = await fetch(origin + path, { method, headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body) });
    const text = await response.text();
    assert.equal(response.status, expected, `${method} ${path}: ${text.slice(0, 300)}`);
    return text;
  };

  try {
    const before = (await prisma.syncChange.aggregate({ _max: { sequence: true } }))._max.sequence?.toString() ?? '0';
    const lore = JSON.parse(await api('/lore/characters', writer, 'POST', { name: `Character ${suffix}`, shortDesc: 'Fixture', fullDesc }, 201)).data;
    const project = JSON.parse(await api('/projects', writer, 'POST', { title: `Project ${suffix}`, status: 'Planning', shortDesc: 'Fixture', fullDesc }, 201)).data;
    ids.push(lore.id, project.id);
    assert.equal(lore.fullDesc, fullDesc);
    assert.equal(project.fullDesc, fullDesc);

    const paths = [
      `/lore/characters/${lore.id}`, `/lore/characters?ids=${lore.id}`, `/projects/${project.id}`, `/projects?ids=${project.id}`,
      '/sync/bootstrap', `/sync/changes?after=${before}`
    ];
    for (const reader of readers) {
      for (const path of paths) {
        const text = await api(path, reader.token);
        assert(text.includes(open), `${reader.name} ${path} has the open text`);
        assert.equal(text.includes(low), reader.low, `${reader.name} ${path} L3 text`);
        assert.equal(text.includes(high), reader.high, `${reader.name} ${path} L5 text`);
        assert(text.includes('[L5+ track=field]'), `${reader.name} ${path} keeps the lock`);
      }
      const home = await api('/command-center', reader.token);
      if (!reader.high) assert(!home.includes(high), `${reader.name} command center`);

      // A search must not confirm words the reader cannot read.
      const found = async (path: string, id: string) => (await api(path, reader.token)).includes(id);
      for (const [word, allowed] of [[open, true], [low, reader.low], [high, reader.high]] as const) {
        assert.equal(await found(`/lore/characters?q=${word}`, lore.id), allowed, `${reader.name} lore search ${word}`);
        assert.equal(await found(`/projects?q=${word}`, project.id), allowed, `${reader.name} project search ${word}`);
        if (reader.name !== 'guest') {
          assert.equal(await found(`/activity/content?q=${word}`, lore.id), allowed, `${reader.name} activity search ${word}`);
        }
      }
    }

    const redacted = JSON.parse(await api(`/lore/characters/${lore.id}`, member)).data.fullDesc;
    await api(`/lore/characters/${lore.id}`, writer, 'PUT', { fullDesc: redacted }, 409);
    await api(`/projects/${project.id}`, writer, 'PUT', { fullDesc: redacted }, 409);
    assert.equal((await prisma.loreItem.findUniqueOrThrow({ where: { id: lore.id } })).fullDesc, fullDesc);
    await api(`/lore/characters/${lore.id}`, writer, 'PUT', { fullDesc: `${fullDesc} edited` });
    assert.equal((await prisma.loreItem.findUniqueOrThrow({ where: { id: lore.id } })).fullDesc, `${fullDesc} edited`);
  } finally {
    await prisma.contentMetric.deleteMany({ where: { entityId: { in: ids } } });
    await prisma.contentViewEvent.deleteMany({ where: { entityId: { in: ids } } });
    await prisma.syncChange.deleteMany({ where: { entityId: { in: ids } } });
    await prisma.loreItem.deleteMany({ where: { id: { in: ids } } });
    await prisma.project.deleteMany({ where: { id: { in: ids } } });
    await prisma.user.deleteMany({ where: { id: { in: users.map((user) => user.id) } } });
    server.close();
    await prisma.$disconnect();
  }
});
