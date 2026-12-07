import { NextFunction, Request, Response } from 'express';
import { env } from '../config/env.js';
import { fail } from '../utils/response.js';
import { getRequestIp } from './context.js';
import { recordSecurityEvent } from './audit/events.js';

const TURNSTILE_VERIFY_URL = 'https://challenges.cloudflare.com/turnstile/v0/siteverify';

const extractTurnstileToken = (req: Request): string | undefined => {
  const body = req.body as Record<string, unknown> | undefined;
  const fromBody =
    (typeof body?.turnstileToken === 'string' && body.turnstileToken.trim()) ||
    (typeof body?.['cf-turnstile-response'] === 'string' && body['cf-turnstile-response'].trim()) ||
    '';
  if (fromBody) return fromBody;
  const fromHeader = req.header('x-turnstile-token')?.trim();
  return fromHeader || undefined;
};

export const verifyTurnstileToken = async (
  token: string,
  remoteIp?: string
): Promise<{ success: boolean; errorCodes?: string[] }> => {
  if (!env.turnstileSecretKey) {
    return { success: true };
  }
  try {
    const form = new URLSearchParams();
    form.set('secret', env.turnstileSecretKey);
    form.set('response', token);
    if (remoteIp) form.set('remoteip', remoteIp);

    const response = await fetch(TURNSTILE_VERIFY_URL, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: form.toString(),
      signal: AbortSignal.timeout(4000)
    });
    if (!response.ok) {
      return { success: false, errorCodes: [`http-${response.status}`] };
    }
    const payload = (await response.json()) as { success?: boolean; 'error-codes'?: string[] };
    return {
      success: Boolean(payload.success),
      errorCodes: payload['error-codes']
    };
  } catch {
    return { success: false, errorCodes: ['network-timeout'] };
  }
};

export const requireTurnstile = async (req: Request, res: Response, next: NextFunction) => {
  if (!env.turnstileSecretKey) {
    return next();
  }

  const token = extractTurnstileToken(req);
  if (!token || token.length > 2048) {
    void recordSecurityEvent(req, {
      action: 'auth.turnstile.missing',
      severity: 'medium',
      decision: 'deny'
    });
    return fail(res, 400, 'Human verification (Turnstile) is required', 'TURNSTILE_REQUIRED');
  }

  const result = await verifyTurnstileToken(token, getRequestIp(req));
  if (!result.success) {
    void recordSecurityEvent(req, {
      action: 'auth.turnstile.failed',
      severity: 'medium',
      decision: 'deny',
      metadata: { errorCodes: result.errorCodes ?? [] }
    });
    return fail(res, 403, 'Human verification failed, please retry', 'TURNSTILE_FAILED');
  }

  return next();
};
