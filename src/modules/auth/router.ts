import { Request, Response, Router } from 'express';
import bcrypt from 'bcryptjs';
import jwt from 'jsonwebtoken';
import { createHash, randomUUID } from 'crypto';
import { AccountStatus, Role, Track } from '@prisma/client';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { env } from '../../config/env.js';
import { allow, auth, hasPl7MaintenanceAccess } from '../../middleware/auth.js';
import { authRateLimiter } from '../../middleware/security.js';
import { validateBody } from '../../middleware/validate.js';
import { fail, ok } from '../../utils/response.js';
import { paginated, parsePagination } from '../../utils/pagination.js';
import { normalizeUserRole, serializeUser } from '../../utils/serializers.js';
import { ensureInstituteMembership, syncDivisionMembership } from '../chat/service.js';
import { createNotification } from '../notifications/service.js';
import { eraseAccount } from '../personnel/erase.js';
import { restoreExpiredAccountStatus, updateAccountStatus } from '../personnel/service.js';
import { writeAudit } from '../../utils/audit.js';
import { createSecuritySession, revokeSecuritySessions, touchSecuritySession } from '../../security/sessions/session-service.js';
import { recordSecurityEvent } from '../../security/audit/events.js';
import { securityFeatures } from '../../security/config.js';
import { requireTurnstile } from '../../security/turnstile.js';
import { signWardSession, verifyWardSession } from '../../security/sessions/ward-session.js';
import { wardOrder } from '../../security/sessions/ward-order.js';
import { securityLimiters } from '../../security/rate-limit/limiters.js';

let activeBcryptOps = 0;
const withBcryptGuard = async <T>(res: Response, task: () => Promise<T>): Promise<T | null> => {
  if (activeBcryptOps >= env.maxConcurrentBcrypt) {
    fail(res, 503, 'Authentication service busy, please retry shortly', 'AUTH_BUSY');
    return null;
  }
  activeBcryptOps += 1;
  try {
    return await task();
  } finally {
    activeBcryptOps = Math.max(0, activeBcryptOps - 1);
  }
};

export const authRouter = Router();
const passwordResetRequestModel = (prisma as any).passwordResetRequest as {
  findFirst: (args: Record<string, unknown>) => Promise<any>;
  findMany: (args: Record<string, unknown>) => Promise<any[]>;
  findUnique: (args: Record<string, unknown>) => Promise<any>;
  create: (args: Record<string, unknown>) => Promise<any>;
  update: (args: Record<string, unknown>) => Promise<any>;
  count: (args: Record<string, unknown>) => Promise<number>;
  deleteMany: (args: Record<string, unknown>) => Promise<{ count: number }>;
};

const registerSchema = z.object({
  email: z.string().email(),
  password: z.string().min(12).max(128),
  username: z.string().min(3).max(30)
});

const loginSchema = z.object({
  email: z.string().trim().min(3).max(254), // or the username
  password: z.string().min(1).max(128)
});

const refreshSchema = z.object({
  refreshToken: z.string().min(10).optional()
});
const wardWebsiteSchema = z.object({
  refreshToken: z.string().min(10)
});
const wardOrderSchema = z.object({
  order: z.string().min(10).max(4096)
});
const wardPasswordSchema = wardOrderSchema.extend({
  newPassword: z.string().min(12).max(128)
});
const forgotPasswordSchema = z.object({
  email: z.string().email()
});
const passwordResetRequestSchema = z.object({
  email: z.string().email(),
  username: z.string().min(3).max(30),
  newPassword: z.string().min(12).max(128),
  confirmPassword: z.string().min(12).max(128),
  identityProof: z.string().min(12).max(2000)
}).refine((value) => value.newPassword === value.confirmPassword, {
  path: ['confirmPassword'],
  message: 'Password confirmation does not match'
});
const passwordResetConfirmSchema = z.object({
  email: z.string().email(),
  username: z.string().min(3).max(30),
  newPassword: z.string().min(12).max(128),
  confirmPassword: z.string().min(12).max(128)
}).refine((value) => value.newPassword === value.confirmPassword, {
  path: ['confirmPassword'],
  message: 'Password confirmation does not match'
});
const passwordResetReviewSchema = z.object({
  status: z.enum(['approved', 'rejected']),
  reviewNote: z.string().trim().max(1000).optional()
});
const changePasswordSchema = z.object({
  currentPassword: z.string().min(1),
  newPassword: z.string().min(12).max(128)
});
const deleteAccountSchema = z.object({
  password: z.string().min(1)
});

