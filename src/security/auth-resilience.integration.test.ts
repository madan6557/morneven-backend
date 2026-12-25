import assert from 'node:assert/strict';
import { spawn, type ChildProcess } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { connect, createServer, type Server, type Socket } from 'node:net';
import { after, before, test } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import jwt from 'jsonwebtoken';

// Runs the real server against TEST_DATABASE_URL through a local relay, so a
// database outage can be switched on and off.
const databaseUrl = process.env.TEST_DATABASE_URL;
const skip = databaseUrl ? false : 'TEST_DATABASE_URL is not set';
const accessSecret = 'integration-access-secret-0123456789';

const sockets = new Set<Socket>();
let offline = false;
let relay: Server;
let backend: ChildProcess;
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
  const port = await freePort();
  base = `http://127.0.0.1:${port}`;
  backend = spawn(process.execPath, ['--import', 'tsx', 'src/server.ts'], {
    env: {
      ...process.env, DATABASE_URL: proxied.toString(), JWT_ACCESS_SECRET: accessSecret, JWT_REFRESH_SECRET: `${accessSecret}-refresh`,
      NODE_ENV: 'test', HOST: '127.0.0.1', PORT: String(port), SECURITY_LEVEL: '5', RATE_LIMIT_MAX: '100000', AUTH_RATE_LIMIT_MAX: '1000'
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
