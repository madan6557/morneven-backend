import assert from 'node:assert/strict';
import http from 'node:http';
import test from 'node:test';
import express from 'express';
import jwt from 'jsonwebtoken';

process.env.DATABASE_URL = 'postgresql://test:test@localhost:5432/test';
process.env.JWT_ACCESS_SECRET = 'sim-access-secret-minimum-32-chars-01';
process.env.JWT_REFRESH_SECRET = 'sim-refresh-secret-minimum-32-chars-02';
process.env.S3_ENDPOINT = 'https://s3.example.test';
process.env.NODE_ENV = 'production';
process.env.TRUST_CLOUDFLARE_PROXY = 'true';
process.env.RATE_LIMIT_MAX = '12';
process.env.RATE_LIMIT_WINDOW_MS = '60000';
process.env.SECURITY_LEVEL = '5';
process.env.TURNSTILE_SECRET_KEY = 'sim-turnstile-secret';

test('live Express attack simulation: spoofing, SQLi/CMDi RAM ban, URI cap, Turnstile, and guest upload block', async () => {
  const { applySecurityMiddleware } = await import('../middleware/security.js');
  const { securityGateway } = await import('./gateway.js');
  const { requireTurnstile } = await import('./turnstile.js');
  const { filesRouter } = await import('../modules/files/router.js');

  const app = express();
  app.use(express.json({ limit: '1mb' }));
  applySecurityMiddleware(app);
  app.use(securityGateway);

  app.get('/health', (_req, res) => res.json({ ok: true }));
  app.post('/auth/login', requireTurnstile, (_req, res) => res.json({ ok: true }));
  app.use('/api/files', filesRouter);

  const server = http.createServer(app);
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const addr = server.address() as { port: number };
  const base = `http://127.0.0.1:${addr.port}`;

  try {
    // 1. Command injection probe immediately triggers 403 + in-memory RAM ban for that CF-Connecting-IP
    const cmdiRes = await fetch(`${base}/health?cmd=;cat%20/etc/passwd`, {
      headers: { 'CF-Connecting-IP': '198.51.100.10' }
    });
    assert.equal(cmdiRes.status, 403);

    // Subsequent benign request from same CF-Connecting-IP is blocked instantly in RAM (even with spoofed XFF)
    const bannedFollowup = await fetch(`${base}/health`, {
      headers: {
        'CF-Connecting-IP': '198.51.100.10',
        'X-Forwarded-For': '8.8.8.8'
      }
    });
    assert.equal(bannedFollowup.status, 403);

    // 2. X-Forwarded-For spoofing flood cannot bypass rate limiter when CF-Connecting-IP is fixed
    let saw429 = false;
    for (let i = 0; i < 16; i += 1) {
      const r = await fetch(`${base}/health`, {
        headers: {
          'CF-Connecting-IP': '198.51.100.20',
          'X-Forwarded-For': `203.0.113.${i + 1}`
        }
      });
      if (r.status === 429) {
        saw429 = true;
        break;
      }
    }
    assert.equal(saw429, true, 'Expected rate limiter to reject spoofed X-Forwarded-For burst with 429');

    // 3. Oversized URI (> 4096 chars) rejected with 414 before touching route handlers
    const longPath = `/health?pad=${'a'.repeat(4200)}`;
    const uriRes = await fetch(`${base}${longPath}`, {
      headers: { 'CF-Connecting-IP': '198.51.100.30' }
    });
    assert.equal(uriRes.status, 414);

    // 4. Turnstile enforced when TURNSTILE_SECRET_KEY is configured
    const noTurnstile = await fetch(`${base}/auth/login`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'CF-Connecting-IP': '198.51.100.40'
      },
      body: JSON.stringify({ email: 'a@b.com', password: 'secret' })
    });
    assert.equal(noTurnstile.status, 400);
    const noTurnstileJson = (await noTurnstile.json()) as { errorCode?: string };
    assert.equal(noTurnstileJson.errorCode, 'TURNSTILE_REQUIRED');

    // 5. Guest JWT upload bypass MUST be blocked with 403
    const guestJwt = jwt.sign(
      { sub: 'guest', username: 'guest', role: 'guest', level: 0, track: 'executive' },
      process.env.JWT_ACCESS_SECRET!,
      { expiresIn: '15m' }
    );
    const guestUpload = await fetch(`${base}/api/files/upload?folder=projects`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${guestJwt}`,
        'CF-Connecting-IP': '198.51.100.50'
      }
    });
    assert.equal(guestUpload.status, 403);
  } finally {
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }
});
