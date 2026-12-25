import { Prisma, PrismaClient } from '@prisma/client';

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

const isClosedConnection = (error: unknown) =>
  error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P1017';

/**
 * Prisma only tests a pooled connection after it has been idle for a while, so
 * under steady traffic a connection closed by the server is reused, and fails,
 * indefinitely. The first such failure moves new queries to a fresh client.
 * The old one is closed later: disconnecting a client while queries are running
 * can leave its engine unusable for good.
 */
const createClient = (): PrismaClient => {
  const base = new PrismaClient(pooledUrl ? { datasources: { db: { url: pooledUrl } } } : undefined);
  const client = base.$extends({
    query: {
      async $allOperations({ args, query }) {
        try {
          return await query(args);
        } catch (error) {
          if (client === current && isClosedConnection(error)) {
            current = createClient();
            setTimeout(() => void base.$disconnect().catch(() => undefined), 30_000).unref();
          }
          throw error;
        }
      }
    }
  }) as unknown as PrismaClient;
  return client;
};

let current = createClient();

export const prisma = new Proxy({} as PrismaClient, {
  get(_target, property) {
    const value = Reflect.get(current, property);
    return typeof value === 'function' ? value.bind(current) : value;
  }
});