const serializePasswordResetRequest = (
  request: {
    id: string;
    email: string;
    username: string;
    identityProof: string;
    status: string;
    reviewNote?: string | null;
    createdAt: Date;
    updatedAt: Date;
    reviewedAt?: Date | null;
    completedAt?: Date | null;
    targetUser?: { id: string; username: string; email: string; level: number; role: Role; track: Track } | null;
    reviewedBy?: { id: string; username: string; email: string; level: number; role: Role; track: Track } | null;
  }
) => ({
  id: request.id,
  email: request.email,
  username: request.username,
  identityProof: request.identityProof,
  status: request.status,
  reviewNote: request.reviewNote ?? undefined,
  createdAt: request.createdAt.toISOString(),
  updatedAt: request.updatedAt.toISOString(),
  reviewedAt: request.reviewedAt?.toISOString(),
  completedAt: request.completedAt?.toISOString(),
  targetUser: request.targetUser ? serializeUser(request.targetUser as any) : undefined,
  reviewedBy: request.reviewedBy ? serializeUser(request.reviewedBy as any) : undefined
});

const inactiveAccountFailure = (status: AccountStatus) => {
  if (status === AccountStatus.banned) return ['Account is banned', 'ACCOUNT_BANNED'] as const;
  if (status === AccountStatus.suspended) return ['Account is suspended', 'ACCOUNT_SUSPENDED'] as const;
  if (status === AccountStatus.deleted) return ['Account has been deleted', 'ACCOUNT_DELETED'] as const;
  return ['Account is not active', 'ACCOUNT_INACTIVE'] as const;
};

const hashRefreshToken = (token: string) => createHash('sha256').update(token).digest('hex');

const readCookie = (req: Request, name: string) => {
  const cookie = req.headers.cookie;
  if (!cookie) return undefined;
  const pair = cookie
    .split(';')
    .map((part) => part.trim())
    .find((part) => part.startsWith(`${name}=`));
  return pair ? decodeURIComponent(pair.slice(name.length + 1)) : undefined;
};

const setAuthCookies = (res: Response, tokens: { token: string; refreshToken: string }) => {
  if (!env.authCookieEnabled) return;
  const cookieOptions = {
    httpOnly: true,
    secure: env.nodeEnv === 'production',
    sameSite: 'none' as const,
    path: '/',
    ...(env.authCookieDomain ? { domain: env.authCookieDomain } : {})
  };
  res.cookie('morneven_access_token', tokens.token, { ...cookieOptions, maxAge: 60 * 60 * 1000 });
  res.cookie('morneven_refresh_token', tokens.refreshToken, { ...cookieOptions, maxAge: 7 * 24 * 60 * 60 * 1000 });
};

const clearAuthCookies = (res: Response) => {
  if (!env.authCookieEnabled) return;
  const cookieOptions = {
    httpOnly: true,
    secure: env.nodeEnv === 'production',
    sameSite: 'none' as const,
    path: '/',
    ...(env.authCookieDomain ? { domain: env.authCookieDomain } : {})
  };
  res.clearCookie('morneven_access_token', cookieOptions);
  res.clearCookie('morneven_refresh_token', cookieOptions);
};

