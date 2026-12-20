import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import express, { Request, Response, NextFunction } from 'express';
import { rateLimit } from 'express-rate-limit';
import { env } from './config/env.js';
import { prisma } from './config/prisma.js';
import { fail, ok } from './utils/response.js';
import { applySecurityMiddleware } from './middleware/security.js';
import { requestIdMiddleware } from './middleware/request-id.js';
import { authRouter } from './modules/auth/router.js';
import { projectsRouter } from './modules/projects/router.js';
import { loreRouter } from './modules/lore/router.js';
import { galleryRouter } from './modules/gallery/router.js';
import { mapRouter } from './modules/map/router.js';
import { personnelRouter } from './modules/personnel/router.js';
import { settingsRouter } from './modules/settings/router.js';
import { newsRouter } from './modules/news/router.js';
import { filesRouter } from './modules/files/router.js';
import { managementRouter } from './modules/management/router.js';
import { notificationsRouter } from './modules/notifications/router.js';
import { chatRouter } from './modules/chat/router.js';
import { meRouter } from './modules/me/router.js';
import { contentStatsRouter } from './modules/content-stats/router.js';
import { contentAuthorshipRouter } from './modules/content-authorship/router.js';
import { commandCenterRouter } from './modules/command-center/router.js';
import { securityRouter } from './modules/security/router.js';
import { activityRouter } from './modules/activity/router.js';
import { botManagerRouter } from './modules/bot-manager/router.js';
import { memberBotsRouter, botRuntimeRouter, botSecret } from './modules/member-bots/router.js';
import { botApiContentRouter, botContentRouter } from './modules/member-bots/content.js';
import { secretDigest } from './modules/member-bots/service.js';
import { syncRouter } from './modules/sync/router.js';
import { workspaceRouter } from './modules/workspace/router.js';
import { attachRealtimeWebSocket } from './realtime/websocket.js';
import {
  flushSecurityEvents,
  securityGateway,
  securityLimiters,
  syncActiveBlocksFromDb
} from './security/index.js';
import { servePublicStorageObject } from './modules/files/public-storage.js';
import { startExtractionWorker } from './modules/settings/router.js';
import { startScheduledTaskWorker } from './scheduler/index.js';
import { activitySnapshot, beginActivity, isSleepPrepared, prepareSleep, releaseSleep, serverlessEnabled } from './serverless.js';
import { securityAuditPending } from './security/audit/events.js';
import { securityAlertsPending } from './security/alerts/telegram.js';

const app = express();
let coldSecurityReady = !serverlessEnabled;
async function hydrateColdSecurity() {
  if (await syncActiveBlocksFromDb(true)) coldSecurityReady = true;
  else if (serverlessEnabled) setTimeout(() => { void hydrateColdSecurity(); }, 2_000).unref();
}
const serviceStartedAt = new Date().toISOString();

function readPackageVersion() {
  try {
    const packagePath = resolve(process.cwd(), 'package.json');
    const raw = readFileSync(packagePath, 'utf-8');
    const parsed = JSON.parse(raw) as { version?: string };
    return parsed.version ?? 'unknown';
  } catch {
    return 'unknown';
  }
}

const packageVersion = readPackageVersion();

// Edge cache helper for anonymous read-only catalog responses (0% ProDesk CPU on repeated Cloudflare Edge hits)
const publicEdgeCache = (req: Request, res: Response, next: NextFunction) => {
  if (req.method === 'GET' && !req.headers.authorization && !req.headers.cookie) {
    res.setHeader('Cache-Control', 'public, max-age=30, s-maxage=60, stale-while-revalidate=120');
    res.setHeader('Vary', 'Accept-Encoding, Origin');
  }
  return next();
};

