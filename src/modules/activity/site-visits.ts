import { prisma } from '../../config/prisma.js';
import { AuthUser } from '../../types/auth.js';
import { isDatabaseUnavailable } from '../../utils/database-error.js';

const SITE_VISIT_BUCKET_MS = 6 * 60 * 60 * 1000;

export const floorSiteVisitBucket = (date: Date) =>
  new Date(Math.floor(date.getTime() / SITE_VISIT_BUCKET_MS) * SITE_VISIT_BUCKET_MS);

type PendingVisit = { userId: string; visitorKey: string; bucketStart: Date; hits: number; lastSeenAt: Date };

const FLUSH_INTERVAL_MS = 2000;
const MAX_PENDING = 5000;
const pending = new Map<string, PendingVisit>();
let flushTimer: NodeJS.Timeout | undefined;
let flushing: Promise<void> | undefined;

/** Counts a visit in memory. Totals reach the database every two seconds. */
export const recordSiteVisit = (user?: AuthUser) => {
  if (!user || user.id === 'guest') return;

  const now = new Date();
  const bucketStart = floorSiteVisitBucket(now);
  const visitorKey = user.sessionId ? `session:${user.sessionId}` : `user:${user.id}`;
  add({ userId: user.id, visitorKey, bucketStart, hits: 1, lastSeenAt: now });
  schedule();
};

const add = (visit: PendingVisit) => {
  const key = `${visit.visitorKey}|${visit.bucketStart.getTime()}`;
  const current = pending.get(key);
  if (current) {
    current.hits += visit.hits;
    if (visit.lastSeenAt > current.lastSeenAt) current.lastSeenAt = visit.lastSeenAt;
  } else if (pending.size < MAX_PENDING) {
    pending.set(key, visit);
  }
};

const schedule = () => {
  if (flushTimer) return;
  flushTimer = setTimeout(() => {
    flushTimer = undefined;
    void flushSiteVisits();
  }, FLUSH_INTERVAL_MS);
  flushTimer.unref();
};

export const flushSiteVisits = async (): Promise<void> => {
  while (flushing) await flushing;
  if (pending.size === 0) return;
  const batch = [...pending.values()];
  pending.clear();
  flushing = write(batch).finally(() => { flushing = undefined; });
  await flushing;
};

const write = async (batch: PendingVisit[]) => {
  for (const visit of batch) {
    const { userId, visitorKey, bucketStart, hits, lastSeenAt } = visit;
    try {
      await prisma.siteVisitEvent.upsert({
        where: { visitorKey_bucketStart: { visitorKey, bucketStart } },
        update: { hits: { increment: hits }, lastSeenAt },
        create: { userId, visitorKey, bucketStart, hits, lastSeenAt }
      });
    } catch (error) {
      if (!isDatabaseUnavailable(error)) continue; // For example, the account was deleted meanwhile.
      add(visit);
      schedule();
    }
  }
};