const issueTokens = async (
  user: { id: string; username: string; role: Role; level: number; track: Track },
  req?: Request,
  existingSessionId?: string,
  db: Pick<typeof prisma, 'refreshToken'> = prisma
) => {
  const sessionId = existingSessionId ?? (await createSecuritySession(user.id, req));
  const token = jwt.sign(
    { sub: user.id, username: user.username, role: user.role, level: user.level, track: user.track, sid: sessionId },
    env.jwtAccessSecret,
    { algorithm: 'HS256', expiresIn: '1h' }
  );
  // Without a unique id, tokens issued within the same second are identical, so
  // a rotated token would still be accepted after it was used.
  const refreshToken = jwt.sign({ sub: user.id, sid: sessionId, jti: randomUUID() }, env.jwtRefreshSecret, { algorithm: 'HS256', expiresIn: '7d' });
  await db.refreshToken.create({
    data: {
      token: hashRefreshToken(refreshToken),
      userId: user.id,
      sessionId,
      expiresAt: new Date(Date.now() + 7 * 86400000)
    }
  });
  if (sessionId) await touchSecuritySession(sessionId);
  return { token, refreshToken };
};

authRouter.post('/register', authRateLimiter, requireTurnstile, validateBody(registerSchema), async (req, res) => {
  const email = String(req.body.email).trim().toLowerCase();
  const password = String(req.body.password);
  const username = String(req.body.username).trim();
  const existing = await prisma.user.findFirst({
    where: { OR: [{ email: { equals: email, mode: 'insensitive' } }, { username: { equals: username, mode: 'insensitive' } }] }
  });
  if (existing) return fail(res, 409, 'User already exists', 'CONFLICT');

  const passwordHash = await withBcryptGuard<string>(res, () => bcrypt.hash(password, 12));
  if (!passwordHash) return;
  const user = await prisma.user.create({
    data: { email, username, passwordHash, role: Role.personel, level: 1, track: Track.executive }
  });

  const { token, refreshToken } = await issueTokens(user, req);
  setAuthCookies(res, { token, refreshToken });
  await ensureInstituteMembership(user.username, user.level);
  await syncDivisionMembership(user.username, user.track, user.level);
  await createNotification({
    kind: 'system',
    title: 'Welcome to Morneven Institute',
    body: 'Your personnel account is active.',
    recipient: user.username,
    sender: 'system',
    link: '/home'
  });

  return ok(res, { token, refreshToken, user: serializeUser(user) }, 'Registered');
});

authRouter.post('/login', authRateLimiter, requireTurnstile, validateBody(loginSchema), async (req, res) => {
  const login = String(req.body.email).trim().toLowerCase();
  const password = String(req.body.password);
  const field = login.includes('@') ? 'email' : 'username';
  let user = await prisma.user.findFirst({ where: { [field]: { equals: login, mode: 'insensitive' } } });
  if (user?.isBot) return fail(res, 401, 'Invalid credentials', 'UNAUTHORIZED');
  if (!user) {
    void recordSecurityEvent(req, { action: 'auth.login.failed', severity: 'low', decision: 'deny', metadata: { reason: 'unknown-email' } });
    return fail(res, 401, 'Invalid credentials', 'UNAUTHORIZED');
  }
  user = await restoreExpiredAccountStatus(prisma, user);
  if (user.accountStatus !== AccountStatus.active) {
    const [message, errorCode] = inactiveAccountFailure(user.accountStatus);
    void recordSecurityEvent(req, { action: 'auth.login.inactive', severity: 'medium', decision: 'deny', metadata: { accountStatus: user.accountStatus } });
    return fail(res, 403, message, errorCode);
  }

  const valid = await withBcryptGuard<boolean>(res, () => bcrypt.compare(password, user!.passwordHash));
  if (valid === null) return;
  if (!valid) {
    void recordSecurityEvent(req, { action: 'auth.login.failed', severity: 'low', decision: 'deny', metadata: { reason: 'bad-password', userId: user.id } });
    return fail(res, 401, 'Invalid credentials', 'UNAUTHORIZED');
  }

  await prisma.refreshToken.deleteMany({ where: { userId: user.id, expiresAt: { lte: new Date() } } });
  const { token, refreshToken } = await issueTokens(user, req);
  setAuthCookies(res, { token, refreshToken });
  await recordSecurityEvent(req, { action: 'auth.login.success', severity: 'low', decision: 'allow', metadata: { userId: user.id } });

  return ok(res, {
    token,
    refreshToken,
    user: {
      ...serializeUser(user),
      role: normalizeUserRole(user.role, user.level)
    }
  });
});

