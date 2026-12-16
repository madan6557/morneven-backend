import test from 'node:test';
import assert from 'node:assert/strict';
import { assertSafeOutboundUrl, isPrivateOrReservedIp } from './guard.js';

test('isPrivateOrReservedIp flags loopback, RFC1918, link-local, CGNAT, and IPv6 private ranges', () => {
  const blocked = [
    '127.0.0.1',
    '127.0.1.1',
    '10.0.0.1',
    '172.16.0.1',
    '172.17.0.1',
    '172.31.255.254',
    '192.168.1.50',
    '169.254.169.254',
    '100.64.0.1',
    '100.127.255.254',
    '0.0.0.0',
    '::1',
    'fc00::1',
    'fd12:3456::1',
    'fe80::1',
    '::ffff:127.0.0.1',
    '::ffff:7f00:0001'
  ];
  for (const ip of blocked) {
    assert.equal(isPrivateOrReservedIp(ip), true, `Expected ${ip} to be blocked`);
  }

  const allowed = ['1.1.1.1', '8.8.8.8', '93.184.216.34', '2606:4700:4700::1111'];
  for (const ip of allowed) {
    assert.equal(isPrivateOrReservedIp(ip), false, `Expected ${ip} to be allowed`);
  }
});

test('assertSafeOutboundUrl blocks internal Docker hosts, loopback, non-HTTPS, and embedded credentials', async () => {
  const forbiddenUrls = [
    'http://127.0.0.1:3000',
    'https://127.0.0.1:8090/api/v1/health',
    'https://localhost:3000',
    'https://dokploy:3000/api/deploy',
    'https://traefik:8080/api/rawdata',
    'https://postgres:5432',
    'https://morneven-opsd:8090',
    'https://172.17.0.1:8085',
    'https://169.254.169.254/latest/meta-data/',
    'https://[::ffff:127.0.0.1]:3000',
    'https://mybox.ts.net:3000',
    'http://1.1.1.1/',
    'https://user:pass@1.1.1.1/'
  ];

  for (const target of forbiddenUrls) {
    await assert.rejects(() => assertSafeOutboundUrl(target), /Blocked outbound request/, `Expected rejection for ${target}`);
  }
});

test('assertSafeOutboundUrl allows public HTTPS IP literal', async () => {
  const parsed = await assertSafeOutboundUrl('https://1.1.1.1/cdn-cgi/trace');
  assert.equal(parsed.hostname, '1.1.1.1');
});
