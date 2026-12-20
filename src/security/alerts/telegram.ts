import { env } from '../../config/env.js';

export type AlertCategory =
  | 'rate_limit'
  | 'high_risk'
  | 'ip_ban'
  | 'auth_abuse'
  | 'upload_block'
  | 'ws_abuse'
  | 'breached';

export type OpsIncidentPayload = {
  timestamp: string;
  source: string;
  category: string;
  severity: 'low' | 'medium' | 'high' | 'critical';
  action: string;
  sourceIp: string;
  targetPath: string;
  riskScore: number;
  hitCount: number;
  detail: string;
};

const counters = new Map<AlertCategory, number>();
const samplePaths = new Set<string>();
let totalSinceLastAlert = 0;
let lastSentAt = 0;
let inFlight = false;
let flushTimer: NodeJS.Timeout | null = null;

// Batched non-blocking incident queue forwarded to morneven-opsd every 5s
const opsBuffer = new Map<string, OpsIncidentPayload>();
const MAX_OPS_BUFFER = 80;
let opsFlushTimer: NodeJS.Timeout | null = null;
let opsInFlight = false;

const ALERT_MIN_EVENTS = 10;
export const securityAlertsPending = () => inFlight || opsInFlight || opsBuffer.size > 0 || (isTelegramConfigured() && totalSinceLastAlert > 0);

const escapeHtml = (value: string) =>
  value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

const isTelegramConfigured = () =>
  Boolean(env.securityAlertTelegramBotToken && env.securityAlertTelegramChatId);

const isOpsIngestConfigured = () =>
  Boolean(env.mornevenOpsIngestUrl && env.mornevenOpsIngestSecret);

const maskSourceIp = (ip?: string): string => {
  if (!ip) return 'unknown';
  if (ip.includes('.')) {
    const parts = ip.split('.');
    if (parts.length === 4) return `${parts[0]}.${parts[1]}.${parts[2]}.x`;
  }
  return ip.length > 16 ? `${ip.slice(0, 12)}...` : ip;
};

async function flushOpsIncidents() {
  if (opsInFlight || !isOpsIngestConfigured() || opsBuffer.size === 0) return;
  const incidents = Array.from(opsBuffer.values());
  opsBuffer.clear();
  opsInFlight = true;

  try {
    await fetch(env.mornevenOpsIngestUrl!, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Ops-Ingest-Secret': env.mornevenOpsIngestSecret!
      },
      body: JSON.stringify({ incidents }),
      signal: AbortSignal.timeout(3000)
    });
  } catch {
    // Non-blocking: drop cleanly if ops daemon is momentarily offline.
  } finally {
    opsInFlight = false;
  }
}

export const enqueueOpsSecurityIncident = (input: {
  category: string;
  severity: 'low' | 'medium' | 'high' | 'critical';
  action: string;
  sourceIp?: string;
  targetPath?: string;
  riskScore?: number;
  detail?: string;
}) => {
  if (!isOpsIngestConfigured()) return;
  const maskedIp = maskSourceIp(input.sourceIp);
  const path = (input.targetPath ?? '/').slice(0, 120);
  const dedupeKey = `${input.category}|${maskedIp}|${path}|${input.action}`;
  const existing = opsBuffer.get(dedupeKey);
  if (existing) {
    existing.hitCount += 1;
    existing.timestamp = new Date().toISOString();
    existing.riskScore = Math.max(existing.riskScore, input.riskScore ?? 0);
  } else {
    if (opsBuffer.size >= MAX_OPS_BUFFER) {
      const firstKey = opsBuffer.keys().next().value;
      if (firstKey) opsBuffer.delete(firstKey);
    }
    opsBuffer.set(dedupeKey, {
      timestamp: new Date().toISOString(),
      source: 'morneven-backend',
      category: input.category,
      severity: input.severity,
      action: input.action,
      sourceIp: maskedIp,
      targetPath: path,
      riskScore: input.riskScore ?? 50,
      hitCount: 1,
      detail: (input.detail ?? input.category).slice(0, 200)
    });
  }

  if (!opsFlushTimer) {
    opsFlushTimer = setTimeout(() => {
      opsFlushTimer = null;
      void flushOpsIncidents();
    }, 5000);
    opsFlushTimer.unref();
  }
};

