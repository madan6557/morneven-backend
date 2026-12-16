import { randomUUID } from 'node:crypto';
import { MemberBotRuntimeKind, Prisma, Role, type User } from '@prisma/client';
import { Request, Response, Router } from 'express';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { auth, hasPl7MaintenanceAccess } from '../../middleware/auth.js';
import { emitToUsers } from '../../realtime/events.js';
import { fail, ok } from '../../utils/response.js';
import { mornevenRuntimePolicy } from './policy.js';
import { botApiTokensRouter } from './api-tokens.js';
import { auditRun, botJobLifetimeMs, botLeaseMs, botRoute, connected, eligibleRun, isHumanMember, issueSecret, publicBot, secretDigest } from './service.js';

export const memberBotsRouter = Router();
export const botRuntimeRouter = Router();
export const botSecret = z.string().regex(/^[\w-]{43}$/);
const pairingLifetimeMs = 600_000;
const runtimeName: Record<MemberBotRuntimeKind, string> = { openclaw: 'OpenClaw', zeroclaw: 'ZeroClaw', nanobot: 'Nanobot' };
const accountSelect = { select: { username: true } } as const;
const filePath = z.string().max(160).regex(/^(?:[\w.-]+\/)*[\w.-]+$/)
  .refine(path => !path.split('/').some(part => part === '.' || part === '..'));
const botConfig = z.object({
  files: z.array(z.object({ path: filePath, text: z.string().max(16_000) })).max(16).default([]),
  schedules: z.array(z.object({ name: z.string().min(1).max(80), schedule: z.string().min(1).max(100), prompt: z.string().min(1).max(8000) })).max(20).default([])
}).strict();
const botInput = z.object({
  name: z.string().trim().min(2).max(80), description: z.string().trim().max(1200).default(''),
  loreCharacterId: z.string().trim().min(1).max(160).nullable().default(null),
  allowMemberChat: z.boolean().default(false), allowContent: z.boolean().default(false),
  telegramOwnerUserId: z.string().regex(/^[1-9]\d{0,15}$/).nullable().default(null),
  config: botConfig.default({})
}).strict();
const ownerDetails = { account: accountSelect, connection: { select: { lastSeenAt: true, tokenDigest: true } } } as const;
type BotDetails = Prisma.MemberBotGetPayload<{ include: typeof ownerDetails }>;

function ownedBotLimit(level: number): number | null {
  if (level >= 7) return null;
  if (level === 6) return 3;
  if (level >= 4) return 2;
  return level === 3 ? 1 : 0;
}

const ownerView = (bot: BotDetails) => ({
  ...publicBot(bot), runtime: bot.runtime, loreCharacterId: bot.loreCharacterId, active: bot.active, allowMemberChat: bot.allowMemberChat,
  allowContent: bot.allowContent, telegramOwnerUserId: bot.telegramOwnerUserId, config: bot.config,
  paired: Boolean(bot.connection?.tokenDigest), online: connected(bot.connection?.lastSeenAt), lastSeenAt: bot.connection?.lastSeenAt ?? null
});

memberBotsRouter.use(auth, (req, res, next) => {
  if (req.user!.role === Role.guest) return fail(res, 403, 'A Morneven member account is required', 'FORBIDDEN');
  res.setHeader('Cache-Control', 'no-store');
  next();
});

memberBotsRouter.get('/directory', async (req, res) => {
  const bots = await prisma.memberBot.findMany({
    where: { active: true, account: { isBot: true, accountStatus: 'active' }, owner: { isBot: false, accountStatus: 'active' },
      OR: [{ ownerId: req.user!.id }, { allowMemberChat: true }] },
    include: { account: accountSelect }, orderBy: { name: 'asc' }, take: 200
  });
  return ok(res, bots.map(publicBot));
});

memberBotsRouter.use((req, res, next) => {
  if (ownedBotLimit(req.user!.level) === 0) return fail(res, 403, 'Bot Manager requires PL3 or higher', 'FORBIDDEN');
  next();
});

const listOwnedBots = (ownerId: string) => prisma.memberBot.findMany({
  where: { ownerId }, include: ownerDetails, orderBy: { createdAt: 'asc' }
}).then(bots => bots.map(ownerView));