// The agreement endpoints are reachable only from inside this container.
const localController = (req: Request) => serverlessEnabled && ['127.0.0.1', '::1', '::ffff:127.0.0.1'].includes(req.socket.remoteAddress ?? '');
app.post('/internal/serverless/prepare', async (req, res) => {
  if (!localController(req)) return res.sendStatus(404);
  // Rate-limit windows and queued security alerts must expire before a cold stop.
  const minimumIdleMs = Math.max(20 * 60_000, env.authRateLimitWindowMs, env.rateLimitWindowMs, env.migrationRateLimitWindowMs, env.securityAlertCooldownMs, env.securityBlockTtlMs);
  // Worker ticks are tracked for safety, but the gateway supplies the request-idle window.
  if (securityAuditPending() || securityAlertsPending() || !prepareSleep()) return res.sendStatus(409);
  try {
    const [scheduled, extraction] = await Promise.all([
      prisma.scheduledTask.findFirst({ where: { enabled: true, nextRunAt: { not: null } }, orderBy: { nextRunAt: 'asc' }, select: { nextRunAt: true } }),
      prisma.extractionJob.count({ where: { status: { in: ['queued', 'processing'] } } })
    ]);
    const nextWakeAt = scheduled?.nextRunAt?.getTime() ?? null;
    if (extraction || activitySnapshot().activities || securityAuditPending() || securityAlertsPending() || (nextWakeAt !== null && nextWakeAt - Date.now() < 120_000)) {
      releaseSleep(); return res.sendStatus(409);
    }
    return res.json({ ready: true, nextWakeAt, minimumIdleMs });
  } catch {
    releaseSleep(); return res.sendStatus(503);
  }
});
app.post('/internal/serverless/release', (req, res) => {
  if (!localController(req)) return res.sendStatus(404);
  releaseSleep(); return res.sendStatus(204);
});
app.use((req, res, next) => {
  if (req.path.startsWith('/internal/serverless/')) return res.sendStatus(404);
  if (!serverlessEnabled) return next();
  if (!coldSecurityReady) return res.status(503).set('Retry-After', '2').end();
  if (isSleepPrepared()) return res.status(503).set('Retry-After', '1').end();
  const finish = beginActivity();
  res.once('finish', finish); res.once('close', finish);
  next();
});
app.use(requestIdMiddleware);
app.use(express.json({ limit: '1mb' }));
applySecurityMiddleware(app);
app.use(securityGateway);

app.get(`${env.localStorageBasePath.replace(/\/$/, '')}/*`, securityLimiters.publicRead, servePublicStorageObject);

const healthHandler = (_req: Request, res: Response) => ok(res, { status: 'ok', env: env.nodeEnv });

// All three readiness routes share both the result and an in-flight database query.
let readyCache: { ok: boolean; checkedAt: number } = { ok: false, checkedAt: 0 };
let pendingProbe: Promise<boolean> | undefined;
const READY_CACHE_TTL_MS = 5000;
const probeDatabase = async () => {
  try {
    await prisma.$queryRaw`SELECT 1`;
    readyCache = { ok: true, checkedAt: Date.now() };
  } catch {
    readyCache = { ok: false, checkedAt: Date.now() };
  }
  return readyCache.ok;
};
const readyHandler = async (_req: Request, res: Response) => {
  if (Date.now() - readyCache.checkedAt >= READY_CACHE_TTL_MS) {
    pendingProbe ??= probeDatabase().finally(() => { pendingProbe = undefined; });
    await pendingProbe;
  }
  return readyCache.ok
    ? ok(res, { status: 'ready' })
    : fail(res, 503, 'Database not ready', 'SERVICE_UNAVAILABLE');
};

const versionHandler = (_req: Request, res: Response) => {
  if (!env.exposeVersionPublic) {
    return ok(res, { status: 'ok' });
  }
  return ok(res, {
    service: 'morneven-backend',
    version: packageVersion,
    buildVersion: process.env.BUILD_VERSION ?? packageVersion,
    commitSha: process.env.BUILD_COMMIT_SHA ?? process.env.RAILWAY_GIT_COMMIT_SHA ?? null,
    env: env.nodeEnv,
    startedAt: serviceStartedAt
  });
};

app.get('/health', securityLimiters.publicRead, healthHandler);
app.get('/ready', securityLimiters.publicRead, readyHandler);
app.get('/version', securityLimiters.publicRead, versionHandler);
app.get('/api/health', securityLimiters.publicRead, healthHandler);
app.get('/api/ready', securityLimiters.publicRead, readyHandler);
app.get('/api/version', securityLimiters.publicRead, versionHandler);
app.get('/v1/health', securityLimiters.publicRead, healthHandler);
app.get('/v1/ready', securityLimiters.publicRead, readyHandler);
app.get('/v1/version', securityLimiters.publicRead, versionHandler);