authRouter.post('/refresh', authRateLimiter, validateBody(refreshSchema), async (req, res) => {
  const refreshToken = req.body.refreshToken || readCookie(req, 'morneven_refresh_token');

  let payload: { sub: string; sid?: string };
  try {
    payload = jwt.verify(refreshToken, env.jwtRefreshSecret, { algorithms: ['HS256'] }) as typeof payload;
  } catch {
    await recordSecurityEvent(req, { action: 'auth.refresh.invalid', severity: 'medium', decision: 'deny' });
    return fail(res, 401, 'Invalid refresh token', 'UNAUTHORIZED');
  }

  const token = hashRefreshToken(refreshToken);
  const rejectReuse = async () => {
    if (securityFeatures.activeDefense) {
      await prisma.refreshToken.deleteMany({ where: { userId: payload.sub } });
      await revokeSecuritySessions({ userId: payload.sub, reason: 'Refresh token reuse or invalid refresh token' });
    }
    await recordSecurityEvent(req, {
      action: 'auth.refresh.reuse-or-invalid',
      severity: 'high',
      decision: 'deny',
      metadata: { userId: payload.sub, sessionId: payload.sid }
    });
    return fail(res, 401, 'Invalid refresh token', 'UNAUTHORIZED');
  };

  const stored = await prisma.refreshToken.findUnique({ where: { token } });
  if (!stored || stored.userId !== payload.sub || stored.expiresAt <= new Date()) return rejectReuse();

  let dbUser = await prisma.user.findUnique({ where: { id: payload.sub } });
  if (!dbUser || dbUser.isBot) return fail(res, 401, 'Invalid refresh token', 'UNAUTHORIZED');
  dbUser = await restoreExpiredAccountStatus(prisma, dbUser);
  if (dbUser.accountStatus !== AccountStatus.active) {
    await prisma.refreshToken.deleteMany({ where: { userId: dbUser.id } });
    const [message, errorCode] = inactiveAccountFailure(dbUser.accountStatus);
    return fail(res, 403, message, errorCode);
  }

  // Using up the old token and storing the new one succeed or fail together. A
  // database error in between would otherwise look like token reuse on retry.
  const user = dbUser;
  const rotated = await prisma.$transaction(async (tx) => {
    const consumed = await tx.refreshToken.deleteMany({
      where: { token, userId: user.id, expiresAt: { gt: new Date() } }
    });
    return consumed.count === 1 ? issueTokens(user, req, stored.sessionId ?? payload.sid, tx) : null;
  });
  if (!rotated) return rejectReuse();

  setAuthCookies(res, rotated);
  return ok(res, rotated);
});

authRouter.get('/me', auth, async (req, res) => ok(res, req.user));

// WARD follows a website session for up to 12 hours, longer than the one-hour
// access token. This token can only ask whether that session is still valid.
authRouter.post('/ward-session', auth, async (req, res) => {
  const { id, sessionId } = req.user!;
  if (id === 'guest' || !sessionId) return fail(res, 409, 'This session cannot be followed', 'SESSION_NOT_TRACKED');
  return ok(res, { token: signWardSession(id, sessionId) });
});