memberBotsRouter.get('/', botRoute(async (req, res) => ok(res, await listOwnedBots(req.user!.id))));

memberBotsRouter.get('/overview', botRoute(async (req, res) => ok(res, {
  bots: await listOwnedBots(req.user!.id), limit: ownedBotLimit(req.user!.level)
})));
memberBotsRouter.use('/:id/api-tokens', botApiTokensRouter);

memberBotsRouter.get('/lore-characters', async (req, res) => ok(res, await prisma.loreItem.findMany({
  where: { category: 'character', creatorId: req.user!.id }, select: { id: true, name: true }, orderBy: { name: 'asc' }
})));

const findOwned = (req: Request) => prisma.memberBot.findFirst({ where: { id: req.params.id, ownerId: req.user!.id }, include: ownerDetails });
const loreIsOwned = (id: string | null | undefined, ownerId: string) => !id || prisma.loreItem.count({ where: { id, category: 'character', creatorId: ownerId } }).then(Boolean);

async function lockOwnerCapacity(tx: Prisma.TransactionClient, ownerId: string) {
  // Hold the owner lock across quota enforcement and registration, including concurrent code use.
  const [owner] = await tx.$queryRaw<Pick<User, 'level' | 'role' | 'accountStatus' | 'isBot'>[]>`
    SELECT "level", "role", "accountStatus", "isBot" FROM "User" WHERE "id" = ${ownerId} FOR UPDATE
  `;
  if (!owner || !isHumanMember(owner)) return { status: 'forbidden' } as const;
  const limit = ownedBotLimit(owner.level);
  if (limit === 0) return { status: 'forbidden' } as const;
  if (limit !== null && await tx.memberBot.count({ where: { ownerId } }) >= limit) {
    return { status: 'quota', limit } as const;
  }
  return { status: 'available' } as const;
}

const quotaReached = (res: Response, limit: number) =>
  fail(res, 409, `Kuota ${limit} bot sudah penuh.`, 'BOT_QUOTA_REACHED', { limit });

memberBotsRouter.post('/runtime-pairing', botRoute(async (req, res) => {
  const parsed = z.object({ runtime: z.nativeEnum(MemberBotRuntimeKind) }).strict().safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Choose a runtime', 'VALIDATION_ERROR');
  const ownerId = req.user!.id;
  const code = issueSecret();
  const expiresAt = new Date(Date.now() + pairingLifetimeMs);
  const result = await prisma.$transaction(async tx => {
    const access = await lockOwnerCapacity(tx, ownerId);
    if (access.status !== 'available') return access;
    const challenge = { runtime: parsed.data.runtime, digest: secretDigest(code), expiresAt };
    await tx.memberBotRuntimePairing.upsert({ where: { ownerId }, create: { ownerId, ...challenge }, update: challenge });
    return access;
  });
  if (result.status === 'forbidden') return fail(res, 403, 'Bot Manager requires PL3 or higher', 'FORBIDDEN');
  if (result.status === 'quota') return quotaReached(res, result.limit);
  return ok(res, { code, expiresAt });
}));

memberBotsRouter.post('/', botRoute(async (req, res) => {
  const parsed = botInput.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Invalid bot settings', 'VALIDATION_ERROR', parsed.error.flatten());
  const ownerId = req.user!.id;
  if (!await loreIsOwned(parsed.data.loreCharacterId, ownerId)) return fail(res, 404, 'Owned character not found', 'NOT_FOUND');
  const created = await prisma.$transaction(async tx => {
    const access = await lockOwnerCapacity(tx, ownerId);
    if (access.status !== 'available') return access;
    const bot = await tx.memberBot.create({ data: { ...parsed.data, ownerId }, include: ownerDetails });
    return { status: 'created', bot } as const;
  }, { isolationLevel: Prisma.TransactionIsolationLevel.ReadCommitted });
  if (created.status === 'forbidden') return fail(res, 403, 'Bot Manager requires PL3 or higher', 'FORBIDDEN');
  if (created.status === 'quota') return quotaReached(res, created.limit);
  return res.status(201).json({ success: true, data: ownerView(created.bot) });
}));

