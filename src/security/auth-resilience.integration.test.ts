import assert from 'node:assert/strict';
import { spawn, type ChildProcess } from 'node:child_process';
import { generateKeyPairSync, randomUUID } from 'node:crypto';
import { createServer as createWebServer } from 'node:http';
import { connect, createServer, type Server, type Socket } from 'node:net';
import { after, before, test } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import { PrismaClient } from '@prisma/client';
import jwt from 'jsonwebtoken';
import { getAuthorship } from '../modules/content-authorship/service.js';

// Runs the real server against TEST_DATABASE_URL through a local relay, so a
// database outage can be switched on and off.
const databaseUrl = process.env.TEST_DATABASE_URL;
const skip = databaseUrl ? false : 'TEST_DATABASE_URL is not set';
const accessSecret = 'integration-access-secret-0123456789';

const sockets = new Set<Socket>();
let offline = false;
let relay: Server;
let backend: ChildProcess;
// WARD publishes the key that its orders are signed with.
const wardKey = generateKeyPairSync('rsa', { modulusLength: 2048 });
let wardOnline = true;
const ward = createWebServer((_req, res) => {
  res.statusCode = wardOnline ? 200 : 503;
  res.end(JSON.stringify({ keys: [{ ...wardKey.publicKey.export({ format: 'jwk' }), kid: 'ward', alg: 'RS256', use: 'sig' }] }));
});
let wardOrigin = '';
let base = '';
let output = '';

const freePort = () => new Promise<number>((resolve) => {
  const probe = createServer().listen(0, '127.0.0.1', () => {
    const { port } = probe.address() as { port: number };
    probe.close(() => resolve(port));
  });
});
const outage = async (active: boolean) => {
  offline = active;
  if (active) for (const socket of sockets) socket.destroy();
  else await sleep(200);
};
const call = async (path: string, options: { method?: string; token?: string; body?: unknown } = {}) => {
  const response = await fetch(base + path, {
    method: options.method ?? 'GET',
    headers: { 'content-type': 'application/json', ...(options.token ? { authorization: `Bearer ${options.token}` } : {}) },
    body: options.body ? JSON.stringify(options.body) : undefined,
    signal: AbortSignal.timeout(25_000)
  });
  return { status: response.status, data: ((await response.json()) as { data?: any }).data };
};
const register = async () => {
  const username = `t${randomUUID().slice(0, 12)}`;
  const email = `${username}@example.test`;
  const password = 'integration-password';
  const { status, data } = await call('/api/auth/register', { method: 'POST', body: { username, email, password } });
  assert.equal(status, 200);
  return { username, email, password, ...data } as { username: string; email: string; password: string; token: string; refreshToken: string };
};

before(async () => {
  if (!databaseUrl) return;
  const target = new URL(databaseUrl);
  relay = createServer((client) => {
    if (offline) return void client.destroy();
    const upstream = connect(Number(target.port || 5432), target.hostname);
    for (const [from, to] of [[client, upstream], [upstream, client]] as const) {
      sockets.add(from);
      from.on('error', () => to.destroy());
      from.on('close', () => { sockets.delete(from); to.destroy(); });
      from.pipe(to);
    }
  });
  await new Promise<void>((resolve) => relay.listen(0, '127.0.0.1', resolve));
  const proxied = new URL(databaseUrl);
  proxied.hostname = '127.0.0.1';
  proxied.port = String((relay.address() as { port: number }).port);
  await new Promise<void>((resolve) => ward.listen(0, '127.0.0.1', resolve));
  wardOrigin = `http://127.0.0.1:${(ward.address() as { port: number }).port}`;
  const port = await freePort();
  base = `http://127.0.0.1:${port}`;
  backend = spawn(process.execPath, ['--import', 'tsx', 'src/server.ts'], {
    env: {
      ...process.env, DATABASE_URL: proxied.toString(), JWT_ACCESS_SECRET: accessSecret, JWT_REFRESH_SECRET: `${accessSecret}-refresh`,
      NODE_ENV: 'test', HOST: '127.0.0.1', PORT: String(port), SECURITY_LEVEL: '5', RATE_LIMIT_MAX: '100000', AUTH_RATE_LIMIT_MAX: '1000',
      WARD_ORIGIN: wardOrigin
    }
  });
  for (const stream of [backend.stdout, backend.stderr]) stream?.on('data', (chunk) => { output += chunk; });
  for (let i = 0; i < 100; i += 1) {
    if (await fetch(`${base}/ready`).then((r) => r.ok, () => false)) return;
    await sleep(200);
  }
  throw new Error(`Backend did not start: ${output}`);
});