async function dispatchDigest() {
  if (inFlight || !isTelegramConfigured() || totalSinceLastAlert === 0) return;
  const now = Date.now();
  if (now - lastSentAt < env.securityAlertCooldownMs) return;

  const snapshotTotal = totalSinceLastAlert;
  const breakdown = Array.from(counters.entries())
    .filter(([, count]) => count > 0)
    .map(([key, count]) => `- <code>${key}</code>: <b>${count}</b>`)
    .join('\n');
  const paths = Array.from(samplePaths).slice(0, 5).map((p) => `<code>${escapeHtml(p)}</code>`).join(', ');

  counters.clear();
  samplePaths.clear();
  totalSinceLastAlert = 0;
  lastSentAt = now;
  inFlight = true;

    const text = [
      '<b>Morneven Security Digest (Aggregated)</b>',
      `Total blocked incidents: <b>${snapshotTotal}</b>`,
      breakdown || '- no breakdown available',
      paths ? `Sample routes: ${paths}` : '',
      `UTC timestamp: <code>${new Date(now).toISOString()}</code>`
    ]
    .filter(Boolean)
    .join('\n');

  const body: Record<string, unknown> = {
    chat_id: env.securityAlertTelegramChatId,
    text,
    parse_mode: 'HTML',
    disable_web_page_preview: true
  };
  if (env.securityAlertTelegramTopicId) {
    const threadId = Number(env.securityAlertTelegramTopicId);
    if (Number.isInteger(threadId) && threadId > 0) {
      body.message_thread_id = threadId;
    }
  }

  try {
    await fetch(`https://api.telegram.org/bot${env.securityAlertTelegramBotToken}/sendMessage`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(4000)
    });
  } catch {
    // Non-blocking: never fail or slow down request processing if Telegram is unreachable.
  } finally {
    inFlight = false;
  }
}

export const dispatchBreachAlert = (input: {
  sourceIp?: string;
  targetPath?: string;
  riskScore?: number;
  detail: string;
}) => {
  enqueueOpsSecurityIncident({
    category: 'breached',
    severity: 'critical',
    action: 'BREACHED',
    sourceIp: input.sourceIp,
    targetPath: input.targetPath,
    riskScore: input.riskScore ?? 95,
    detail: input.detail,
  });
  void flushOpsIncidents();

  if (!isTelegramConfigured()) return;

  const text = [
    '<b>Morneven Security BREACHED Alert</b>',
    `Target path: <code>${escapeHtml(input.targetPath ?? '/')}</code>`,
    `Source IP: <code>${escapeHtml(maskSourceIp(input.sourceIp))}</code>`,
    `Risk score: <b>${input.riskScore ?? 95}</b>`,
    `Detail: ${escapeHtml(input.detail)}`,
    `UTC timestamp: <code>${new Date().toISOString()}</code>`,
  ].join('\n');

  const body: Record<string, unknown> = {
    chat_id: env.securityAlertTelegramChatId,
    text,
    parse_mode: 'HTML',
    disable_web_page_preview: true,
  };
  if (env.securityAlertTelegramTopicId) {
    const threadId = Number(env.securityAlertTelegramTopicId);
    if (Number.isInteger(threadId) && threadId > 0) {
      body.message_thread_id = threadId;
    }
  }

  void fetch(`https://api.telegram.org/bot${env.securityAlertTelegramBotToken}/sendMessage`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(4000),
  }).catch(() => {});
};

export const recordSecurityAlertSignal = (
  category: AlertCategory,
  path?: string,
  urgent = false,
  meta?: { sourceIp?: string; riskScore?: number; detail?: string; action?: string }
) => {
  counters.set(category, (counters.get(category) ?? 0) + 1);
  totalSinceLastAlert += 1;
  if (path && samplePaths.size < 8) {
    samplePaths.add(path.slice(0, 80));
  }

  enqueueOpsSecurityIncident({
    category,
    severity: urgent || category === 'ip_ban' || category === 'high_risk' ? 'high' : 'medium',
    action: meta?.action ?? (category === 'ip_ban' ? 'IP_BANNED' : category === 'rate_limit' ? 'RATE_LIMITED' : 'BLOCKED'),
    sourceIp: meta?.sourceIp,
    targetPath: path,
    riskScore: meta?.riskScore ?? (urgent ? 80 : 50),
    detail: meta?.detail ?? `Detected ${category}`
  });

  if (!isTelegramConfigured()) return;

  const elapsed = Date.now() - lastSentAt;
  if ((urgent || totalSinceLastAlert >= ALERT_MIN_EVENTS) && elapsed >= env.securityAlertCooldownMs) {
    void dispatchDigest();
    return;
  }

  if (!flushTimer) {
    flushTimer = setTimeout(() => {
      flushTimer = null;
      if (totalSinceLastAlert > 0) {
        void dispatchDigest();
      }
    }, env.securityAlertCooldownMs);
    flushTimer.unref();
  }
};
