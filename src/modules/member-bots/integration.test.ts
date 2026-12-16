import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import test from 'node:test';
import express from 'express';
import jwt from 'jsonwebtoken';
import { MornevenBotRuntime } from '../../integrations/bot-runtime.js';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('bot access and quotas, owner pairing, Chat Morneven permissions, and result idempotency', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  const accessSecret = 'morneven-bot-fixture-access-key';
  process.env.JWT_ACCESS_SECRET = accessSecret;
  process.env.JWT_REFRESH_SECRET = 'morneven-bot-fixture-refresh-key';
  process.env.SECURITY_LEVEL = '0';
  process.env.STORAGE_DRIVER = 'local';
  process.env.S3_ENDPOINT = 'http://127.0.0.1:9000';
  const { prisma } = await import('../../config/prisma.js');
  const { memberBotsRouter, botRuntimeRouter } = await import('./router.js');
  const { botApiContentRouter, botContentRouter } = await import('./content.js');
  const { chatRouter } = await import('../chat/router.js');
  const { contentAuthorshipRouter } = await import('../content-authorship/router.js');
  const app = express();
  app.use(express.json());
  app.use('/v1/bot-manager/owned', memberBotsRouter);
  app.use('/v1/chat', chatRouter);
  app.use('/v1/content-authorship', contentAuthorshipRouter);
  app.use('/v1/bot-runtime/jobs/:id/content', botContentRouter);
  app.use('/v1/bot-runtime', botRuntimeRouter);
  app.use('/v1/bot-api/content', botApiContentRouter);
  const server = app.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  assert(address && typeof address === 'object');
  const url = `http://127.0.0.1:${address.port}`;
  const suffix = randomUUID().slice(0, 8);
  const users = [] as string[];
  let accountId: string | null = null;
  let botId: string | undefined;
  let groupId: string | undefined;
  const loreIds: string[] = [];
  try {
    const [owner, member] = await Promise.all(['owner', 'member'].map(name => prisma.user.create({ data: {
      username: `${name}-${suffix}`, email: `${name}-${suffix}@example.invalid`, passwordHash: 'fixture',
      ...(name === 'owner' ? { role: 'author' as const, level: 7 } : { level: 2 })
    } })));
    users.push(owner.id, member.id);
    const ownerToken = jwt.sign({ sub: owner.id }, accessSecret);
    const memberToken = jwt.sign({ sub: member.id }, accessSecret);
    const request = (path: string, token: string, method: string, body?: unknown) => fetch(`${url}/v1${path}`, { method,
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) });
    async function api(path: string, token: string, method = 'GET', body?: unknown, status = 200) {
      const response = await request(path, token, method, body);
      const payload = await response.json();
      assert.equal(response.status, status, `${method} ${path}: ${JSON.stringify(payload)}`);
      return payload.data;
    }

    const root = '/bot-manager/owned';
    await api(`${root}/runtime-pairing`, memberToken, 'POST', { runtime: 'zeroclaw' }, 403);
    const connector = new MornevenBotRuntime(url);
    const superseded = await api(`${root}/runtime-pairing`, ownerToken, 'POST', { runtime: 'nanobot' });
    const current = await api(`${root}/runtime-pairing`, ownerToken, 'POST', { runtime: 'zeroclaw' });
    assert.deepEqual(await api(root, ownerToken), []);
    await assert.rejects(connector.pair(superseded.code), { status: 401 });
    const exchanges = await Promise.allSettled([connector.pair(current.code), connector.pair(current.code)]);
    const successes = exchanges.filter(result => result.status === 'fulfilled');
    assert.equal(successes.length, 1);
    assert.equal(exchanges.filter(result => result.status === 'rejected').length, 1);
    const attached = new MornevenBotRuntime(url, successes[0].value.token);
    assert.equal((await attached.config()).runtime, 'zeroclaw');
    assert.equal((await attached.config()).active, false);
    assert.equal((await attached.config()).username, null);
    assert.equal(await attached.claim(), null);
    for (const entry of ['openclaw', 'nanobot']) {
      const { code } = await api(`${root}/runtime-pairing`, ownerToken, 'POST', { runtime: entry });
      const binding = await connector.pair(code);
      assert.equal((await new MornevenBotRuntime(url, binding.token).config()).runtime, entry);
    }
    const [ownLore, otherLore] = await Promise.all([owner, member].map(user => prisma.loreItem.create({ data: {
      category: 'character', creatorId: user.id, name: `Fixture character ${user.username}`, shortDesc: 'Fixture appearance', fullDesc: 'Fixture story'
    } })));
    loreIds.push(ownLore.id, otherLore.id);
    await api(root, ownerToken, 'POST', { name: 'Unowned character', loreCharacterId: otherLore.id }, 404);
    const created = await api(root, ownerToken, 'POST', { name: 'Fixture bot', loreCharacterId: ownLore.id, allowContent: true, allowMemberChat: true }, 201);
    botId = created.id;
    await api(root, memberToken, 'GET', undefined, 403);
    await api(root, memberToken, 'POST', { name: 'PL2 cannot create' }, 403);
    await api(`${root}/directory`, memberToken);
    await prisma.user.update({ where: { id: member.id }, data: { level: 3 } });
    assert.deepEqual(await api(root, memberToken), []);
    await api(`${root}/${botId}/backup`, memberToken, 'GET', undefined, 404);
    await api(`${root}/${botId}/pairing`, memberToken, 'POST', {}, 404);
    const simultaneous = await Promise.all(['First bot', 'Concurrent bot'].map(name => request(root, memberToken, 'POST', { name })));
    assert.deepEqual(simultaneous.map(response => response.status).sort(), [201, 409]);
    for (const response of simultaneous) {
      const payload = await response.json();
      if (response.status === 409) assert.equal(payload.errorCode, 'BOT_QUOTA_REACHED');
    }
    const limited = await api(`${root}/overview`, memberToken);
    assert.equal(limited.limit, 1);
    assert.equal(limited.bots.length, 1);
    assert.equal(limited.bots[0].active, false);
    await api(`${root}/runtime-pairing`, memberToken, 'POST', { runtime: 'nanobot' }, 409);
    for (const [level, limit, create] of [[4, 2, true], [5, 2, false], [6, 3, true]] as const) {
      await prisma.user.update({ where: { id: member.id }, data: { level } });
      if (create) await api(root, memberToken, 'POST', { name: `PL${level} bot` }, 201);
      await api(root, memberToken, 'POST', { name: `Over PL${level} quota` }, 409);
      assert.equal((await api(`${root}/overview`, memberToken)).limit, limit);
    }
    await prisma.user.update({ where: { id: member.id }, data: { level: 7 } });
    await api(root, memberToken, 'POST', { name: 'Fourth bot' }, 201);
    await api(root, memberToken, 'POST', { name: 'Fifth bot' }, 201);
    assert.equal((await api(`${root}/overview`, memberToken)).limit, null);
    await prisma.user.update({ where: { id: member.id }, data: { level: 3 } });
    await api(root, memberToken, 'POST', { name: 'Over quota after demotion' }, 409);
    await api(`${root}/${botId}/active`, ownerToken, 'PUT', { active: true });
    accountId = (await prisma.memberBot.findUniqueOrThrow({ where: { id: botId } })).accountId;
    assert(accountId);
    assert((await prisma.user.findUniqueOrThrow({ where: { id: accountId } })).isBot);

    const { code } = await api(`${root}/${botId}/pairing`, ownerToken, 'POST', {});
    const { token } = await new MornevenBotRuntime(url).pair(code);
    await assert.rejects(new MornevenBotRuntime(url).pair(code), { status: 401 });
    const runtime = new MornevenBotRuntime(url, token);
    const config = await runtime.config();
    assert.equal(config.id, botId);
    assert.equal(config.loreCharacter?.id, ownLore.id);
    assert(config.policy.rules.some(rule => rule.id === 'human-authorship'));
    assert.equal(await runtime.claim(), null);

    const tokenPath = `${root}/${botId}/api-tokens`;
    await api(tokenPath, memberToken, 'POST', { name: 'Non-owner', scope: 'manage' }, 404);
    const readToken = await api(tokenPath, ownerToken, 'POST', { name: 'Read fixture', scope: 'read' }, 201);
    const editToken = await api(tokenPath, ownerToken, 'POST', { name: 'Edit fixture', scope: 'manage' }, 201);
    const listedTokens = await api(tokenPath, ownerToken);
    assert.equal(listedTokens.length, 2);
    assert(listedTokens.every((entry: object) => !('token' in entry) && !('digest' in entry)));
    await api('/bot-runtime/config', editToken.token, 'GET', undefined, 401);
    await api('/bot-api/content/news', token, 'GET', undefined, 401);
    await api('/bot-api/content/news', readToken.token);
    await api('/bot-api/content/news', readToken.token, 'POST', { text: 'Read-only token' }, 403);
    await api('/bot-api/content/settings/migrations', editToken.token, 'GET', undefined, 404);
    await api('/bot-api/content/news', editToken.token, 'POST', { text: 'Missing idempotency key' }, 422);

    const apiNews = { text: `Content API fixture ${suffix}` };
    const writeFromApi = (body: { text: string }) => fetch(`${url}/v1/bot-api/content/news`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${editToken.token}`, 'Content-Type': 'application/json', 'Idempotency-Key': `api-news-${suffix}` },
      body: JSON.stringify(body)
    });
    const directWrite = await writeFromApi(apiNews);
    assert.equal(directWrite.status, 201);
    const apiItem = (await directWrite.json()).data;
    assert.equal((await api(`/content-authorship/news/${apiItem.id}`, ownerToken)).status, 'ai-placeholder');
    const retry = await writeFromApi(apiNews);
    assert.deepEqual((await retry.json()).data, { alreadyApplied: true });
    assert.equal((await writeFromApi({ text: 'Conflicting content' })).status, 409);
    assert.equal(await prisma.news.count({ where: { authorId: owner.id, text: apiNews.text } }), 1);
    await api(`${tokenPath}/${readToken.id}`, ownerToken, 'DELETE');
    await api('/bot-api/content/news', readToken.token, 'GET', undefined, 401);
    const tokenAudit = await api(`${root}/${botId}/activity`, ownerToken);
    assert(tokenAudit.some((entry: { action: string }) => entry.action === 'bot.api.content.finished'));
    assert(!JSON.stringify(tokenAudit).includes(editToken.token));

    const ownerDm = await api('/chat/bot-dm', ownerToken, 'POST', { botId });
    await prisma.user.update({ where: { id: member.id }, data: { level: 2 } });
    const available = await api(`${root}/directory`, memberToken);
    assert(available.some((bot: { id: string }) => bot.id === botId));
    const memberDm = await api('/chat/bot-dm', memberToken, 'POST', { botId });
    assert.notEqual(ownerDm.id, memberDm.id);
    const key = `fixture-${suffix}`;
    await api('/chat/messages', memberToken, 'POST', { conversationId: memberDm.id, clientId: key, text: 'buat berita', botContent: true }, 403);
    const incoming = { conversationId: ownerDm.id, clientId: key, text: 'Buat berita. token=never-record-this', botContent: true };
    const message = await api('/chat/messages', ownerToken, 'POST', incoming, 201);
    assert.equal((await api('/chat/messages', ownerToken, 'POST', incoming)).id, message.id);
    const job = await runtime.claim();
    assert(job && job.mode === 'content' && job.audience === 'owner');
    const write = { text: `Fixture news ${suffix}` };
    const placeholder = await runtime.content<{ id: string }>(job, 'POST', '/news', write, `test-news-${suffix}`);
    const source = await api(`/content-authorship/news/${placeholder.id}`, ownerToken);
    assert.equal(source.status, 'ai-placeholder');
    assert.equal(source.interactionsEnabled, false);
    assert.deepEqual(await runtime.content(job, 'POST', '/news', write, `test-news-${suffix}`), { alreadyApplied: true });
    assert.deepEqual(await runtime.content(job, 'POST', '/news', write, `different-key-${suffix}`), { alreadyApplied: true });
    assert.equal(await prisma.news.count({ where: { authorId: owner.id, text: write.text } }), 1);
    await prisma.user.update({ where: { id: owner.id }, data: { level: 1 } });
    await api('/bot-api/content/news', editToken.token, 'GET', undefined, 403);
    await api(`${root}/${botId}/activity`, ownerToken, 'GET', undefined, 403);
    await assert.rejects(runtime.content(job, 'POST', '/news', { text: 'A different write after access was revoked' }, `denied-news-${suffix}`), { status: 403 });
    const completed = await runtime.complete(job, 'Beritanya sudah dibuat.');
    assert.deepEqual(await runtime.complete(job, 'Tidak boleh membuat balasan kedua.'), completed);
    const page = await api(`/chat/conversations/${ownerDm.id}/messages?cursor=latest`, ownerToken);
    assert.equal(page.messages.length, 2);
    assert.equal(page.messages[1].botIdentityId, botId);
    assert.equal(page.messages[1].replyTo.messageId, message.id);
    await api(`/chat/conversations/${ownerDm.id}/messages?q=berita`, memberToken, 'GET', undefined, 403);
    const search = await api(`/chat/conversations/${ownerDm.id}/messages?q=beritanya`, ownerToken);
    assert.equal(search.messages.length, 1);
    assert.equal(await runtime.claim(), null);

    await prisma.user.update({ where: { id: owner.id }, data: { level: 7 } });
    await prisma.user.update({ where: { id: member.id }, data: { level: 3 } });
    const logs = await api(`${root}/${botId}/activity`, ownerToken);
    assert(logs.some((entry: { action: string }) => entry.action === 'bot.content.finished'));
    assert(!JSON.stringify(logs).includes('never-record-this'));
    assert(JSON.stringify(logs).includes('[redacted]'));
    await api(`${root}/${botId}/activity`, memberToken, 'GET', undefined, 404);

    await prisma.chatMessage.createMany({ data: Array.from({ length: 105 }, (_, index) => ({
      conversationId: memberDm.id, author: member.username, text: `History message ${index + 1}`, serverSequence: index + 1
    })) });
    const latest = await api(`/chat/conversations/${memberDm.id}/messages?cursor=latest`, memberToken);
    assert.equal(latest.messages.at(-1).serverSequence, 105);
    assert.equal(latest.nextCursor, 56);
    const older = await api(`/chat/conversations/${memberDm.id}/messages?cursor=${latest.nextCursor}`, memberToken);
    assert.equal(older.messages.at(-1).serverSequence, 55);
    const located = await api(`/chat/conversations/${memberDm.id}/messages?around=${older.messages[0].id}`, memberToken);
    assert(located.messages.some((item: { id: string }) => item.id === older.messages[0].id));

    const group = await api('/chat/groups', ownerToken, 'POST', { name: `fixture-${suffix}`, invitees: [member.username] }, 201);
    groupId = group.id;
    assert.equal(group.botPolicy.mode, 'mention-only');
    await api(`/chat/conversations/${groupId}/invites/accept`, memberToken, 'POST', {});
    await api(`/chat/conversations/${groupId}/bot-policy`, ownerToken, 'PATCH', { mode: 'mention-only', allowedIdentityIds: [botId] });
    await api('/chat/messages', memberToken, 'POST', { conversationId: groupId, text: 'A regular message without an address' }, 201);
    assert.equal(await runtime.claim(), null);
    const identity = await prisma.user.findUniqueOrThrow({ where: { id: accountId } });
    await api('/chat/messages', memberToken, 'POST', { conversationId: groupId, text: `@${identity.username} hi` }, 201);
    const groupJob = await runtime.claim();
    assert(groupJob && groupJob.mode === 'chat' && groupJob.audience === 'member');
    await api(`/chat/conversations/${groupId}/bot-policy`, ownerToken, 'PATCH', { mode: 'disabled' });
    await assert.rejects(runtime.complete(groupJob, 'late response'), { status: 409 });

    const replacement = await api(`${root}/${botId}/pairing`, ownerToken, 'POST', {});
    const paired = await new MornevenBotRuntime(url).pair(replacement.code);
    await assert.rejects(runtime.claim(), { status: 401 });
    await api(`${root}/${botId}/connection`, ownerToken, 'DELETE');
    await assert.rejects(new MornevenBotRuntime(url, paired.token).claim(), { status: 401 });
  } finally {
    server.close();
    if (groupId) await prisma.chatConversation.deleteMany({ where: { id: groupId } });
    if (botId) {
      await prisma.chatConversation.deleteMany({ where: { memberBotId: botId } });
    }
    await prisma.memberBot.deleteMany({ where: { ownerId: { in: users } } });
    const fixtureNews = await prisma.news.findMany({ where: { authorId: { in: users } }, select: { id: true } });
    await prisma.contentAuthorship.deleteMany({ where: { entityType: 'news', entityId: { in: fixtureNews.map(news => news.id) } } });
    await prisma.news.deleteMany({ where: { authorId: { in: users } } });
    await prisma.loreItem.deleteMany({ where: { id: { in: loreIds } } });
    await prisma.user.deleteMany({ where: { id: { in: accountId ? [...users, accountId] : users } } });
    await prisma.$disconnect();
  }
});
