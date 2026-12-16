import type { User } from '@prisma/client';
import { Router, type NextFunction, type Request, type Response } from 'express';
import { prisma } from '../../config/prisma.js';
import { setDelegatedContentUser } from '../../middleware/auth.js';
import { fail, ok } from '../../utils/response.js';
import { normalizeUserRole } from '../../utils/serializers.js';
import { writeAudit } from '../../utils/audit.js';
import { galleryRouter } from '../gallery/router.js';
import { loreRouter } from '../lore/router.js';
import { mapRouter } from '../map/router.js';
import { newsRouter } from '../news/router.js';
import { projectsRouter } from '../projects/router.js';
import { workspaceRouter } from '../workspace/router.js';
import { botSecret, runtimeIdentity } from './router.js';
import { contentTokenDigest } from './api-tokens.js';
import { auditRun, botRoute, eligibleRun, isHumanMember, secretDigest } from './service.js';

const resource = '[a-zA-Z0-9_.-]+';
const collection = `(?:projects|news|gallery|lore/${resource})`;
const projectWorkspace = `workspaces/projects/${resource}`;
const layout = `workspaces/layouts/${resource}/${resource}`;
const methods: Record<string, RegExp> = {
  GET: new RegExp(`^/(?:${collection}(?:/${resource})?|map/(?:markers|image)|${projectWorkspace}(?:/(?:published|catalog|history(?:/\\d+)?))?|${layout}(?:/draft)?)$`),
  POST: new RegExp(`^/(?:${collection}|projects/${resource}/archive|${projectWorkspace}(?:/(?:reports|publications))?)$`),
  PUT: new RegExp(`^/(?:${collection}/${resource}|map/(?:markers|image)|${projectWorkspace}|${layout}/draft)$`),
  DELETE: new RegExp(`^/${collection}/${resource}$`)
};

export function isBotContentRoute(method: string, path: string) {
  return !path.split('/').some(part => part === '.' || part === '..') && Boolean(methods[method]?.test(path));
}

export const botContentRouter = Router({ mergeParams: true });
export const botApiContentRouter = Router();

const requestsPublication = (req: Request) =>
  (req.method === 'POST' && req.path.endsWith('/publications') && req.body?.publish === true) ||
  (req.method === 'PUT' && req.path.endsWith('/draft') && req.body?.action === 'publish');

const rejectPublication = (res: Response) =>
  fail(res, 403, 'Agen hanya dapat menyiapkan placeholder. OP meninjau dan menerbitkan karyanya melalui Morneven.', 'AI_PLACEHOLDER_ONLY');

function idempotencyKey(req: Request) {
  const key = req.header('idempotency-key');
  return key && /^[\w-]{8,128}$/.test(key) ? key : undefined;
}

function setContentOwner(req: Request, owner: Pick<User, 'id' | 'username' | 'role' | 'level' | 'accountStatus' | 'track'>) {
  setDelegatedContentUser(req, { id: owner.id, username: owner.username, role: normalizeUserRole(owner.role, owner.level),
    accountStatus: owner.accountStatus, level: owner.level, track: owner.track });
}

function recordContentResponse(res: Response, next: NextFunction, save: (status: number) => Promise<unknown>) {
  const originalJson = res.json.bind(res);
  let recorded = false;
  res.json = (body) => {
    if (recorded) return originalJson(body);
    recorded = true;
    void save(res.statusCode).then(() => originalJson(body), next);
    return res;
  };
}

botContentRouter.use(botRoute(async (req, res, next) => {
  res.setHeader('Cache-Control', 'no-store');
  const identity = await runtimeIdentity(req);
  const lease = botSecret.safeParse(req.header('x-bot-lease'));
  if (!identity || !lease.success) return fail(res, 401, 'Invalid bot credential or lease', 'UNAUTHORIZED');
  if (!isBotContentRoute(req.method, req.path)) return fail(res, 404, 'Content operation not available', 'NOT_FOUND');
  const job = await prisma.memberBotRun.findFirst({ where: { id: req.params.id, botId: identity.botId,
    leaseDigest: secretDigest(lease.data), status: 'running', leaseUntil: { gt: new Date() }, mode: 'content' } });
  const gate = job && await eligibleRun(prisma, job);
  if (!job || !gate || !gate.owner || !gate.isBotDm) return fail(res, 403, 'Content access requires an active owner DM task', 'BOT_CONTENT_FORBIDDEN');
  if (requestsPublication(req)) return rejectPublication(res);

  const key = idempotencyKey(req);
  const mutating = req.method !== 'GET';
  if (mutating && !key) return fail(res, 422, 'A valid Idempotency-Key is required', 'VALIDATION_ERROR');
  const target = req.path;
  const method = req.method;
  const operation = key && mutating ? { runId: job.id, key } : null;
  if (operation) {
    const fingerprint = secretDigest(JSON.stringify([method, req.originalUrl, req.body]));
    const previous = await prisma.$transaction(async tx => {
      await tx.$queryRaw`SELECT id FROM "MemberBotRun" WHERE id = ${job.id} FOR UPDATE`;
      const stillActive = await tx.memberBotRun.count({ where: { id: job.id, status: 'running', leaseDigest: job.leaseDigest,
        leaseUntil: { gt: new Date() }, bot: { connection: { tokenDigest: identity.tokenDigest } } } });
      if (!stillActive) return 'stale';
      const receipt = await tx.memberBotAction.findFirst({ where: { runId: job.id, OR: [{ key }, { fingerprint }] } });
      if (receipt) return receipt;
      await tx.memberBotAction.create({ data: { ...operation, fingerprint } });
      await auditRun(tx, job, gate, 'bot.content.requested', { method, target });
      return null;
    });
    if (previous === 'stale') return fail(res, 409, 'Run is no longer available', 'STALE_BOT_RUN');
    if (previous) {
      if (previous?.fingerprint !== fingerprint) return fail(res, 409, 'Idempotency key already used', 'IDEMPOTENCY_CONFLICT');
      if (previous?.status == null) return fail(res, 409, 'The outcome of this operation is pending', 'OPERATION_PENDING');
      if (previous.status >= 400) return fail(res, previous.status, 'The original operation failed', 'BOT_ACTION_FAILED');
      return ok(res, { alreadyApplied: true });
    }
  } else {
    await auditRun(prisma, job, gate, 'bot.content.requested', { method, target });
  }

  setContentOwner(req, gate.requester);
  // Record the outcome before the runtime can submit its final turn. A lost response
  // leaves the reservation in place and cannot cause the handler to run twice.
  recordContentResponse(res, next, status => prisma.$transaction(async tx => {
    if (operation) await tx.memberBotAction.update({ where: { runId_key: operation }, data: { status } });
    await auditRun(tx, job, gate, 'bot.content.finished', { method, target, status });
  }));
  next();
}));