memberBotsRouter.patch('/:id', async (req, res) => {
  const bot = await findOwned(req);
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  const parsed = botInput.partial().safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Invalid bot settings', 'VALIDATION_ERROR', parsed.error.flatten());
  if (!await loreIsOwned(parsed.data.loreCharacterId, bot.ownerId)) return fail(res, 404, 'Owned character not found', 'NOT_FOUND');
  return ok(res, ownerView(await prisma.memberBot.update({ where: { id: bot.id, ownerId: bot.ownerId }, data: parsed.data, include: ownerDetails })));
});

memberBotsRouter.get('/:id/backup', async (req, res) => {
  const bot = await findOwned(req);
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  const { name, description, config, loreCharacterId, telegramOwnerUserId } = bot;
  return ok(res, { version: 1, name, description, config, loreCharacterId, telegramOwnerUserId });
});

memberBotsRouter.get('/:id/activity', async (req, res) => {
  if (!await findOwned(req) && !hasPl7MaintenanceAccess(req.user!)) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  return ok(res, await prisma.auditLog.findMany({ where: { entity: 'MemberBot', entityId: req.params.id }, orderBy: { createdAt: 'desc' }, take: 100 }));
});

memberBotsRouter.put('/:id/active', async (req, res) => {
  const bot = await findOwned(req);
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  const parsed = z.object({ active: z.boolean() }).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Choose an activation state', 'VALIDATION_ERROR');
  const { active } = parsed.data;
  if (active && !await loreIsOwned(bot.loreCharacterId, bot.ownerId)) return fail(res, 409, 'Verify the character creator before activating', 'CHARACTER_UNVERIFIED');
  const updated = await prisma.$transaction(async tx => {
    await tx.$queryRaw`SELECT id FROM "MemberBot" WHERE id = ${bot.id} FOR UPDATE`;
    const current = await tx.memberBot.findUniqueOrThrow({ where: { id: bot.id } });
    const accountId = current.accountId ?? (active ? (await tx.user.create({ data: {
      username: `bot-${randomUUID().replace(/-/g, '')}`, email: `${current.id}@bots.morneven.invalid`,
      passwordHash: 'bot-account', isBot: true, role: 'personel', note: bot.name
    } })).id : null);
    return tx.memberBot.update({ where: { id: bot.id }, data: { active, accountId }, include: ownerDetails });
  });
  return ok(res, ownerView(updated));
});

memberBotsRouter.post('/:id/pairing', async (req, res) => {
  const bot = await findOwned(req);
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  const code = issueSecret();
  const expiresAt = new Date(Date.now() + pairingLifetimeMs);
  const data = { pairingDigest: secretDigest(code), pairingExpires: expiresAt };
  await prisma.memberBotConnection.upsert({ where: { botId: bot.id }, create: { ...data, botId: bot.id }, update: data });
  return ok(res, { code, expiresAt });
});

memberBotsRouter.delete('/:id/connection', async (req, res) => {
  const bot = await findOwned(req);
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  await prisma.memberBotConnection.deleteMany({ where: { botId: bot.id } });
  return ok(res, { revoked: true });
});

botRuntimeRouter.use((_req, res, next) => {
  res.setHeader('Cache-Control', 'no-store');
  next();
});

