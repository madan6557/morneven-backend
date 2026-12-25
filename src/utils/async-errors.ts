import { createRequire } from 'node:module';
import type { NextFunction, Request, Response } from 'express';

type Handler = (req: Request, res: Response, next: NextFunction) => unknown;

// Express 4 ignores the promise that an async handler returns. A rejected
// database call then ends the whole process instead of one request. Passing
// the rejection on sends it to the normal error handler.
const Layer = createRequire(import.meta.url)('express/lib/router/layer') as {
  prototype: { handle: Handler; handle_request: Handler };
};

Layer.prototype.handle_request = function handleRequest(req, res, next) {
  const handler = this.handle;
  if (handler.length > 3) return next();
  try {
    const result = handler(req, res, next);
    if (result instanceof Promise) result.catch((error: unknown) => next(error ?? new Error('Request failed')));
  } catch (error) {
    next(error);
  }
};