botApiContentRouter.use(botRoute(async (req, res, next) => {
  res.setHeader('Cache-Control', 'no-store');
  const digest = contentTokenDigest(req.header('authorization'));
  const unauthorized = () => fail(res, 401, 'Invalid, expired or revoked content API token', 'UNAUTHORIZED');
  if (!digest) return unauthorized();
  const token = await prisma.memberBotApiToken.findUnique({
    where: { digest },
    select: {
      id: true, expiresAt: true, revokedAt: true, scope: true,
      bot: { select: {
        id: true, active: true, allowContent: true,
        owner: { select: { id: true, username: true, role: true, level: true, track: true, accountStatus: true, isBot: true } }
      } }
    }
  });
  const now = new Date();
  if (!token || token.revokedAt || token.expiresAt <= now) return unauthorized();
  const { bot } = token;
  const owner = bot.owner;
  if (!bot.active || !bot.allowContent || owner.level < 3 || !isHumanMember(owner)) {
    return fail(res, 403, 'Content access requires an active bot and owner permission', 'BOT_CONTENT_FORBIDDEN');
  }
  const method = req.method;
  const target = req.path;
  if (!isBotContentRoute(method, target)) return fail(res, 404, 'Content operation not available', 'NOT_FOUND');
  if (requestsPublication(req)) return rejectPublication(res);
  const mutating = method !== 'GET';
  if (mutating && token.scope !== 'manage') return fail(res, 403, 'This token is read-only', 'BOT_API_SCOPE_REQUIRED');
  const key = mutating ? idempotencyKey(req) : undefined;
  if (mutating && !key) return fail(res, 422, 'A valid Idempotency-Key is required', 'VALIDATION_ERROR');

  const operation = key ? { tokenId: token.id, key } : null;
  const fingerprint = operation ? secretDigest(JSON.stringify([method, req.originalUrl, req.body])) : null;
  const audit = { actor: owner.username, entity: 'MemberBot', entityId: bot.id };
  const metadata = { tokenId: token.id, method, target };
  const result = await prisma.$transaction(async tx => {
    // Updating this row serializes mutations with token revocation and duplicate requests.
    const used = await tx.memberBotApiToken.updateMany({
      where: {
        id: token.id, revokedAt: null, expiresAt: { gt: new Date() },
        bot: { active: true, allowContent: true, owner: { level: { gte: 3 }, role: { not: 'guest' }, isBot: false, accountStatus: 'active' } }
      },
      data: { lastUsedAt: now }
    });
    if (!used.count) return { status: 'inactive' } as const;
    if (operation && fingerprint) {
      const receipt = await tx.memberBotApiAction.findUnique({ where: { tokenId_key: operation } });
      if (receipt) return { status: 'recorded', receipt } as const;
      await tx.memberBotApiAction.create({ data: { ...operation, fingerprint } });
    }
    await writeAudit(tx, { ...audit, action: 'bot.api.content.requested', metadata });
    return { status: 'authorized' } as const;
  });
  if (result.status === 'inactive') return unauthorized();
  if (result.status === 'recorded') {
    const { receipt } = result;
    if (receipt.fingerprint !== fingerprint) return fail(res, 409, 'Idempotency key already used', 'IDEMPOTENCY_CONFLICT');
    if (receipt.status === null) return fail(res, 409, 'The outcome of this operation is pending', 'OPERATION_PENDING');
    if (receipt.status >= 400) return fail(res, receipt.status, 'The original operation failed', 'BOT_ACTION_FAILED');
    return ok(res, { alreadyApplied: true });
  }

  setContentOwner(req, owner);
  recordContentResponse(res, next, status => prisma.$transaction(async tx => {
    if (operation) await tx.memberBotApiAction.update({ where: { tokenId_key: operation }, data: { status } });
    await writeAudit(tx, { ...audit, action: 'bot.api.content.finished', metadata: { ...metadata, status } });
  }));
  next();
}));

const contentRoutes = Router();
contentRoutes.use('/projects', projectsRouter);
contentRoutes.use('/lore', loreRouter);
contentRoutes.use('/news', newsRouter);
contentRoutes.use('/gallery', galleryRouter);
contentRoutes.use('/map', mapRouter);
contentRoutes.use('/workspaces', workspaceRouter);
contentRoutes.use((_req, res) => fail(res, 404, 'Content operation not available', 'NOT_FOUND'));
botContentRouter.use(contentRoutes);
botApiContentRouter.use(contentRoutes);
