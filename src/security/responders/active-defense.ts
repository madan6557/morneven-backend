import { prisma } from '../../config/prisma.js';
import { env } from '../../config/env.js';
import { securityFeatures } from '../config.js';
import { SecurityContext, hashSecurityValue } from '../context.js';
import { recordSecurityAlertSignal } from '../alerts/telegram.js';

export type BlockSubjectType = 'ip' | 'user' | 'session' | 'custom';

export type ActiveBlockView = {
  id: string;
  subjectType: BlockSubjectType;
  subjectHash: string;
  reason: string;
  severity: string;
  expiresAt: Date;
};

type StrikeState = {
  count: number;
  resetAt: number;
};

const MAX_CACHE_ENTRIES = 5000;
const DB_SYNC_INTERVAL_MS = 30_000;
const STRIKE_WINDOW_MS = 10 * 60 * 1000;
const STRIKE_BAN_THRESHOLD = 5;

// Zero-DB hot path caches bounded in RAM
const activeBlockCache = new Map<string, ActiveBlockView>();
const strikeTracker = new Map<string, StrikeState>();
let lastDbSyncAt = 0;
let dbSyncInFlight = false;

const cacheKey = (subjectType: BlockSubjectType, subjectHash: string) => `${subjectType}:${subjectHash}`;

const evictOldestIfNeeded = <K, V>(map: Map<K, V>, max: number) => {
  while (map.size >= max) {
    const firstKey = map.keys().next().value;
    if (firstKey === undefined) break;
    map.delete(firstKey);
  }
};

export const syncActiveBlocksFromDb = async (force = false) => {
  if (!securityFeatures.activeDefense) return true;
  if (dbSyncInFlight) return false;
  const now = Date.now();
  if (!force && now - lastDbSyncAt < DB_SYNC_INTERVAL_MS) return true;

  dbSyncInFlight = true;
  lastDbSyncAt = now;
  try {
    const rows = await prisma.securityBlock.findMany({
      where: {
        revokedAt: null,
        expiresAt: { gt: new Date(now) }
      },
      orderBy: { createdAt: 'desc' },
      take: 1000
    });
    for (const row of rows) {
      const key = cacheKey(row.subjectType as BlockSubjectType, row.subjectHash);
      activeBlockCache.set(key, {
        id: row.id,
        subjectType: row.subjectType as BlockSubjectType,
        subjectHash: row.subjectHash,
        reason: row.reason,
        severity: row.severity,
        expiresAt: row.expiresAt
      });
    }
    // Prune expired entries
    for (const [k, v] of activeBlockCache.entries()) {
      if (v.expiresAt.getTime() <= now) {
        activeBlockCache.delete(k);
      }
    }
    return true;
  } catch {
    // Keep serving from existing in-memory cache if DB is briefly busy.
    return false;
  } finally {
    dbSyncInFlight = false;
  }
};

/**
 * Pure O(1) RAM lookup on request hot path (0 PostgreSQL queries per request).
 * Periodically hydrates DB-created admin blocks in the background every 30s.
 */
export const findActiveBlockInMemory = (
  subjectType: BlockSubjectType,
  subjectHash?: string
): ActiveBlockView | null => {
  if (!securityFeatures.activeDefense || !subjectHash) return null;

  if (Date.now() - lastDbSyncAt >= DB_SYNC_INTERVAL_MS) {
    void syncActiveBlocksFromDb(false);
  }

  const key = cacheKey(subjectType, subjectHash);
  const entry = activeBlockCache.get(key);
  if (!entry) return null;
  if (entry.expiresAt.getTime() <= Date.now()) {
    activeBlockCache.delete(key);
    return null;
  }
  // Refresh LRU order
  activeBlockCache.delete(key);
  activeBlockCache.set(key, entry);
  return entry;
};

export const findActiveBlock = async (subjectType: BlockSubjectType, subjectHash?: string) => {
  return findActiveBlockInMemory(subjectType, subjectHash);
};