authRouter.get('/ward-session', async (req, res) => {
  const claims = verifyWardSession(req.headers.authorization?.replace(/^Bearer /, ''));
  if (!claims) return fail(res, 401, 'Invalid token', 'UNAUTHORIZED');
  const session = await prisma.securitySession.findUnique({ where: { id: claims.sessionId }, include: { user: true } });
  if (!session || session.revokedAt || session.userId !== claims.userId || session.user.isBot) {
    return fail(res, 401, 'Session ended', 'UNAUTHORIZED');
  }
  if (session.user.accountStatus !== AccountStatus.active) {
    const [message, errorCode] = inactiveAccountFailure(session.user.accountStatus);
    return fail(res, 403, message, errorCode);
  }
  const { id, username, accountStatus } = session.user;
  return ok(res, { id, username, accountStatus, sessionId: session.id });
});

authRouter.delete('/ward-session', async (req, res) => {
  const claims = verifyWardSession(req.headers.authorization?.replace(/^Bearer /, ''));
  if (!claims) return fail(res, 401, 'Invalid token', 'UNAUTHORIZED');
  await prisma.refreshToken.deleteMany({ where: claims });
  await revokeSecuritySessions({ ...claims, reason: 'Signed out in WARD' });
  return ok(res, { loggedOut: true });
});

// People sign in at WARD, which keeps the refresh token. This gives the website
// its own tokens for the same session, so signing out ends both.
authRouter.post('/ward-session/website', authRateLimiter, validateBody(wardWebsiteSchema), async (req, res) => {
  const stored = await prisma.refreshToken.findUnique({ where: { token: hashRefreshToken(req.body.refreshToken) } });
  if (!stored?.sessionId || stored.expiresAt <= new Date()) return fail(res, 401, 'Session ended', 'UNAUTHORIZED');
  const session = await prisma.securitySession.findUnique({ where: { id: stored.sessionId }, include: { user: true } });
  if (!session || session.revokedAt || session.userId !== stored.userId || session.user.isBot) {
    return fail(res, 401, 'Session ended', 'UNAUTHORIZED');
  }
  const { user } = session;
  if (user.accountStatus !== AccountStatus.active) {
    const [message, errorCode] = inactiveAccountFailure(user.accountStatus);
    return fail(res, 403, message, errorCode);
  }
  const tokens = await issueTokens(user, req, session.id);
  return ok(res, { ...tokens, user: { ...serializeUser(user), role: normalizeUserRole(user.role, user.level) } });
});

// WARD's owner can replace a password without the old one. WARD sends this once
// to lock the account and again with the password that the person then chose.
authRouter.post('/ward-password', securityLimiters.wardOrder, validateBody(wardPasswordSchema), wardOrder('password'), async (req, res) => {
  const user = await prisma.user.findUnique({ where: { id: res.locals.userId } });
  if (!user || user.isBot) return fail(res, 404, 'This website account no longer exists', 'NOT_FOUND');
  if (user.accountStatus === AccountStatus.deleted) {
    return fail(res, 409, 'This account was deleted on the website, so it cannot get a new password', 'ACCOUNT_DELETED');
  }
  const passwordHash = await withBcryptGuard<string>(res, () => bcrypt.hash(req.body.newPassword, 12));
  if (!passwordHash) return;
  await prisma.$transaction(async (tx) => {
    await tx.user.update({ where: { id: user.id }, data: { passwordHash } });
    // An earlier request would otherwise still put its own password into use.
    await (tx as any).passwordResetRequest.updateMany({
      where: { targetUserId: user.id, status: { in: ['pending', 'approved'] } },
      data: { status: 'rejected' }
    });
    await tx.refreshToken.deleteMany({ where: { userId: user.id } });
    await writeAudit(tx, { actor: 'WARD', action: 'auth.ward-password', entity: 'User', entityId: user.id });
  });
  await revokeSecuritySessions({ userId: user.id, reason: 'Password reset in WARD' });
  return ok(res, { changed: true });
});

// Erasing cannot be undone. What the person published stays available.
authRouter.post('/ward-erase', securityLimiters.wardOrder, validateBody(wardOrderSchema), wardOrder('erase'), async (_req, res) => {
  const refusal = await eraseAccount(res.locals.userId);
  if (refusal) return fail(res, 409, refusal, 'CONFLICT');
  return ok(res, { erased: true });
});