after(async () => {
  if (!databaseUrl) return;
  backend.kill('SIGTERM');
  for (const socket of sockets) socket.destroy();
  relay.close();
  ward.close();
});

// These run before the outages, which leave closed connections in the pool.
const signOrder = (action: string, subject: string, options: jwt.SignOptions = {}, key = wardKey.privateKey) =>
  jwt.sign({}, key, {
    algorithm: 'RS256', keyid: 'ward', issuer: wardOrigin, audience: `https://api.morneven.com/auth/ward-${action}`,
    subject, expiresIn: '1m', ...options
  });
const idOf = (user: { token: string }) => (jwt.decode(user.token) as jwt.JwtPayload).sub!;
const login = (email: string, password: string) => call('/api/auth/login', { method: 'POST', body: { email, password } });
const withDatabase = async (action: (db: PrismaClient) => Promise<void>) => {
  const db = new PrismaClient({ datasourceUrl: databaseUrl });
  try { await action(db); } finally { await db.$disconnect(); }
};

test('only a signed order from WARD replaces a password, and it ends every session', { skip }, async () => {
  const user = await register();
  const order = (options?: jwt.SignOptions, key?: typeof wardKey.privateKey) => signOrder('password', idOf(user), options, key);
  const set = (token: string, newPassword = 'chosen-in-ward-1') =>
    call('/api/auth/ward-password', { method: 'POST', body: { order: token, newPassword } });

  wardOnline = false;
  assert.equal((await set(order())).status, 503, 'an outage is not a rejection');
  wardOnline = true;
  const refused = {
    'another key': order({}, generateKeyPairSync('rsa', { modulusLength: 2048 }).privateKey),
    'an unknown key': order({ keyid: 'other' }),
    'a sign-in token for an application': order({ audience: 'deploy' }),
    'an order to erase': signOrder('erase', idOf(user)),
    'another issuer': order({ issuer: 'https://evil.example' }),
    'an expired order': order({ expiresIn: -1 }),
    'a website access token': user.token,
    'the public key used as a shared secret': jwt.sign({}, wardKey.publicKey.export({ type: 'spki', format: 'pem' }), {
      algorithm: 'HS256', keyid: 'ward', issuer: wardOrigin, audience: 'https://api.morneven.com/auth/ward-password',
      subject: idOf(user), expiresIn: '1m'
    })
  };
  for (const [name, token] of Object.entries(refused)) assert.equal((await set(token)).status, 401, name);
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 200, 'refused orders change nothing');
  assert.equal((await set(order({ subject: 'nobody' }))).status, 404);
  assert.equal((await set(order(), 'short')).status, 422);

  // An open request would otherwise put its own password into use later.
  const newPassword = 'asked-for-earlier';
  const asked = await call('/api/auth/password-reset/request', { method: 'POST', body: {
    email: user.email, username: user.username, newPassword, confirmPassword: newPassword, identityProof: 'my track and clearance'
  } });
  assert.equal(asked.status, 201);

  assert.equal((await set(order())).status, 200);
  await withDatabase(async (db) => {
    assert.equal((await db.passwordResetRequest.findUniqueOrThrow({ where: { id: asked.data.id } })).status, 'rejected');
  });
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 401);
  assert.equal((await call('/api/auth/refresh', { method: 'POST', body: { refreshToken: user.refreshToken } })).status, 401);
  assert.equal((await login(user.username, user.password)).status, 401);
  assert.equal((await login(user.username, 'chosen-in-ward-1')).status, 200);
});