botRuntimeRouter.post('/pair', botRoute(async (req, res) => {
  const parsed = z.object({ code: botSecret }).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Invalid pairing code', 'VALIDATION_ERROR');
  const digest = secretDigest(parsed.data.code);
  const pending = await prisma.memberBotRuntimePairing.findUnique({ where: { digest } });
  if (pending) {
    const token = issueSecret();
    const result = await prisma.$transaction(async tx => {
      const access = await lockOwnerCapacity(tx, pending.ownerId);
      const now = new Date();
      const claimed = await tx.memberBotRuntimePairing.deleteMany({
        where: { ownerId: pending.ownerId, digest, expiresAt: { gt: now } }
      });
      if (!claimed.count) return { status: 'invalid' } as const;
      if (access.status !== 'available') return access;
      const bot = await tx.memberBot.create({
        data: {
          ownerId: pending.ownerId, runtime: pending.runtime, name: runtimeName[pending.runtime],
          config: { files: [], schedules: [] },
          connection: { create: { tokenDigest: secretDigest(token), lastSeenAt: now } }
        },
        select: { id: true }
      });
      return { status: 'paired', botId: bot.id } as const;
    });
    if (result.status === 'quota') return quotaReached(res, result.limit);
    if (result.status !== 'paired') return fail(res, 401, 'Pairing code invalid or expired', 'INVALID_PAIRING');
    return ok(res, { botId: result.botId, token });
  }
  const connection = await prisma.memberBotConnection.findUnique({ where: { pairingDigest: digest }, include: { bot: { include: { owner: true } } } });
  if (!connection || !isHumanMember(connection.bot.owner)) return fail(res, 401, 'Pairing code invalid or expired', 'INVALID_PAIRING');
  const token = issueSecret();
  const paired = await prisma.memberBotConnection.updateMany({
    where: { botId: connection.botId, pairingDigest: digest, pairingExpires: { gt: new Date() } },
    data: { tokenDigest: secretDigest(token), pairingDigest: null, pairingExpires: null, lastSeenAt: new Date() }
  });
  if (!paired.count) return fail(res, 401, 'Pairing code invalid or expired', 'INVALID_PAIRING');
  return ok(res, { botId: connection.botId, token });
}));

export async function runtimeIdentity(req: Request) {
  const parsed = botSecret.safeParse(req.header('authorization')?.replace(/^Bearer /, ''));
  if (!parsed.success) return null;
  const tokenDigest = secretDigest(parsed.data);
  const connection = await prisma.memberBotConnection.findUnique({ where: { tokenDigest }, include: { bot: { include: { owner: true, account: accountSelect } } } });
  return connection && isHumanMember(connection.bot.owner) ? connection : null;
}

const rejectRuntime = (res: Response) => fail(res, 401, 'Invalid or revoked runtime credential', 'UNAUTHORIZED');

botRuntimeRouter.post('/heartbeat', botRoute(async (req, res) => {
  const connection = await runtimeIdentity(req);
  if (!connection) return rejectRuntime(res);
  const updated = await prisma.memberBotConnection.updateMany({ where: { botId: connection.botId, tokenDigest: connection.tokenDigest },
    data: { lastSeenAt: new Date() } });
  return updated.count ? ok(res, { active: connection.bot.active }) : rejectRuntime(res);
}));

botRuntimeRouter.get('/config', botRoute(async (req, res) => {
  const connection = await runtimeIdentity(req);
  if (!connection) return rejectRuntime(res);
  const { bot } = connection;
  const loreCharacter = bot.loreCharacterId ? await prisma.loreItem.findFirst({
    where: { id: bot.loreCharacterId, creatorId: bot.ownerId, category: 'character' }, select: { id: true, name: true, shortDesc: true }
  }) : null;
  return ok(res, { ...publicBot(bot), runtime: bot.runtime, active: bot.active, allowMemberChat: bot.allowMemberChat,
    ownerTelegramUserId: bot.telegramOwnerUserId, loreCharacter, policy: mornevenRuntimePolicy, config: bot.config });
}));

