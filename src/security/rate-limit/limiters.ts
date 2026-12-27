import rateLimit from 'express-rate-limit';
import { Request, Response } from 'express';
import { env } from '../../config/env.js';
import { fail } from '../../utils/response.js';
import { securityFeatures } from '../config.js';
import { getRequestIp, hashSecurityValue } from '../context.js';
import { recordSecurityEvent } from '../audit/events.js';
import { recordInMemoryStrike } from '../responders/active-defense.js';

const keyForRequest = (req: Request, group: string) => {
  const userKey = req.user?.id && req.user.id !== 'guest' ? `user:${req.user.id}` : undefined;
  const ipHash = req.securityContext?.ipHash ?? hashSecurityValue(getRequestIp(req)) ?? 'unknown';
  return `${group}:${userKey ?? `ip:${ipHash}`}`;
};

export const securityRouteLimiter = (
  group: string,
  input: { windowMs: number; max: number; strikeWeight?: number; skip?: (req: Request) => boolean }
) =>
  rateLimit({
    windowMs: input.windowMs,
    max: input.max,
    standardHeaders: true,
    legacyHeaders: false,
    validate: { xForwardedForHeader: false },
    skip: (req) => !securityFeatures.routeRateLimit || Boolean(input.skip?.(req as Request)),
    keyGenerator: (req) => keyForRequest(req as Request, group),
    handler: (req: Request, res: Response) => {
      if (input.strikeWeight && req.securityContext?.ipHash) {
        recordInMemoryStrike(req.securityContext.ipHash, `Rate-limit abuse (${group})`, input.strikeWeight);
      }
      void recordSecurityEvent(req, {
        action: `rate-limit.${group}`,
        severity: 'medium',
        decision: 'deny',
        metadata: { group }
      });
      return fail(res, 429, 'Too many requests, please try again later.', 'RATE_LIMITED');
    }
  });

// WARD asks for all its users from one address, always with a signed token.
const isAuthSessionRead = (req: Request) =>
  (req.method === 'GET' && req.path === '/me') || ['/ward-session', '/ward-password', '/ward-erase'].includes(req.path);
const isInternalMigrationRoute = (req: Request) => req.path.startsWith('/migration/');

export const securityLimiters = {
  auth: securityRouteLimiter('auth', {
    windowMs: env.authRateLimitWindowMs,
    max: env.authRateLimitMax,
    strikeWeight: 2,
    skip: isAuthSessionRead
  }),
  // The owner may handle many accounts in a row, but refused orders cost work too.
  wardOrder: securityRouteLimiter('ward-order', { windowMs: 15 * 60 * 1000, max: 60 }),
  guest: securityRouteLimiter('guest', {
    windowMs: 5 * 60 * 1000,
    max: 15,
    strikeWeight: 1
  }),
  files: securityRouteLimiter('files', {
    windowMs: env.rateLimitWindowMs,
    max: Math.min(env.rateLimitMax, 80),
    strikeWeight: 1
  }),
  chat: securityRouteLimiter('chat', { windowMs: 60 * 1000, max: 90, strikeWeight: 1 }),
  management: securityRouteLimiter('management', { windowMs: 15 * 60 * 1000, max: 120, strikeWeight: 1 }),
  admin: securityRouteLimiter('admin', {
    windowMs: 15 * 60 * 1000,
    max: 120,
    strikeWeight: 1,
    skip: isInternalMigrationRoute
  }),
  migration: securityRouteLimiter('migration', {
    windowMs: env.migrationRateLimitWindowMs,
    max: env.migrationRateLimitMax
  }),
  botManagerRead: securityRouteLimiter('bot-manager-read', { windowMs: 60 * 1000, max: 180 }),
  botManagerWrite: securityRouteLimiter('bot-manager-write', { windowMs: 15 * 60 * 1000, max: 120 }),
  security: securityRouteLimiter('security', { windowMs: 15 * 60 * 1000, max: 240 }),
  api: securityRouteLimiter('api', { windowMs: env.rateLimitWindowMs, max: env.rateLimitMax, strikeWeight: 1 }),
  publicRead: securityRouteLimiter('public-read', { windowMs: 60 * 1000, max: 90, strikeWeight: 1 })
};
