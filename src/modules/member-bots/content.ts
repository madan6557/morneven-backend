import { Router } from 'express';
import { prisma } from '../../config/prisma.js';
import { setDelegatedContentUser } from '../../middleware/auth.js';
import { fail, ok } from '../../utils/response.js';
import { normalizeUserRole } from '../../utils/serializers.js';
import { galleryRouter } from '../gallery/router.js';
import { loreRouter } from '../lore/router.js';
import { mapRouter } from '../map/router.js';
import { newsRouter } from '../news/router.js';
import { projectsRouter } from '../projects/router.js';
import { workspaceRouter } from '../workspace/router.js';
import { botSecret, runtimeIdentity } from './router.js';
import { auditRun, botRoute, eligibleRun, secretDigest } from './service.js';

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
  if ((req.method === 'POST' && req.path.endsWith('/publications') && req.body?.publish === true)
      || (req.method === 'PUT' && req.path.endsWith('/draft') && req.body?.action === 'publish')) {
    return fail(res, 403, 'Agen hanya dapat menyiapkan placeholder. OP meninjau dan menerbitkan karyanya melalui Morneven.', 'AI_PLACEHOLDER_ONLY');
  }

  const key = req.header('idempotency-key');
  const mutating = req.method !== 'GET';
  if (mutating && (!key || !/^[\w-]{8,128}$/.test(key))) return fail(res, 422, 'A valid Idempotency-Key is required', 'VALIDATION_ERROR');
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

  const owner = gate.requester;
  setDelegatedContentUser(req, { id: owner.id, username: owner.username, role: normalizeUserRole(owner.role, owner.level),
    accountStatus: owner.accountStatus, level: owner.level, track: owner.track });
  // Record the outcome before the runtime can submit its final turn. A lost response
  // leaves the reservation in place and cannot cause the handler to run twice.
  const originalJson = res.json.bind(res);
  let recorded = false;
  res.json = (body) => {
    if (recorded) return originalJson(body);
    recorded = true;
    const status = res.statusCode;
    void prisma.$transaction(async tx => {
      if (operation) await tx.memberBotAction.update({ where: { runId_key: operation }, data: { status } });
      await auditRun(tx, job, gate, 'bot.content.finished', { method, target, status });
    }).then(() => originalJson(body), next);
    return res;
  };
  next();
}));

botContentRouter.use('/projects', projectsRouter);
botContentRouter.use('/lore', loreRouter);
botContentRouter.use('/news', newsRouter);
botContentRouter.use('/gallery', galleryRouter);
botContentRouter.use('/map', mapRouter);
botContentRouter.use('/workspaces', workspaceRouter);
botContentRouter.use((_req, res) => fail(res, 404, 'Content operation not available', 'NOT_FOUND'));