test('erasing an account removes the person and keeps their content', { skip }, async () => {
  const [user, reader] = [await register(), await register()];
  const id = idOf(user);
  const erase = (token = signOrder('erase', id)) => call('/api/auth/ward-erase', { method: 'POST', body: { order: token } });
  await withDatabase(async (db) => {
    await db.user.updateMany({ where: { role: 'author' }, data: { role: 'personel' } });
    await db.user.update({ where: { id: idOf(reader) }, data: { level: 7, role: 'admin' } });
    await db.user.update({ where: { id }, data: { level: 7, role: 'author', note: 'private note' } });
    const text = 'Kept after the account is gone';
    await db.news.create({ data: { id, text, authorId: id, publishDate: new Date() } });
    await db.galleryItem.create({ data: { id, type: 'image', title: text, caption: 'C', uploadedBy: id } });
    await db.project.create({ data: { id, creatorId: id, title: text, status: 'Planning', shortDesc: 'S', fullDesc: 'F' } });
    await db.comment.create({ data: { entityType: 'gallery', entityId: id, authorId: id, text } });
    await db.chatMessage.create({ data: { conversationId: 'conv-institute', author: user.username, text } });
    const bot = await db.memberBot.create({ data: { ownerId: id, name: 'Helper', active: true } });
    await db.memberBotApiToken.create({ data: { botId: bot.id, name: 'T', digest: id, scope: 'read', expiresAt: new Date(Date.now() + 1e6) } });
    const key = { entityType: 'project', entityId: id } as const;
    const authorship = () => db.$transaction((tx) => getAuthorship(tx, key));
    const { revision } = (await authorship())!;
    await db.contentAuthorship.create({ data: { ...key, reviewRevision: revision, reviewStatus: 'verified' } });

    assert.equal((await erase(signOrder('password', id))).status, 401, 'an order for a password must not erase');
    assert.equal((await erase()).status, 409, 'the last author stays');
    await db.user.update({ where: { id: idOf(reader) }, data: { role: 'author' } });
    assert.equal((await erase()).status, 200);
    assert.equal((await erase()).status, 200, 'asking again is harmless');

    const row = await db.user.findUniqueOrThrow({ where: { id } });
    assert.deepEqual([row.accountStatus, row.email, row.note, row.level], ['deleted', `${id}@deleted.invalid`, null, 0]);
    for (const model of ['news', 'galleryItem', 'project'] as const) assert(await (db[model] as any).findUnique({ where: { id } }), model);
    assert.equal(await db.chatMessage.count({ where: { author: user.username, text } }), 1);
    assert.equal((await authorship())!.status, 'verified', 'the review of their work still stands');
    assert.equal(await db.notification.count({ where: { recipient: user.username } }), 0);
    assert.equal(await db.siteVisitEvent.count({ where: { userId: id } }), 0);
    assert((await db.memberBotApiToken.findUniqueOrThrow({ where: { digest: id } })).revokedAt);

    const read = (path: string) => call(path, { token: reader.token });
    const gallery = await read(`/api/gallery/${id}`);
    assert.equal(gallery.status, 200);
    assert.deepEqual([gallery.data.uploadedBy, gallery.data.comments[0].author, gallery.data.comments[0].text], ['Deleted User', 'Deleted User', text]);
    const listed = (await read('/api/personnel')).data.map((person: { id: string }) => person.id);
    assert(listed.includes(idOf(reader)) && !listed.includes(id));

    // Later tests count the content and the authors.
    for (const model of ['news', 'galleryItem', 'project'] as const) await (db[model] as any).delete({ where: { id } });
    await db.comment.deleteMany({ where: { entityId: id } });
    await db.contentAuthorship.deleteMany({ where: { entityId: id } });
    await db.user.update({ where: { id: idOf(reader) }, data: { level: 1, role: 'personel' } });
  });
  const flood = await Promise.all(Array.from({ length: 70 }, () => erase('not-a-signed-order')));
  assert(flood.some(({ status }) => status === 429), 'refused orders are limited');
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 403);
  assert.equal((await login(user.email, user.password)).status, 401);
  assert.equal((await login(user.username, user.password)).status, 403);
  const again = (body: object) => call('/api/auth/register', { method: 'POST', body: { password: user.password, ...body } });
  assert.equal((await again({ email: 'x' + user.email, username: user.username })).status, 409, 'nobody takes over the name');
  assert.equal((await again({ email: user.email, username: 'x' + user.username })).status, 200, 'the address is free');
});

