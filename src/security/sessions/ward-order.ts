import { createPublicKey, type JsonWebKeyInput, type KeyObject } from 'node:crypto';
import type { NextFunction, Request, Response } from 'express';
import jwt from 'jsonwebtoken';
import { env } from '../../config/env.js';
import { fail } from '../../utils/response.js';
import { recordSecurityEvent } from '../audit/events.js';

// WARD's owner manages website accounts without a website session. WARD signs
// each order with the key it publishes, so the two share no secret. A sign-in
// token from WARD names an application as its audience and never one of these.
const AUDIENCES = {
  password: 'https://api.morneven.com/auth/ward-password',
  erase: 'https://api.morneven.com/auth/ward-erase'
};
export type WardAction = keyof typeof AUDIENCES;

const KEY_LIFETIME_MS = 5 * 60_000;
const RETRY_MS = 10_000;

class WardUnavailableError extends Error {}

let keys = new Map<string, KeyObject>();
let fetchedAt = 0;
let pending: Promise<void> | undefined;

const loadKeys = async () => {
  try {
    const response = await fetch(new URL('/oidc/jwks', env.wardOrigin), {
      redirect: 'error',
      signal: AbortSignal.timeout(5000)
    });
    if (!response.ok) throw new Error(`WARD answered ${response.status}`);
    const body = (await response.json()) as { keys: Array<JsonWebKeyInput['key'] & { kid: string }> };
    keys = new Map(body.keys.map((key) => [key.kid, createPublicKey({ key, format: 'jwk' })]));
    fetchedAt = Date.now();
  } catch (error) {
    throw new WardUnavailableError('WARD signing keys are unavailable', { cause: error });
  }
};

const signingKey = async (kid: string) => {
  const age = Date.now() - fetchedAt;
  // An unknown key may be a new one, but must not cause a request every time.
  if (age > KEY_LIFETIME_MS || (!keys.has(kid) && age > RETRY_MS)) {
    pending ??= loadKeys().finally(() => { pending = undefined; });
    await pending;
  }
  return keys.get(kid);
};

const verifyOrder = async (token: string, action: WardAction) => {
  const kid = jwt.decode(token, { complete: true })?.header.kid;
  const key = kid ? await signingKey(kid) : undefined;
  if (!key) return null;
  try {
    const { sub } = jwt.verify(token, key, {
      algorithms: ['RS256'],
      issuer: env.wardOrigin,
      audience: AUDIENCES[action],
      maxAge: '2m'
    }) as jwt.JwtPayload;
    return sub ?? null;
  } catch {
    return null;
  }
};

/** Lets only a valid order for this action through. Its account is in res.locals.userId. */
export const wardOrder = (action: WardAction) => async (req: Request, res: Response, next: NextFunction) => {
  try {
    const userId = await verifyOrder(req.body.order, action);
    if (userId) {
      res.locals.userId = userId;
      return next();
    }
  } catch (error) {
    if (!(error instanceof WardUnavailableError)) return next(error);
    return fail(res, 503, 'WARD could not be reached. Try again shortly.', 'WARD_UNAVAILABLE');
  }
  void recordSecurityEvent(req, { action: `auth.ward-${action}.invalid`, severity: 'high', decision: 'deny' });
  return fail(res, 401, 'Invalid order', 'UNAUTHORIZED');
};