botRuntimeRouter.post('/jobs/claim', botRoute(async (req, res) => {
  const connection = await runtimeIdentity(req);
  if (!connection) return rejectRuntime(res);
  const now = new Date();
  const updated = await prisma.memberBotConnection.updateMany({ where: { botId: connection.botId, tokenDigest: connection.tokenDigest }, data: { lastSeenAt: now } });
  if (!updated.count) return rejectRuntime(res);
  if (!connection.bot.active) return ok(res, null);
  const cutoff = new Date(now.getTime() - botJobLifetimeMs);
  await prisma.memberBotRun.updateMany({ where: { botId: connection.botId, status: { in: ['queued', 'running'] }, createdAt: { lt: cutoff } }, data: { status: 'failed' } });
  const jobs = await prisma.memberBotRun.findMany({ where: { botId: connection.botId, OR: [
    { status: 'queued' }, { status: 'running', leaseUntil: { lte: now }, actions: { none: {} } }
  ] }, orderBy: { createdAt: 'asc' }, take: 10 });
  for (const job of jobs) {
    const gate = await eligibleRun(prisma, job);
    if (!gate) {
      await prisma.memberBotRun.updateMany({ where: { id: job.id, status: job.status, leaseDigest: job.leaseDigest }, data: { status: 'failed' } });
      continue;
    }
    const lease = issueSecret();
    const claimed = await prisma.memberBotRun.updateMany({ where: { id: job.id, status: job.status, leaseDigest: job.leaseDigest,
      actions: { none: {} }, bot: { active: true, connection: { tokenDigest: connection.tokenDigest } } }, data: {
      status: 'running', leaseDigest: secretDigest(lease), leaseUntil: new Date(now.getTime() + botLeaseMs)
    } });
    if (!claimed.count) continue;
    const history = gate.isBotDm ? await prisma.chatMessage.findMany({
      where: { conversationId: job.conversationId, deletedAt: null, serverSequence: { lt: gate.message.serverSequence },
        createdAt: { gte: new Date(gate.message.createdAt.getTime() - 30 * 60_000) },
        OR: [{ senderType: 'user', author: gate.requester.username }, { senderType: 'bot', botIdentityId: job.botId }] },
      orderBy: { serverSequence: 'desc' }, take: 16, select: { text: true, senderType: true }
    }) : [];
    return ok(res, { id: job.id, lease, mode: job.mode, audience: gate.owner && gate.isBotDm ? 'owner' : 'member',
      conversationId: job.conversationId, triggerMessageId: job.triggerMessageId,
      text: gate.message.text, history: history.reverse() });
  }
  return ok(res, null);
}));

botRuntimeRouter.post('/jobs/:id/result', botRoute(async (req, res) => {
  const connection = await runtimeIdentity(req);
  if (!connection) return rejectRuntime(res);
  const parsed = z.discriminatedUnion('status', [
    z.object({ status: z.literal('completed'), lease: botSecret, text: z.string().trim().min(1).max(20_000) }),
    z.object({ status: z.literal('failed'), lease: botSecret })
  ]).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Invalid bot result', 'VALIDATION_ERROR');
  const result = parsed.data;
  const leaseDigest = secretDigest(result.lease);
  const completion = await prisma.$transaction(async tx => {
    await tx.$queryRaw`SELECT id FROM "MemberBotRun" WHERE id = ${req.params.id} AND "botId" = ${connection.botId} FOR UPDATE`;
    const job = await tx.memberBotRun.findFirst({ where: { id: req.params.id, botId: connection.botId, leaseDigest,
      bot: { connection: { tokenDigest: connection.tokenDigest } } } });
    if (!job) return null;
    if (job.status === 'completed' || job.status === 'failed') return { messageId: job.resultMessageId };
    if (job.status !== 'running' || !job.leaseUntil || job.leaseUntil.getTime() < Date.now()) return null;
    const gate = await eligibleRun(tx, job);
    if (!gate) {
      await tx.memberBotRun.update({ where: { id: job.id }, data: { status: 'failed' } });
      return null;
    }
    let message;
    if (result.status === 'completed') {
      const { lastServerSequence } = await tx.chatConversation.update({ where: { id: job.conversationId }, data: { lastServerSequence: { increment: 1 } } });
      message = await tx.chatMessage.create({ data: { conversationId: job.conversationId, clientId: `bot-run:${job.id}`,
        author: gate.bot.account!.username, senderType: 'bot', botIdentityId: job.botId, text: result.text,
        serverSequence: lastServerSequence, replyTo: { messageId: gate.message.id, author: gate.message.author,
          text: gate.message.text.slice(0, 180), hasAttachments: false }, metadata: { botName: gate.bot.name } } });
    }
    await tx.memberBotRun.update({ where: { id: job.id }, data: { status: result.status, resultMessageId: message?.id } });
    await auditRun(tx, job, gate, `bot.run.${result.status}`, { conversationId: job.conversationId });
    return { messageId: message?.id ?? null, message,
      recipients: gate.conversation.members.filter(member => member.status === 'active').map(member => member.username) };
  });
  if (!completion) return fail(res, 409, 'Run is no longer available', 'STALE_BOT_RUN');
  if (completion.message && completion.recipients) emitToUsers(completion.recipients, 'chat.message.created', completion.message);
  return ok(res, { messageId: completion.messageId });
}));