const mountApiRoutes = (base: string) => {
  app.use(`${base}/auth`, securityLimiters.auth, authRouter);
  app.use(`${base}/projects`, securityLimiters.api, publicEdgeCache, projectsRouter);
  app.use(`${base}/lore`, securityLimiters.api, publicEdgeCache, loreRouter);
  app.use(`${base}/gallery`, securityLimiters.api, publicEdgeCache, galleryRouter);
  app.use(`${base}/sync`, securityLimiters.api, syncRouter);
  app.use(`${base}/workspaces`, securityLimiters.api, workspaceRouter);
  app.use(`${base}/map`, securityLimiters.publicRead, publicEdgeCache, mapRouter);
  app.use(`${base}/personnel`, securityLimiters.api, personnelRouter);
  app.use(`${base}/settings/migration`, securityLimiters.migration);
  app.use(`${base}/settings`, securityLimiters.admin, settingsRouter);
  app.use(`${base}/news`, securityLimiters.publicRead, publicEdgeCache, newsRouter);
  app.use(`${base}/files`, securityLimiters.files, filesRouter);
  app.use(`${base}/mgmt`, securityLimiters.management, managementRouter);
  app.use(`${base}/management`, securityLimiters.management, managementRouter);
  app.use(`${base}/notifications`, securityLimiters.api, notificationsRouter);
  app.use(`${base}/chat`, securityLimiters.chat, chatRouter);
  app.use(`${base}/me`, securityLimiters.api, meRouter);
  app.use(`${base}/content-stats`, securityLimiters.publicRead, publicEdgeCache, contentStatsRouter);
  app.use(`${base}/content-authorship`, securityLimiters.api, contentAuthorshipRouter);
  app.use(`${base}/activity`, securityLimiters.api, activityRouter);
  app.use(`${base}/command-center`, securityLimiters.admin, commandCenterRouter);
  app.use(`${base}/security`, securityLimiters.security, securityRouter);
  app.use(`${base}/bot-manager/owned`, securityLimiters.api, memberBotsRouter);
  if (env.mornevenLegacyBotRuntimeEnabled) app.use(`${base}/bot-manager`, securityLimiters.api, botManagerRouter);
};

mountApiRoutes('/api');
mountApiRoutes('/v1');
app.use('/v1/bot-runtime/pair', securityLimiters.api);
app.use('/v1/bot-runtime', rateLimit({ windowMs: 60_000, limit: 120, standardHeaders: 'draft-7', legacyHeaders: false,
  keyGenerator: (req) => {
    const token = botSecret.safeParse(req.header('authorization')?.replace(/^Bearer /, ''));
    return token.success ? secretDigest(token.data) : req.securityContext?.ipHash ?? req.ip ?? '127.0.0.1';
  } }));
app.use('/v1/bot-runtime/jobs/:id/content', botContentRouter);
app.use('/v1/bot-runtime', botRuntimeRouter);
app.use('/v1/bot-api/content', securityLimiters.api, botApiContentRouter);

app.use((_req, res) => fail(res, 404, 'Route not found', 'NOT_FOUND'));

app.use((err: unknown, _req: Request, res: Response, _next: NextFunction) => {
  console.error(err);
  return fail(res, 500, 'Server error', 'INTERNAL_SERVER_ERROR');
});

const server = app.listen(env.port, env.host, () => {
  console.log(`Morneven backend listening on ${env.host}:${env.port}`);
  void hydrateColdSecurity();
});

// Strict anti-Slowloris HTTP timeouts (large authenticated uploads extend per-request timeout inside filesRouter)
server.headersTimeout = 10_000;
server.keepAliveTimeout = 15_000;
server.requestTimeout = 20_000;
server.maxHeadersCount = 64;

const closeRealtime = attachRealtimeWebSocket(server);
const stopExtractionWorker = startExtractionWorker();
const stopScheduledTaskWorker = startScheduledTaskWorker();

let shuttingDown = false;
const shutdown = async (signal: string) => {
  if (shuttingDown) return;
  shuttingDown = true;
  console.log(`${signal} received, shutting down gracefully...`);
  const drained = new Promise<void>((resolve) => server.close(() => resolve()));
  closeRealtime();
  stopExtractionWorker();
  stopScheduledTaskWorker();
  setTimeout(() => {
    console.error('Graceful shutdown timed out');
    process.exit(1);
  }, 9000).unref();
  try {
    await drained;
    await flushSecurityEvents();
    await prisma.$disconnect();
    process.exit(0);
  } catch (error) {
    console.error('Shutdown failed', error);
    process.exit(1);
  }
};

process.on('SIGTERM', () => {
  void shutdown('SIGTERM');
});
process.on('SIGINT', () => {
  void shutdown('SIGINT');
});
