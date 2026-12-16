import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import type { Prisma } from '@prisma/client';
import type { Request } from 'express';
import type { OpsIncidentPayload } from '../alerts/telegram.js';

process.env.DATABASE_URL = 'postgresql://test:test@localhost:5432/test';
process.env.JWT_ACCESS_SECRET = 'test-access-secret-minimum-32-chars';
process.env.JWT_REFRESH_SECRET = 'test-refresh-secret-minimum-32-chars';
process.env.SECURITY_LEVEL = '5';
process.env.S3_ENDPOINT = 'https://s3.example.test';
process.env.MORNEVEN_OPS_INGEST_URL = 'https://ops.example.test/api/v1/security/ingest';
process.env.MORNEVEN_OPS_INGEST_SECRET = 'test-ingest-secret';
process.env.SECURITY_ALERT_TELEGRAM_BOT_TOKEN = '';
process.env.SECURITY_ALERT_TELEGRAM_CHAT_ID = '';

test('audit keeps valid access, policy blocks, and confirmed breaches distinct', async (t) => {
  const { prisma } = await import('../../config/prisma.js');
  const { attachSecurityResponseAudit, flushSecurityEvents, recordSecurityEvent } = await import('./events.js');
  const audit: Prisma.SecurityEventCreateManyInput[] = [];
  const alerts: OpsIncidentPayload[] = [];
  const events = prisma.securityEvent;
  const originalCreateMany = events.createMany;
  Reflect.set(events, 'createMany', async ({ data }: Prisma.SecurityEventCreateManyArgs) => {
    const batch = Array.isArray(data) ? data : [data];
    audit.push(...batch);
    return { count: batch.length };
  });
  t.after(() => { events.createMany = originalCreateMany; });
  t.mock.method(globalThis, 'fetch', async (_url: unknown, options: RequestInit) => {
    const payload = JSON.parse(String(options.body)) as { incidents: OpsIncidentPayload[] };
    alerts.push(...payload.incidents);
    return new Response(null, { status: 204 });
  });

  const request = (path: string, statusCode: number, role?: string, riskScore = 0, method = 'GET') => {
    const res = Object.assign(new EventEmitter(), { statusCode });
    return {
      headers: {},
      res,
      user: role ? { role } : undefined,
      securityContext: { path, method, routeGroup: path.includes('/auth/') ? 'auth' : 'admin', riskScore, signals: [] }
    } as unknown as Request;
  };
  const finish = (req: Request) => {
    attachSecurityResponseAudit(req);
    req.res!.emit('finish');
  };

  const login = request('/api/auth/login', 200, undefined, 45, 'POST');
  await recordSecurityEvent(login, { action: 'request.risk.detected', severity: 'medium', decision: 'audit' });
  await recordSecurityEvent(login, { action: 'auth.login.success', severity: 'low', decision: 'allow' });
  finish(login);
  finish(request('/api/command-center', 200, 'author'));
  finish(request('/api/command-center', 304, 'guest'));
  finish(request('/api/settings/extractions', 200, 'author'));
  finish(request('/api/settings/storage-cleanup', 200, 'security'));
  finish(request('/api/settings/command-center', 302));
  finish(request('/api/settings/extractions', 403, 'guest'));

  const blocked = request('/api/settings/extractions', 403, undefined, 85);
  await recordSecurityEvent(blocked, { action: 'request.risk.detected', severity: 'high', decision: 'audit' });
  await recordSecurityEvent(blocked, { action: 'request.risk.blocked', severity: 'high', decision: 'deny' });
  finish(blocked);
  await flushSecurityEvents();

  assert.deepEqual(audit.map(({ action, decision }) => [action, decision]), [
    ['request.risk.detected', 'audit'],
    ['auth.login.success', 'allow'],
    ['request.forbidden', 'deny'],
    ['request.risk.detected', 'audit'],
    ['request.risk.blocked', 'deny'],
    ['request.forbidden', 'deny']
  ]);
  assert.equal(alerts.length, 0);

  // A verified incident reported explicitly still reaches Ops immediately.
  await recordSecurityEvent(undefined, { action: 'security.breached.confirmed', severity: 'critical', decision: 'breached' });
  assert.deepEqual(alerts.map(({ category, action, severity }) => [category, action, severity]), [
    ['high_risk', 'BLOCKED', 'high'],
    ['breached', 'BREACHED', 'critical']
  ]);
  await flushSecurityEvents();
});
