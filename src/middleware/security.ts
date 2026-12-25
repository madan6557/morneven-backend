import compression from 'compression';
import cors from 'cors';
import helmet from 'helmet';
import rateLimit from 'express-rate-limit';
import { Express, Request } from 'express';
import { env } from '../config/env.js';
import { getRequestIp } from '../security/context.js';

const isBotManagerPath = (path: string) => path.startsWith('/api/bot-manager') || path.startsWith('/v1/bot-manager');
const isInternalMigrationPath = (path: string) =>
  path.startsWith('/api/settings/migration/') || path.startsWith('/v1/settings/migration/');

// WARD checks every signed-in user from one address. The token is verified before any database work.
const isWardSessionCheck = (req: Request) =>
  req.method === 'GET' && (req.path === '/api/auth/ward-session' || req.path === '/v1/auth/ward-session');

const trustedIpKey = (req: Request) => getRequestIp(req) ?? 'unknown';

export const globalRateLimiter = rateLimit({
  windowMs: env.rateLimitWindowMs,
  max: env.rateLimitMax,
  standardHeaders: true,
  legacyHeaders: false,
  validate: { xForwardedForHeader: false },
  keyGenerator: (req) => trustedIpKey(req as Request),
  skip: (req) => isBotManagerPath(req.path) || isInternalMigrationPath(req.path) || isWardSessionCheck(req as Request),
  message: {
    success: false,
    message: 'Too many requests, please try again later.',
    errorCode: 'RATE_LIMITED'
  }
});

export const authRateLimiter = rateLimit({
  windowMs: env.authRateLimitWindowMs,
  max: env.authRateLimitMax,
  standardHeaders: true,
  legacyHeaders: false,
  validate: { xForwardedForHeader: false },
  keyGenerator: (req) => trustedIpKey(req as Request),
  message: {
    success: false,
    message: 'Too many authentication attempts, please try again later.',
    errorCode: 'AUTH_RATE_LIMITED'
  }
});

export const applySecurityMiddleware = (app: Express) => {
  app.disable('x-powered-by');
  app.set('trust proxy', env.trustProxyHops);

  app.use(
    helmet({
      crossOriginResourcePolicy: { policy: 'cross-origin' },
      referrerPolicy: { policy: 'strict-origin-when-cross-origin' },
      hsts:
        env.nodeEnv === 'production'
          ? { maxAge: 31536000, includeSubDomains: true }
          : false
    })
  );
  app.use(
    cors({
      origin: (origin, callback) => {
        if (!origin || env.corsOrigins.includes(origin)) {
          callback(null, true);
          return;
        }
        callback(null, false);
      },
      credentials: true,
      methods: ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'],
      allowedHeaders: ['Content-Type', 'Authorization', 'X-Request-Id', 'Idempotency-Key', 'X-Turnstile-Token'],
      exposedHeaders: ['Content-Disposition']
    })
  );

  app.use(globalRateLimiter);
  app.use(compression());
};
