import type { Request, Response } from 'express';
import { env } from '../config/env.js';

const cookieName = (kind: 'access' | 'refresh') =>
  env.nodeEnv === 'production' ? `__Host-morneven_${kind}_token` : `morneven_dev_${kind}_token`;

export const readUniqueCookie = (header: string | undefined, name: string): string | undefined => {
  const matches = (header ?? '').split(';').map(part => part.trim()).filter(part => part.startsWith(`${name}=`));
  if (matches.length !== 1) return undefined;
  try {
    return decodeURIComponent(matches[0].slice(name.length + 1));
  } catch {
    return undefined;
  }
};

export const trustedCookieOrigin = (method: string, origin: string | undefined, allowed: string[]) =>
  ['GET', 'HEAD', 'OPTIONS'].includes(method) || (!!origin && allowed.includes(origin));

export const readAuthCookie = (req: Request, kind: 'access' | 'refresh') =>
  env.authCookieEnabled ? readUniqueCookie(req.headers.cookie, cookieName(kind)) : undefined;

export const allowsCookieRequest = (req: Request) =>
  trustedCookieOrigin(req.method, req.headers.origin, env.corsOrigins);

const options = {
  httpOnly: true,
  secure: env.nodeEnv === 'production',
  sameSite: 'lax' as const,
  path: '/'
};

const clearLegacy = (res: Response) => {
  for (const kind of ['access', 'refresh']) {
    const name = `morneven_${kind}_token`;
    res.clearCookie(name, options);
    if (env.authCookieDomain) res.clearCookie(name, { ...options, domain: env.authCookieDomain });
  }
};

export const setAuthCookies = (res: Response, tokens: { token: string; refreshToken: string }) => {
  if (!env.authCookieEnabled) return;
  clearLegacy(res);
  res.cookie(cookieName('access'), tokens.token, { ...options, maxAge: 60 * 60 * 1000 });
  res.cookie(cookieName('refresh'), tokens.refreshToken, { ...options, maxAge: 7 * 24 * 60 * 60 * 1000 });
};

export const clearAuthCookies = (res: Response) => {
  clearLegacy(res);
  if (!env.authCookieEnabled) return;
  res.clearCookie(cookieName('access'), options);
  res.clearCookie(cookieName('refresh'), options);
};
