import { MemberBotApiScope, Prisma } from '@prisma/client';
import { Router } from 'express';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { writeAudit } from '../../utils/audit.js';
import { fail, ok } from '../../utils/response.js';
import { botRoute, issueSecret, secretDigest } from './service.js';

export const botApiTokensRouter = Router({ mergeParams: true });
const prefix = 'mnbt_';
const tokenInput = z.object({
  name: z.string().trim().min(1).max(80),
  scope: z.nativeEnum(MemberBotApiScope),
  expiresInDays: z.number().int().min(1).max(90).default(30)
}).strict();

const tokenMetadataSelect = {
  id: true, name: true, scope: true, createdAt: true, expiresAt: true, lastUsedAt: true
} satisfies Prisma.MemberBotApiTokenSelect;

export const contentTokenDigest = (header: string | undefined) => {
  const token = header?.match(/^Bearer (mnbt_[A-Za-z0-9_-]{43})$/)?.[1];
  return token && secretDigest(token);
};

botApiTokensRouter.get('/', botRoute(async (req, res) => {
  const bot = await prisma.memberBot.findFirst({ where: { id: req.params.id, ownerId: req.user!.id }, select: { id: true } });
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  return ok(res, await prisma.memberBotApiToken.findMany({
    where: { botId: bot.id, revokedAt: null }, select: tokenMetadataSelect, orderBy: { createdAt: 'desc' }
  }));
}));

botApiTokensRouter.post('/', botRoute(async (req, res) => {
  const parsed = tokenInput.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Invalid API token settings', 'VALIDATION_ERROR');
  const owner = req.user!;
  const bot = await prisma.memberBot.findFirst({
    where: { id: req.params.id, ownerId: owner.id }, select: { id: true, allowContent: true }
  });
  if (!bot) return fail(res, 404, 'Bot not found', 'NOT_FOUND');
  if (!bot.allowContent) return fail(res, 403, 'Enable content access for this bot first', 'BOT_CONTENT_FORBIDDEN');
  const token = prefix + issueSecret();
  const { name, scope, expiresInDays } = parsed.data;
  const expiresAt = new Date(Date.now() + expiresInDays * 86400_000);
  const metadata = await prisma.$transaction(async tx => {
    const created = await tx.memberBotApiToken.create({
      data: { botId: bot.id, name, scope, digest: secretDigest(token), expiresAt },
      select: tokenMetadataSelect
    });
    await writeAudit(tx, {
      actor: owner.username, action: 'bot.api.token.created', entity: 'MemberBot', entityId: bot.id,
      metadata: { tokenId: created.id, scope, expiresAt: expiresAt.toISOString() }
    });
    return created;
  });
  return res.status(201).json({ success: true, data: { ...metadata, token } });
}));

botApiTokensRouter.delete('/:tokenId', botRoute(async (req, res) => {
  const owner = req.user!;
  const revoked = await prisma.$transaction(async tx => {
    const result = await tx.memberBotApiToken.updateMany({
      where: { id: req.params.tokenId, botId: req.params.id, bot: { ownerId: owner.id }, revokedAt: null },
      data: { revokedAt: new Date() }
    });
    if (result.count) await writeAudit(tx, {
      actor: owner.username, action: 'bot.api.token.revoked', entity: 'MemberBot', entityId: req.params.id,
      metadata: { tokenId: req.params.tokenId }
    });
    return result.count;
  });
  return revoked ? ok(res, { revoked: true }) : fail(res, 404, 'API token not found', 'NOT_FOUND');
}));
