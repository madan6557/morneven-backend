import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import test from 'node:test';
import express from 'express';
import jwt from 'jsonwebtoken';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('moderators review OP submissions from a private queue and only approved revisions enable interactions', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  const accessSecret = 'authorship-fixture-access-key';
  process.env.JWT_ACCESS_SECRET = accessSecret;
  process.env.JWT_REFRESH_SECRET = 'authorship-fixture-refresh-key';
  process.env.SECURITY_LEVEL = '0';
  process.env.STORAGE_DRIVER = 'local';
  process.env.S3_ENDPOINT = 'http://127.0.0.1:9000';
  const { prisma } = await import('../../config/prisma.js');
  const { contentAuthorshipRouter } = await import('./router.js');
  const { getAuthorship } = await import('./service.js');
  const { projectsRouter } = await import('../projects/router.js');
  const { loreRouter } = await import('../lore/router.js');
  const { galleryRouter } = await import('../gallery/router.js');
  const { registerRealtimeClient } = await import('../../realtime/events.js');
  const app = express();
  app.use(express.json());
  app.use('/authorship', contentAuthorshipRouter);
  app.use('/projects', projectsRouter);
  app.use('/lore', loreRouter);
  app.use('/gallery', galleryRouter);
  const server = app.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  assert(address && typeof address === 'object');
  const origin = `http://127.0.0.1:${address.port}`;
  const suffix = randomUUID().slice(0, 8);
  const users = await Promise.all([7, 6, 2, 7].map((level, index) => prisma.user.create({ data: {
    username: `authorship-${level}-${index}-${suffix}`, email: `authorship-${level}-${index}-${suffix}@example.invalid`,
    level, track: 'executive', role: index === 0 ? 'author' : 'personel', passwordHash: 'test-fixture'
  } })));
  const [owner, reviewer, member, secondReviewer] = users.map(user => jwt.sign({ sub: user.id }, accessSecret));
  const realtimeEvents: string[] = [];
  const disconnectReviewer = registerRealtimeClient({ user: users[1], send: event => realtimeEvents.push(event) });
  const created: { id: string }[] = [];
  async function api(path: string, token: string, method = 'GET', body?: unknown, expected = 200) {
    const response = await fetch(origin + path, { method, headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body) });
    const payload = await response.json();
    assert.equal(response.status, expected, `${method} ${path}: ${JSON.stringify(payload)}`);
    return payload;
  }

  try {
    await api('/authorship/queue', member, 'GET', undefined, 403);
    await api('/authorship/queue?cursor=broken', reviewer, 'GET', undefined, 422);
    const search = `q=${encodeURIComponent(users[0].username)}`;
    for (const fixture of [
      { type: 'project', path: '/projects', base: { title: 'Project', status: 'Planning', shortDesc: 'Fixture', fullDesc: 'Placeholder' },
        revised: { fullDesc: 'Original project explanation' }, interaction: 'comments', body: { text: 'Hello' } },
      { type: 'gallery', path: '/gallery', base: { title: 'Gallery', caption: 'Placeholder' },
        revised: { caption: 'Original gallery explanation' }, interaction: 'reaction', body: { reaction: 'like' } },
      { type: 'character', path: '/lore/characters', base: { name: 'Character', shortDesc: 'Fixture', fullDesc: 'Placeholder' },
        revised: { fullDesc: 'Original character explanation' }, interaction: 'star', body: { starred: true } }
    ] as const) {
      realtimeEvents.length = 0;
      const { data: item } = await api(fixture.path, owner, 'POST', fixture.base, 201);
      created.push({ id: item.id });
      const key = `/authorship/${fixture.type}/${item.id}`;
      const path = `${fixture.path}/${item.id}`;
      const interaction = `${path}/${fixture.interaction}`;
      const blocked = await api(interaction, member, 'POST', fixture.body, 403);
      assert.equal(blocked.errorCode, 'CONTENT_AUTHORSHIP_UNVERIFIED');
      await api(`${key}/placeholder`, owner, 'POST');
      const { data: placeholder } = await api(key, owner);
      assert.equal(placeholder.status, 'ai-placeholder');
      const evidence = 'Original notes, incremental changes and dated working files.';
      await api(`${key}/submit`, owner, 'POST', { evidence, revision: placeholder.revision }, 409);

      await api(path, owner, 'PUT', fixture.revised);
      const { data: current } = await api(key, owner);
      assert.equal(current.status, 'unverified');
      const submission = { revision: current.revision, evidence };
      await api(`${key}/submit`, member, 'POST', submission, 403);
      await api(`${key}/submit`, owner, 'POST', submission);
      await api(`${key}/submit`, owner, 'POST', submission, 409);

      const queue = '/authorship/queue';
      const queueItem = `${queue}/${fixture.type}/${item.id}`;
      const list = `${queue}?entityType=${fixture.type}&${search}`;
      const { data: page } = await api(list, reviewer);
      assert.deepEqual(page.items.map((entry: { entityId: string }) => entry.entityId), [item.id]);
      assert.equal(page.items[0].opUsername, users[0].username);
      assert.equal(page.items[0].evidence, undefined);
      assert.equal(page.nextCursor, null);
      assert.deepEqual((await api(`${queue}?q=${encodeURIComponent(`@${users[0].username}`)}`, reviewer)).data.items.map(
        (entry: { entityId: string }) => entry.entityId), [item.id]);
      assert.equal((await api(list, owner)).data.items.length, 0);
      assert.equal((await api(`${queue}?q=nonexistent-${suffix}`, reviewer)).data.items.length, 0);
      await api(queueItem, owner, 'GET', undefined, 404);
      await api(queueItem, member, 'GET', undefined, 403);
      const { data: review } = await api(queueItem, secondReviewer);
      assert.equal(review.evidence, evidence);
      assert.equal(review.revision, current.revision);
      const notifications = await prisma.notification.findMany({ where: {
        sender: users[0].username, link: `/management?tab=authorship&review=${fixture.type}~${item.id}`
      } });
      assert.deepEqual(notifications.map(row => row.recipient).sort(), [users[1].username, users[3].username].sort());
      assert(notifications.every(row => !row.body?.includes(evidence)));
      assert.equal(realtimeEvents.filter(event => event === 'notification.created').length, 1);

      assert.equal((await api(key, reviewer)).data.evidence, evidence);
      assert.equal((await api(key, member)).data.evidence, undefined);
      await api(interaction, member, 'POST', fixture.body, 403);

      const decision = { revision: current.revision, submissionVersion: review.submissionVersion,
        approved: true, note: 'Reviewed dated source and revision history.' };
      await api(`${key}/review`, owner, 'POST', decision, 403);
      await api(`${key}/review`, member, 'POST', decision, 403);
      await api(`${key}/review`, reviewer, 'POST', decision);
      assert.equal(realtimeEvents.filter(event => event === 'authorship.queue.updated').length, 1);
      await api(queueItem, secondReviewer, 'GET', undefined, 404);
      assert.equal((await api(key, member)).data.interactionsEnabled, true);
      await api(interaction, member, 'POST', fixture.body);

      const edited = Object.fromEntries(Object.entries(fixture.revised).map(([field, value]) => [field, `${value} Changed after approval.`]));
      await api(path, owner, 'PUT', edited);
      await api(interaction, member, 'POST', fixture.body, 403);
      assert.equal((await api(key, member)).data.status, 'unverified');

      if (fixture.type === 'project') {
        const { data: changed } = await api(key, owner);
        await api(`${key}/submit`, owner, 'POST', { revision: changed.revision, evidence });
        const { data: beforeEdit } = await api(queueItem, reviewer);
        await api(path, owner, 'PUT', { fullDesc: 'Edited since the most recent submission.' });
        assert.equal((await api(list, reviewer)).data.items.length, 0);
        await api(queueItem, reviewer, 'GET', undefined, 404);
        await api(`${key}/review`, reviewer, 'POST', {
          ...decision, revision: beforeEdit.revision, submissionVersion: beforeEdit.submissionVersion
        }, 409);

        const { data: latest } = await api(key, owner);
        await api(`${key}/submit`, owner, 'POST', { revision: latest.revision, evidence });
        const { data: toReject } = await api(queueItem, secondReviewer);
        const rejection = { ...decision, revision: toReject.revision, submissionVersion: toReject.submissionVersion, approved: false };
        await api(`${key}/review`, secondReviewer, 'POST', rejection);
        assert.equal((await api(list, reviewer)).data.items.length, 0);
        assert.equal((await api(key, owner)).data.status, 'rejected');
        assert.equal((await api(key, owner)).data.reviewNote, decision.note);
        await api(interaction, member, 'POST', fixture.body, 403);
        await api(`${key}/submit`, owner, 'POST', { revision: latest.revision, evidence: `${evidence} Added workflow video.` });
        await api(`${key}/review`, reviewer, 'POST', { ...rejection, approved: true }, 409);
        const { data: resubmitted } = await api(queueItem, reviewer);
        assert.notEqual(resubmitted.submissionVersion, toReject.submissionVersion);
        await api(`${key}/review`, reviewer, 'POST', { ...rejection, submissionVersion: resubmitted.submissionVersion });
      } else if (fixture.type === 'character') {
        const { data: afterEdit } = await api(key, owner);
        await api(`${key}/submit`, owner, 'POST', { evidence, revision: afterEdit.revision });
        await api(`${key}/placeholder`, owner, 'POST');
        assert.equal((await api(list, reviewer)).data.items.length, 0);
        assert.equal(realtimeEvents.filter(event => event === 'authorship.queue.updated').length, 2);
      }
    }

    const news = Array.from({ length: 17 }, (_, index) => ({
      id: randomUUID(), authorId: users[0].id, text: `Queue fixture ${suffix} ${index}`,
      publishDate: new Date('2026-12-10T00:00:00.000Z')
    }));
    await prisma.news.createMany({ data: news });
    created.push(...news);
    for (const entry of news) {
      const key = { entityType: 'news', entityId: entry.id } as const;
      const current = await getAuthorship(prisma, key);
      assert(current);
      await prisma.contentAuthorship.create({ data: { ...key, reviewRevision: current.revision, reviewStatus: 'pending-review',
        evidence: 'Pagination fixture with identical submission timestamps.', updatedAt: entry.publishDate } });
    }
    const newsQueue = `/authorship/queue?entityType=news&q=${encodeURIComponent(`Queue fixture ${suffix.toUpperCase()}`)}`;
    const { data: firstPage } = await api(newsQueue, reviewer);
    assert.equal(firstPage.items.length, 16);
    assert(firstPage.nextCursor);
    const { data: secondPage } = await api(`${newsQueue}&cursor=${encodeURIComponent(firstPage.nextCursor)}`, reviewer);
    assert.equal(secondPage.nextCursor, null);
    const queuedIds = [...firstPage.items, ...secondPage.items].map(entry => entry.entityId);
    assert.deepEqual(queuedIds, news.map(entry => entry.id).sort());
    const obsolete = queuedIds.slice(0, 5);
    await prisma.news.updateMany({ where: { id: { in: obsolete } }, data: { body: "Revised while waiting" } });
    const { data: refilled } = await api(newsQueue, reviewer);
    assert.equal(refilled.nextCursor, null);
    assert.deepEqual(refilled.items.map((entry: { entityId: string }) => entry.entityId), queuedIds.slice(5));
  } finally {
    disconnectReviewer();
    server.close();
    const ids = created.map(item => item.id);
    await prisma.$transaction(async tx => {
      await tx.notification.deleteMany({ where: { sender: users[0].username } });
      await tx.contentAuthorship.deleteMany({ where: { entityId: { in: ids } } });
      await tx.contentReaction.deleteMany({ where: { entityId: { in: ids } } });
      await tx.comment.deleteMany({ where: { entityId: { in: ids } } });
      await tx.contentMetric.deleteMany({ where: { entityId: { in: ids } } });
      await tx.loreItem.deleteMany({ where: { id: { in: ids } } });
      await tx.galleryItem.deleteMany({ where: { id: { in: ids } } });
      await tx.project.deleteMany({ where: { id: { in: ids } } });
      await tx.news.deleteMany({ where: { id: { in: ids } } });
      await tx.user.deleteMany({ where: { id: { in: users.map(user => user.id) } } });
    });
    await prisma.$disconnect();
  }
});
