import { NextFunction, Request, Response } from 'express';
import { fail } from '../utils/response.js';
import { createSecurityContext } from './context.js';
import { securityFeatures, securityEnabled } from './config.js';
import { evaluateRequestRisk } from './detectors/request-risk.js';
import { attachSecurityResponseAudit, recordSecurityEvent } from './audit/events.js';
import {
  banSubjectInMemory,
  findActiveRequestBlock,
  recordInMemoryStrike
} from './responders/active-defense.js';

const MAX_URL_LENGTH = 4096;

export const securityGateway = (req: Request, res: Response, next: NextFunction) => {
  const ctx = createSecurityContext(req, res);
  req.securityContext = ctx;

  if (!securityEnabled) return next();

  // Fast O(1) RAM block check (0 PostgreSQL queries per request)
  const block = findActiveRequestBlock(ctx);
  if (block) {
    void recordSecurityEvent(ctx, {
      action: 'active-defense.block.hit',
      severity: 'high',
      decision: 'deny',
      metadata: { blockId: block.id, reason: block.reason }
    });
    return fail(res, 403, 'Request blocked by security policy', 'SECURITY_BLOCKED');
  }

  // Reject oversized URLs or malformed percent-encoding before touching routing/DB
  if ((req.originalUrl?.length ?? 0) > MAX_URL_LENGTH) {
    recordInMemoryStrike(ctx.ipHash, 'Oversized request URL', 2);
    return fail(res, 414, 'Request URI too long', 'URI_TOO_LONG');
  }

  attachSecurityResponseAudit(req);

  const risk = evaluateRequestRisk(req);
  ctx.riskScore = risk.riskScore;
  ctx.signals = risk.signals;

  if (securityFeatures.audit && ctx.riskScore >= 20) {
    void recordSecurityEvent(ctx, {
      action: 'request.risk.detected',
      severity: ctx.riskScore >= 70 ? 'high' : 'medium',
      decision: 'audit',
      metadata: { signals: ctx.signals }
    });
  }

  if (ctx.riskScore >= 45 && ctx.riskScore < 70 && ctx.ipHash) {
    // Accumulate strikes for repeated medium-high probes (e.g. SQLi/XSS fuzzing)
    recordInMemoryStrike(ctx.ipHash, 'Repeated high-risk probe', 2);
  }

  if (securityFeatures.blockHighRiskRequests && ctx.riskScore >= 70) {
    if (securityFeatures.activeDefense && ctx.ipHash) {
      banSubjectInMemory({
        subjectType: 'ip',
        subjectHash: ctx.ipHash,
        reason: 'High risk request pattern',
        severity: 'high'
      });
    }
    void recordSecurityEvent(ctx, {
      action: 'request.risk.blocked',
      severity: 'high',
      decision: 'deny',
      metadata: { signals: ctx.signals }
    });
    return fail(res, 403, 'Request blocked by security policy', 'SECURITY_BLOCKED');
  }

  return next();
};