authRouter.post('/guest', securityLimiters.guest, async (_req, res) => {
  const token = jwt.sign(
    { sub: 'guest', username: 'guest', role: Role.guest, level: 0, track: Track.executive },
    env.jwtAccessSecret,
    { algorithm: 'HS256', expiresIn: '15m' }
  );

  return ok(res, {
    token,
    refreshToken: null,
    user: { id: 'guest', username: 'guest', email: null, role: Role.guest, status: AccountStatus.active, level: 0, track: Track.executive }
  });
});
authRouter.post('/logout', auth, async (req, res) => {
  if (req.user!.id !== 'guest') {
    await prisma.refreshToken.deleteMany({ where: { userId: req.user!.id } });
    await revokeSecuritySessions({ userId: req.user!.id, reason: 'User logout' });
  }
  clearAuthCookies(res);
  return ok(res, { loggedOut: true });
});

authRouter.post('/validate-token', auth, async (_req, res) => ok(res, { valid: true }));

const resetCutoff = () => new Date(Date.now() - 48 * 60 * 60 * 1000);

authRouter.post('/forgot-password', authRateLimiter, requireTurnstile, validateBody(forgotPasswordSchema), (_req, res) => {
  return fail(res, 410, 'Request an administrator review from Forgot password.', 'ADMIN_REVIEW_REQUIRED');
});

authRouter.post('/password-reset/request', authRateLimiter, requireTurnstile, validateBody(passwordResetRequestSchema), async (req, res) => {
  const email = String(req.body.email).trim().toLowerCase();
  const username = String(req.body.username).trim();
  const user = await prisma.user.findFirst({
    where: {
      email: { equals: email, mode: 'insensitive' },
      username: { equals: username, mode: 'insensitive' }
    }
  });

  // Uniform response prevents account/email enumeration while avoiding DB spam
  if (!user || user.isBot || user.accountStatus === AccountStatus.deleted) {
    return res.status(202).json({
      success: true,
      data: { accepted: true, status: 'pending' },
      message: 'If the submitted account details are valid, the reset request has been queued for review.'
    });
  }

  const openRequest = await passwordResetRequestModel.findFirst({
    where: {
      targetUserId: user.id,
      createdAt: { gte: resetCutoff() },
      status: { in: ['pending', 'approved'] }
    },
    orderBy: { createdAt: 'desc' }
  });
  if (openRequest) {
    return res.status(202).json({
      success: true,
      data: { accepted: true, status: 'pending' },
      message: 'If the submitted account details are valid, the reset request has been queued for review.'
    });
  }

  const newPasswordHash = await withBcryptGuard<string>(res, () => bcrypt.hash(String(req.body.newPassword), 12));
  if (!newPasswordHash) return;
  const created = await passwordResetRequestModel.create({
    data: {
      targetUserId: user.id,
      email,
      username: user.username,
      identityProof: String(req.body.identityProof).trim(),
      newPasswordHash
    },
    include: {
      targetUser: true,
      reviewedBy: true
    }
  });

  const reviewers = await prisma.user.findMany({
    where: {
      level: { gte: 7 },
      accountStatus: AccountStatus.active,
      role: { in: [Role.author, 'admin' as Role, 'security' as Role] }
    }
  });
  await Promise.all(
    reviewers.map((reviewer) =>
      createNotification({
        kind: 'warning',
        title: 'Password reset request submitted',
        body: `${user.username} submitted a password reset request for manual review.`,
        recipient: reviewer.username,
        sender: 'system',
        link: '/settings'
      })
    )
  );

  await writeAudit(prisma, {
    actor: user.username,
    action: 'auth.password-reset.request',
    entity: 'PasswordResetRequest',
    entityId: created.id
  });

  return res.status(201).json({ success: true, data: serializePasswordResetRequest(created) });
});