test('a database outage fails requests without ending the process or signing anyone out', { skip }, async () => {
  const user = await register();
  // Several requests at once, because each one meets the closed connections by itself.
  const me = async () => (await Promise.all(Array.from({ length: 5 }, () => call('/api/auth/me', { token: user.token }))))
    .map(({ status }) => status);
  for (let i = 0; i < 5; i += 1) {
    assert.deepEqual(await me(), Array(5).fill(200));
    await outage(true);
    assert.deepEqual(await me(), Array(5).fill(503), output);
    await outage(false);
  }
  await outage(true);
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 503);
  assert.equal((await call('/api/auth/login', { method: 'POST', body: { email: user.email, password: user.password } })).status, 503);
  assert.equal((await call('/api/auth/refresh', { method: 'POST', body: { refreshToken: user.refreshToken } })).status, 503);
  assert.equal((await call('/health')).status, 200);
  assert.equal(backend.exitCode, null, output);
  await outage(false);
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 200);
  const refreshed = await call('/api/auth/refresh', { method: 'POST', body: { refreshToken: user.refreshToken } });
  assert.equal(refreshed.status, 200, 'the refresh token must survive the failed attempt');
});

test('refresh tokens rotate once and reuse ends every session', { skip }, async () => {
  const user = await register();
  const attempts = await Promise.all(Array.from({ length: 5 }, () =>
    call('/api/auth/refresh', { method: 'POST', body: { refreshToken: user.refreshToken } })));
  assert.equal(attempts.filter((attempt) => attempt.status === 200).length <= 1, true);
  assert.equal((await call('/api/auth/refresh', { method: 'POST', body: { refreshToken: user.refreshToken } })).status, 401);
  assert.equal((await call('/api/auth/me', { token: user.token })).status, 401);
  assert.equal((await call('/api/auth/refresh', { method: 'POST', body: { refreshToken: 'not-a-token-at-all' } })).status, 401);
});

test('a WARD token follows the session and nothing else', { skip }, async () => {
  const user = await register();
  const { status, data } = await call('/api/auth/ward-session', { method: 'POST', token: user.token });
  assert.equal(status, 200);
  const checked = await call('/api/auth/ward-session', { token: data.token });
  assert.equal(checked.status, 200);
  assert.equal(checked.data.username, user.username);
  assert.equal(checked.data.accountStatus, 'active');
  assert.equal(checked.data.sessionId, (jwt.decode(user.token) as jwt.JwtPayload).sid);

  assert.equal((await call('/api/auth/me', { token: data.token })).status, 401, 'must not work as an access token');
  assert.equal((await call('/api/auth/ward-session', { token: user.token })).status, 401, 'access tokens are not accepted');
  assert.equal((await call('/api/auth/ward-session')).status, 401);
  const { token: guest } = (await call('/api/auth/guest', { method: 'POST' })).data;
  assert.equal((await call('/api/auth/ward-session', { method: 'POST', token: guest })).status, 409);

  await outage(true);
  assert.equal((await call('/api/auth/ward-session', { token: data.token })).status, 503);
  await outage(false);
  assert.equal((await call('/api/auth/logout', { method: 'POST', token: user.token })).status, 200);
  assert.equal((await call('/api/auth/ward-session', { token: data.token })).status, 401, 'sign-out must end it');
});

test('WARD shares its session with the website and ends it for both', { skip }, async () => {
  const user = await register();
  const share = () => call('/api/auth/ward-session/website', { method: 'POST', body: { refreshToken: user.refreshToken } });
  const ward = (await call('/api/auth/ward-session', { method: 'POST', token: user.token })).data.token;
  const website = await share();
  assert.equal(website.status, 200);
  assert.equal(website.data.user.username, user.username);
  const sid = (token: string) => (jwt.decode(token) as jwt.JwtPayload).sid;
  assert.equal(sid(website.data.token), sid(user.token));
  const refresh = (refreshToken: string) => call('/api/auth/refresh', { method: 'POST', body: { refreshToken } });
  assert.equal((await refresh(website.data.refreshToken)).status, 200);
  assert.equal((await share()).status, 200, 'the website refreshing its tokens must not affect WARD');

  const other = (await call('/api/auth/login', { method: 'POST', body: { email: user.username, password: user.password } })).data;
  assert.equal((await call('/api/auth/ward-session', { method: 'DELETE', token: user.token })).status, 401, 'access tokens are not accepted');
  assert.equal((await call('/api/auth/ward-session', { method: 'DELETE', token: ward })).status, 200);
  assert.equal((await call('/api/auth/me', { token: website.data.token })).status, 401);
  assert.equal((await share()).status, 401);
  assert.equal((await call('/api/auth/me', { token: other.token })).status, 200, 'other devices stay signed in');
});