export const findActiveRequestBlock = (ctx: SecurityContext) => findActiveBlockInMemory('ip', ctx.ipHash);

export const banSubjectInMemory = (input: {
  subjectType: BlockSubjectType;
  subjectHash: string;
  reason: string;
  severity?: string;
  ttlMs?: number;
}) => {
  if (!securityFeatures.activeDefense || !input.subjectHash) return null;
  const ttlMs = input.ttlMs ?? env.securityBlockTtlMs;
  const expiresAt = new Date(Date.now() + ttlMs);
  const key = cacheKey(input.subjectType, input.subjectHash);
  evictOldestIfNeeded(activeBlockCache, MAX_CACHE_ENTRIES);
  const entry: ActiveBlockView = {
    id: `mem-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    subjectType: input.subjectType,
    subjectHash: input.subjectHash,
    reason: input.reason,
    severity: input.severity ?? 'high',
    expiresAt
  };
  activeBlockCache.set(key, entry);
  recordSecurityAlertSignal('ip_ban', input.reason, true);
  return entry;
};

export const recordInMemoryStrike = (
  ipHash: string | undefined,
  reason: string,
  weight = 1
): boolean => {
  if (!securityFeatures.activeDefense || !ipHash) return false;
  const now = Date.now();
  const existing = strikeTracker.get(ipHash);
  let nextCount = weight;
  if (existing && existing.resetAt > now) {
    nextCount = existing.count + weight;
  }
  evictOldestIfNeeded(strikeTracker, MAX_CACHE_ENTRIES);
  strikeTracker.set(ipHash, { count: nextCount, resetAt: now + STRIKE_WINDOW_MS });

  if (nextCount >= STRIKE_BAN_THRESHOLD) {
    strikeTracker.delete(ipHash);
    banSubjectInMemory({
      subjectType: 'ip',
      subjectHash: ipHash,
      reason: `Auto-ban (${nextCount} strikes): ${reason}`,
      severity: 'high'
    });
    return true;
  }
  return false;
};

export const createSecurityBlock = async (input: {
  subjectType: BlockSubjectType;
  subjectValue?: string;
  subjectHash?: string;
  reason: string;
  severity?: string;
  ttlMs?: number;
  createdBy?: string;
}) => {
  if (!securityFeatures.activeDefense) return null;
  const subjectHash = input.subjectHash ?? hashSecurityValue(input.subjectValue);
  if (!subjectHash) return null;

  const expiresAt = new Date(Date.now() + (input.ttlMs ?? env.securityBlockTtlMs));
  const memEntry = banSubjectInMemory({
    subjectType: input.subjectType,
    subjectHash,
    reason: input.reason,
    severity: input.severity ?? 'medium',
    ttlMs: input.ttlMs
  });

  try {
    const persisted = await prisma.securityBlock.create({
      data: {
        subjectType: input.subjectType,
        subjectHash,
        reason: input.reason,
        severity: input.severity ?? 'medium',
        expiresAt,
        createdBy: input.createdBy
      }
    });
    activeBlockCache.set(cacheKey(input.subjectType, subjectHash), {
      id: persisted.id,
      subjectType: input.subjectType,
      subjectHash,
      reason: persisted.reason,
      severity: persisted.severity,
      expiresAt: persisted.expiresAt
    });
    return persisted;
  } catch {
    return memEntry;
  }
};

export const revokeSecurityBlock = async (id: string, revokeReason: string) => {
  for (const [k, v] of activeBlockCache.entries()) {
    if (v.id === id) {
      activeBlockCache.delete(k);
    }
  }
  const updated = await prisma.securityBlock.update({
    where: { id },
    data: {
      revokedAt: new Date(),
      revokeReason
    }
  });
  activeBlockCache.delete(cacheKey(updated.subjectType as BlockSubjectType, updated.subjectHash));
  return updated;
};

export const getInMemoryBlockStats = () => ({
  activeBlocksInRam: activeBlockCache.size,
  trackedStrikeIps: strikeTracker.size
});