authRouter.get('/password-reset/requests', auth, allow(hasPl7MaintenanceAccess), async (req, res) => {
  const { page, pageSize, skip, take } = parsePagination(req, { pageSize: 6, maxPageSize: 50 });
  const clearableWhere = { status: { in: ['rejected', 'completed'] } };
  const [requests, total, pending, completed, clearable] = await Promise.all([
    passwordResetRequestModel.findMany({
      include: {
        targetUser: true,
        reviewedBy: true
      },
      orderBy: [{ status: 'asc' }, { createdAt: 'desc' }],
      skip,
      take
    }),
    passwordResetRequestModel.count({ where: {} }),
    passwordResetRequestModel.count({ where: { status: 'pending' } }),
    passwordResetRequestModel.count({ where: { status: 'completed' } }),
    passwordResetRequestModel.count({ where: clearableWhere })
  ]);

  return ok(res, {
    ...paginated(requests.map(serializePasswordResetRequest), page, pageSize, total),
    summary: {
      total,
      pending,
      completed,
      clearable
    }
  });
});

authRouter.delete('/password-reset/requests/history', auth, allow(hasPl7MaintenanceAccess), async (req, res) => {
  const deleted = await passwordResetRequestModel.deleteMany({
    where: {
      status: { in: ['rejected', 'completed'] }
    }
  });

  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'auth.password-reset.history.clear',
    entity: 'PasswordResetRequest',
    metadata: { count: deleted.count }
  });

  return ok(res, { deleted: deleted.count });
});

authRouter.post('/password-reset/requests/:id/review', auth, allow(hasPl7MaintenanceAccess), validateBody(passwordResetReviewSchema), async (req, res) => {
  const requestRecord = await passwordResetRequestModel.findUnique({
    where: { id: req.params.id },
    include: {
      targetUser: true,
      reviewedBy: true
    }
  });
  if (!requestRecord) return fail(res, 404, 'Password reset request not found', 'NOT_FOUND');
  if (new Date(requestRecord.createdAt) < resetCutoff()) return fail(res, 410, 'Request expired', 'EXPIRED');
  if (requestRecord.status !== 'pending') return fail(res, 409, 'Password reset request is already reviewed', 'CONFLICT');

  const reviewed = await passwordResetRequestModel.update({
    where: { id: requestRecord.id, status: 'pending', createdAt: { gte: resetCutoff() } },
    data: {
      status: req.body.status,
      reviewNote: req.body.reviewNote?.trim() || null,
      reviewedById: req.user!.id,
      reviewedAt: new Date()
    },
    include: {
      targetUser: true,
      reviewedBy: true
    }
  });

  await createNotification({
    kind: req.body.status === 'approved' ? 'system' : 'warning',
    title: req.body.status === 'approved' ? 'Password reset request approved' : 'Password reset request rejected',
    body:
      req.body.status === 'approved'
        ? 'Your password reset request has been approved. Open credential confirmation to activate the new password.'
        : req.body.reviewNote?.trim() || 'Your password reset request was rejected.',
    recipient: requestRecord.targetUser.username,
    sender: req.user!.username,
    link: '/auth/password-reset/confirm'
  });

  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'auth.password-reset.review',
    entity: 'PasswordResetRequest',
    entityId: reviewed.id,
    metadata: { status: reviewed.status }
  });

  return ok(res, serializePasswordResetRequest(reviewed));
});

