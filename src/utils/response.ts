import { Response } from 'express';

export const ok = (res: Response, data: unknown, message?: string) => res.json({ success: true, message, data });

export const fail = (
  res: Response,
  code: number,
  message: string,
  errorCode = 'REQUEST_ERROR',
  errors?: unknown
) =>
  // Without this, Cloudflare tells browsers to keep a missing image's 404 for 4 hours.
  res.status(code).set('Cache-Control', 'no-store').json({ success: false, message, errorCode, errors });
