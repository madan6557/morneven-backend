import { PrismaClient } from '@prisma/client';

function buildPooledDatabaseUrl(rawUrl: string | undefined): string | undefined {
  if (!rawUrl) return undefined;
  try {
    const parsed = new URL(rawUrl);
    if (parsed.protocol !== 'postgresql:' && parsed.protocol !== 'postgres:') {
      return rawUrl;
    }
    if (!parsed.searchParams.has('connection_limit')) {
      const limit = Number(process.env.PRISMA_CONNECTION_LIMIT || 8);
      parsed.searchParams.set('connection_limit', String(Number.isFinite(limit) && limit > 0 ? Math.floor(limit) : 8));
    }
    if (!parsed.searchParams.has('pool_timeout')) {
      parsed.searchParams.set('pool_timeout', '15');
    }
    return parsed.toString();
  } catch {
    return rawUrl;
  }
}

const pooledUrl = buildPooledDatabaseUrl(process.env.DATABASE_URL);

export const prisma = new PrismaClient(
  pooledUrl ? { datasources: { db: { url: pooledUrl } } } : undefined
);

let resetting: Promise<void> | undefined;

/**
 * Prisma only tests a pooled connection after it has been idle for a while, so
 * under steady traffic a connection closed by the server is reused, and fails,
 * indefinitely. Dropping the pool makes the next query connect again.
 */
export const resetDatabasePool = () => {
  resetting ??= prisma.$disconnect().catch(() => undefined).finally(() => { resetting = undefined; });
  return resetting;
};
