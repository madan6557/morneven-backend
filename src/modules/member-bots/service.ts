import { createHash, randomBytes } from 'node:crypto';
import { AccountStatus, MemberBot, MemberBotRun, Prisma, Role, User } from '@prisma/client';
import { NextFunction, Request, RequestHandler, Response } from 'express';
import { prisma } from '../../config/prisma.js';
import { AuthUser } from '../../types/auth.js';
import { writeAudit } from '../../utils/audit.js';

export const botLeaseMs = 120_000;
export const botOfflineMs = 45_000;
export const botJobLifetimeMs = 600_000;
export const issueSecret = () => randomBytes(32).toString('base64url');
export const secretDigest = (value: string) => createHash('sha256').update(value).digest('hex');
export const isHumanMember = (user: Pick<User, 'role' | 'accountStatus' | 'isBot'>) =>
  !user.isBot && user.role !== Role.guest && user.accountStatus === AccountStatus.active;

export const botRoute = (handler: (req: Request, res: Response, next: NextFunction) => Promise<unknown>): RequestHandler =>
  (req, res, next) => { void handler(req, res, next).catch(next); };

export const connected = (lastSeenAt: Date | null | undefined) =>
  Boolean(lastSeenAt && Date.now() - lastSeenAt.getTime() < botOfflineMs);

const object = (value: Prisma.JsonValue) => value && typeof value === 'object' && !Array.isArray(value) ? value : {};

export const publicBot = (bot: MemberBot & { account: { username: string } | null }) => ({
  id: bot.id,
  name: bot.name,
  description: bot.description,
  username: bot.account?.username ?? null
});

export function redactBotCommand(command: string) {
  return command
    .replace(/\b(?:Bearer\s+|(?:api[_ -]?key|token|password|secret|sandi|kata sandi)\s*[:=]\s*)(?:"[^"\n]*"|'[^'\n]*'|\S+)/gi, '[redacted]')
    .replace(/\b(?:sk-[\w-]{12,}|gh[pousr]_[\w-]{20,}|eyJ[\w-]+\.[\w-]+\.[\w-]+)\b/g, '[redacted]');
}

type Db = typeof prisma | Prisma.TransactionClient;

export async function eligibleRun(db: Db, run: MemberBotRun) {
  const [conversation, message, requester, bot] = await Promise.all([
    db.chatConversation.findUnique({ where: { id: run.conversationId }, include: { members: true } }),
    db.chatMessage.findUnique({ where: { id: run.triggerMessageId } }),
    db.user.findUnique({ where: { id: run.requesterId } }),
    db.memberBot.findUnique({ where: { id: run.botId }, include: { owner: true, account: true } })
  ]);
  if (!conversation || !bot?.active || !bot.account?.isBot || !isHumanMember(bot.owner)
      || bot.account.accountStatus !== AccountStatus.active || !requester || !isHumanMember(requester)
      || !message || message.deletedAt || message.editedAt || message.system || message.senderType !== 'user'
      || message.conversationId !== conversation.id || message.author !== requester.username
      || !conversation.members.some(member => member.username === requester.username && member.status === 'active')) return null;

  const owner = requester.id === bot.ownerId;
  const isBotDm = conversation.kind === 'dm' && conversation.memberBotId === bot.id
    && conversation.members.filter(member => member.status === 'active').length === 2
    && conversation.members.some(member => member.username === bot.account!.username && member.status === 'active');
  if (isBotDm) {
    if (!owner && !bot.allowMemberChat) return null;
    if (run.mode === 'content' && (!owner || !bot.allowContent)) return null;
  } else {
    const policy = object(conversation.botPolicy);
    const mentions = (message.text.match(/(?:^|\s)@[a-z\d._-]+/gi) ?? []).map(item => item.trim().slice(1).toLowerCase());
    if (conversation.kind === 'dm' || !bot.allowMemberChat || run.mode === 'content'
        || !Array.isArray(policy.allowedIdentityIds) || !policy.allowedIdentityIds.includes(bot.id)
        || !['respond', 'mention-only'].includes(String(policy.mode))
        || (policy.mode === 'mention-only' && !mentions.includes(bot.account.username.toLowerCase()))) return null;
  }

  return { conversation, message, requester, bot, owner, isBotDm };
}

export async function enqueueBotRuns(db: Prisma.TransactionClient, conversation: { id: string; memberBotId: string | null; botPolicy: Prisma.JsonValue },
    message: { id: string; text: string }, requester: AuthUser, content: boolean) {
  if (!message.text.trim() || requester.role === Role.guest) return [];
  const policy = object(conversation.botPolicy);
  const ids = conversation.memberBotId ? [conversation.memberBotId]
    : Array.isArray(policy.allowedIdentityIds) && ['respond', 'mention-only'].includes(String(policy.mode))
      ? policy.allowedIdentityIds.filter((id): id is string => typeof id === 'string').slice(0, 100) : [];
  const bots = ids.length ? await db.memberBot.findMany({ where: { id: { in: ids }, active: true }, orderBy: { id: 'asc' } }) : [];
  const runs: MemberBotRun[] = [];
  for (const bot of bots) {
    const run: MemberBotRun = {
      id: '', botId: bot.id, conversationId: conversation.id, triggerMessageId: message.id,
      requesterId: requester.id, mode: content ? 'content' : 'chat', status: 'queued',
      leaseDigest: null, leaseUntil: null, resultMessageId: null, createdAt: new Date(), updatedAt: new Date()
    };
    if (!await eligibleRun(db, run)) continue;
    const { id: _id, createdAt: _created, updatedAt: _updated, ...data } = run;
    runs.push(await db.memberBotRun.upsert({
      where: { botId_triggerMessageId: { botId: bot.id, triggerMessageId: message.id } },
      create: data,
      update: {}
    }));
    if (policy.mode === 'respond') break;
  }
  return runs;
}

export async function auditRun(db: Db, run: MemberBotRun, gate: NonNullable<Awaited<ReturnType<typeof eligibleRun>>>, action: string, metadata: Prisma.InputJsonObject) {
  await writeAudit(db, {
    actor: gate.bot.account!.username,
    action,
    entity: 'MemberBot',
    entityId: run.botId,
    metadata: { ...metadata, ownerId: gate.bot.ownerId, ownerUsername: gate.bot.owner.username,
      requesterId: run.requesterId, requesterUsername: gate.requester.username, runId: run.id,
      triggerMessageId: run.triggerMessageId, command: redactBotCommand(gate.message.text) }
  });
}

export function dmBotPolicy(id: string) {
  return { mode: 'respond', allowedIdentityIds: [id], allowBotToBot: false, maxTurns: 1, maxTokensPerRun: 1200 };
}
