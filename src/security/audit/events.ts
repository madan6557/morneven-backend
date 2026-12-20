import { Prisma } from '@prisma/client';
import { Request } from 'express';
import { prisma } from '../../config/prisma.js';
import { securityFeatures } from '../config.js';
import { SecurityContext, toSafeMetadata } from '../context.js';
import { dispatchBreachAlert, recordSecurityAlertSignal } from '../alerts/telegram.js';

type SecurityEventInput = {
  action: string;
  resource?: string;
  resourceId?: string;
  severity?: 'low' | 'medium' | 'high' | 'critical';
  riskScore?: number;
  decision?: string;
  metadata?: Record<string, unknown>;
};

const MAX_QUEUE_SIZE = 500;
const BATCH_FLUSH_THRESHOLD = 50;
const BATCH_FLUSH_INTERVAL_MS = 5000;

const eventQueue: Prisma.SecurityEventCreateManyInput[] = [];
let flushTimer: NodeJS.Timeout | null = null;
let flushing = false;

const requestSecurityContext = (req?: Request): SecurityContext | undefined => req?.securityContext;
const isRequest = (value: Request | SecurityContext | undefined): value is Request =>
  Boolean(value && 'headers' in value);
const isSecurityContext = (value: Request | SecurityContext | undefined): value is SecurityContext =>
  Boolean(value && 'routeGroup' in value);

export const flushSecurityEvents = async () => {
  if (flushing || eventQueue.length === 0) return;
  flushing = true;
  const batch = eventQueue.splice(0, 100);
  try {
    await prisma.securityEvent.createMany({ data: batch });
  } catch {
    // Drop failed audit batch under overload rather than crashing or looping DB writes.
  } finally {
    flushing = false;
  }
};

export const securityAuditPending = () => flushing || eventQueue.length > 0;

const scheduleFlush = () => {
  if (flushTimer) return;
  flushTimer = setTimeout(() => {
    flushTimer = null;
    void flushSecurityEvents();
  }, BATCH_FLUSH_INTERVAL_MS);
  flushTimer.unref();
};

export const recordSecurityEvent = async (
  reqOrContext: Request | SecurityContext | undefined,
  input: SecurityEventInput
) => {
  if (!securityFeatures.audit) return;

  const ctx = isSecurityContext(reqOrContext)
    ? reqOrContext
    : isRequest(reqOrContext)
      ? requestSecurityContext(reqOrContext)
      : undefined;
  const req = isRequest(reqOrContext) ? reqOrContext : undefined;

  const alertMeta = {
    sourceIp: ctx?.ip,
    riskScore: input.riskScore ?? ctx?.riskScore ?? 0,
    detail: `${input.action}${ctx?.signals?.length ? ` (${ctx.signals.map((s) => s.key).join(',')})` : ''}`
  };

  if (input.action.startsWith('security.breached.') && input.decision === 'breached' && input.severity === 'critical') {
    dispatchBreachAlert({
      sourceIp: ctx?.ip,
      targetPath: ctx?.path,
      riskScore: input.riskScore ?? ctx?.riskScore ?? 95,
      detail: alertMeta.detail,
    });
  } else if (input.action.startsWith('rate-limit.') || input.action === 'request.rate-limited') {
    recordSecurityAlertSignal('rate_limit', ctx?.path, false, { ...alertMeta, action: 'RATE_LIMITED' });
  } else if (input.action === 'request.risk.blocked' && input.decision === 'deny') {
    recordSecurityAlertSignal('high_risk', ctx?.path, true, { ...alertMeta, action: 'BLOCKED' });
  } else if (input.action.startsWith('auth.')) {
    if (input.decision === 'deny') recordSecurityAlertSignal('auth_abuse', ctx?.path, false, { ...alertMeta, action: 'BLOCKED' });
  } else if (input.action.startsWith('file.upload.blocked')) {
    recordSecurityAlertSignal('upload_block', ctx?.path, false, { ...alertMeta, action: 'BLOCKED' });
  }

  const metadata = toSafeMetadata({
    ...(input.metadata ?? {}),
    path: ctx?.path,
    method: ctx?.method,
    routeGroup: ctx?.routeGroup,
    signals: ctx?.signals?.map((signal: SecurityContext['signals'][number]) => signal.key)
  }) as Prisma.InputJsonValue;

  if (eventQueue.length >= MAX_QUEUE_SIZE) {
    eventQueue.shift();
  }

  eventQueue.push({
    requestId: ctx?.requestId,
    actorId: req?.user?.id,
    actorUsername: req?.user?.username,
    sessionId: req?.user?.sessionId ?? ctx?.sessionId,
    ipHash: ctx?.ipHash,
    userAgentHash: ctx?.userAgentHash,
    action: input.action,
    resource: input.resource,
    resourceId: input.resourceId,
    severity: input.severity ?? 'low',
    riskScore: input.riskScore ?? ctx?.riskScore ?? 0,
    decision: input.decision ?? 'audit',
    metadata
  });

  if (eventQueue.length >= BATCH_FLUSH_THRESHOLD) {
    void flushSecurityEvents();
  } else {
    scheduleFlush();
  }
};

export const attachSecurityResponseAudit = (req: Request) => {
  if (!securityFeatures.audit) return;
  const res = req.res;
  if (!res) return;

  res.once('finish', () => {
    const status = res.statusCode;
    // The route owns authorization. Its status code and heuristic score cannot establish a breach.
    if (![401, 403, 429].includes(status)) return;

    void recordSecurityEvent(req, {
      action: status === 429 ? 'request.rate-limited' : status === 403 ? 'request.forbidden' : 'request.unauthorized',
      severity: status === 429 ? 'medium' : 'low',
      decision: 'deny',
      metadata: { status }
    });
  });
};