authRouter.post('/password-reset/confirm', authRateLimiter, validateBody(passwordResetConfirmSchema), async (req, res) => {
  const email = String(req.body.email).trim().toLowerCase();
  const username = String(req.body.username).trim();
  const requestRecord = await passwordResetRequestModel.findFirst({
    where: {
      email,
      username: { equals: username, mode: 'insensitive' },
      createdAt: { gte: resetCutoff() },
      status: 'approved'
    },
    include: {
      targetUser: true
    },
    orderBy: { reviewedAt: 'desc' }
  });

  if (!requestRecord) return fail(res, 404, 'No approved password reset request found', 'NOT_FOUND');
  const valid = await bcrypt.compare(String(req.body.newPassword), requestRecord.newPasswordHash);
  if (!valid) return fail(res, 403, 'Submitted credentials do not match the approved request', 'FORBIDDEN');

  const confirmed = await prisma.$transaction(async (tx) => {
    const claim = await (tx as any).passwordResetRequest.updateMany({
      where: { id: requestRecord.id, status: 'approved', createdAt: { gte: resetCutoff() } },
      data: { status: 'completed', completedAt: new Date() }
    });
    if (claim.count !== 1) return false;
    await tx.user.update({
      where: { id: requestRecord.targetUserId },
      data: { passwordHash: requestRecord.newPasswordHash }
    });
    await (tx as any).passwordResetRequest.updateMany({
      where: { targetUserId: requestRecord.targetUserId, status: { in: ['pending', 'approved'] } },
      data: { status: 'rejected' }
    });
    await tx.refreshToken.deleteMany({ where: { userId: requestRecord.targetUserId } });
    await (tx as any).securitySession.updateMany({
      where: { userId: requestRecord.targetUserId, revokedAt: null },
      data: { revokedAt: new Date(), revokeReason: 'Password reset confirmed' }
    });
    await writeAudit(tx, {
      actor: requestRecord.username,
      action: 'auth.password-reset.confirm',
      entity: 'PasswordResetRequest',
      entityId: requestRecord.id
    });
    return true;
  });
  if (!confirmed) return fail(res, 409, 'Request expired or already processed', 'CONFLICT');
  return ok(res, { confirmed: true });
});

authRouter.post('/change-password', auth, validateBody(changePasswordSchema), async (req, res) => {
  const user = await prisma.user.findUnique({ where: { id: req.user!.id } });
  if (!user) return fail(res, 401, 'Invalid user', 'UNAUTHORIZED');
  const valid = await bcrypt.compare(req.body.currentPassword, user.passwordHash);
  if (!valid) return fail(res, 403, 'Current password is invalid', 'FORBIDDEN');
  const passwordHash = await bcrypt.hash(req.body.newPassword, 12);
  await prisma.$transaction(async (tx) => {
    await tx.user.update({ where: { id: user.id, passwordHash: user.passwordHash }, data: { passwordHash } });
    await (tx as any).passwordResetRequest.updateMany({
      where: { targetUserId: user.id, status: { in: ['pending', 'approved'] } },
      data: { status: 'rejected' }
    });
  });
  await prisma.refreshToken.deleteMany({ where: { userId: user.id } });
  await revokeSecuritySessions({ userId: user.id, reason: 'Password changed' });
  return ok(res, { changed: true });
});

authRouter.delete('/delete-account', auth, validateBody(deleteAccountSchema), async (req, res) => {
  const user = await prisma.user.findUnique({ where: { id: req.user!.id } });
  if (!user) return fail(res, 401, 'Invalid user', 'UNAUTHORIZED');
  const valid = await bcrypt.compare(req.body.password, user.passwordHash);
  if (!valid) return fail(res, 403, 'Password confirmation failed', 'FORBIDDEN');
  const archived = await prisma.$transaction(async (tx) => {
    const updated = await updateAccountStatus(tx as any, {
      ...user,
      disciplineStrikeCount: user.disciplineStrikeCount,
      disciplineTier: user.disciplineTier
    }, AccountStatus.deleted, 'Self-deleted account');
    await writeAudit(tx, {
      actor: user.username,
      action: 'auth.delete-account',
      entity: 'User',
      entityId: user.id
    });
    await (tx as any).securitySession.updateMany({
      where: { userId: user.id, revokedAt: null },
      data: { revokedAt: new Date(), revokeReason: 'Account deleted' }
    });
    return updated;
  });
  return ok(res, { deleted: true, user: serializeUser(archived) });
});
