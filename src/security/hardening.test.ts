import assert from 'node:assert/strict';
import test from 'node:test';
import type { Request } from 'express';

process.env.DATABASE_URL ??= 'postgresql://test:test@localhost:5432/test';
process.env.JWT_ACCESS_SECRET ??= 'test-access-secret-minimum-32-chars';
process.env.JWT_REFRESH_SECRET ??= 'test-refresh-secret-minimum-32-chars';
process.env.TRUST_CLOUDFLARE_PROXY = 'true';
process.env.S3_ENDPOINT = 'https://s3.example.test';

test('getRequestIp trusts CF-Connecting-IP over attacker-spoofed X-Forwarded-For', async () => {
  const { getRequestIp } = await import('./context.js');
  const fakeReq = {
    headers: {
      'x-forwarded-for': '8.8.8.8, 1.1.1.1',
      'cf-connecting-ip': '203.0.113.42'
    },
    ip: '172.18.0.5',
    socket: { remoteAddress: '172.18.0.5' }
  } as unknown as Request;

  assert.equal(getRequestIp(fakeReq), '203.0.113.42');
});

test('getRequestIp ignores spoofed X-Forwarded-For when CF-Connecting-IP is missing', async () => {
  const { getRequestIp } = await import('./context.js');
  const fakeReq = {
    headers: {
      'x-forwarded-for': '198.51.100.99'
    },
    ip: '192.0.2.15',
    socket: { remoteAddress: '10.0.0.2' }
  } as unknown as Request;

  assert.equal(getRequestIp(fakeReq), '192.0.2.15');
});

test('in-memory LRU active defense auto-bans after repeated strikes without DB hit', async () => {
  const {
    banSubjectInMemory,
    findActiveBlockInMemory,
    recordInMemoryStrike
  } = await import('./responders/active-defense.js');

  const strikeHash = `strike-test-${Date.now()}`;
  assert.equal(findActiveBlockInMemory('ip', strikeHash), null);

  for (let i = 0; i < 4; i += 1) {
    assert.equal(recordInMemoryStrike(strikeHash, 'probe', 1), false);
  }
  assert.equal(recordInMemoryStrike(strikeHash, 'probe', 1), true);

  const block = findActiveBlockInMemory('ip', strikeHash);
  assert.ok(block);
  assert.match(block.reason, /Auto-ban/);

  const directHash = `direct-ban-${Date.now()}`;
  banSubjectInMemory({ subjectType: 'ip', subjectHash: directHash, reason: 'Manual RAM ban', ttlMs: 60_000 });
  assert.ok(findActiveBlockInMemory('ip', directHash));
});
