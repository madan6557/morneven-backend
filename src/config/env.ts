import dotenv from 'dotenv';
import { z } from 'zod';

dotenv.config();

const boolFlag = (defaultValue: boolean) =>
  z.preprocess((value) => {
    if (value === undefined || value === null || value === '') return defaultValue;
    if (typeof value === 'boolean') return value;
    if (typeof value === 'string') {
      const normalized = value.trim().toLowerCase();
      if (['1', 'true', 'yes', 'on'].includes(normalized)) return true;
      if (['0', 'false', 'no', 'off'].includes(normalized)) return false;
    }
    return value;
  }, z.boolean());

const schema = z.object({
  WORLDPULSE_URL: z.string().url().refine(value=>/^https?:$/.test(new URL(value).protocol)).optional(),
  WORLDPULSE_READ_KEY: z.string().trim().min(1).optional(),
  WORLDPULSE_ADMIN_KEY: z.string().trim().min(1).optional(),
  WORLDPULSE_SYNC_ENABLED: boolFlag(true),
  PORT: z.coerce.number().int().positive().default(3000),
  HOST: z.string().trim().min(1).default('::'),
  NODE_ENV: z.enum(['development', 'test', 'production']).default('development'),
  DATABASE_URL: z.string().min(1),
  JWT_ACCESS_SECRET: z.string().min(16),
  JWT_REFRESH_SECRET: z.string().min(16),
  CORS_ORIGIN: z.string().default('http://localhost:3000'),
  RATE_LIMIT_WINDOW_MS: z.coerce.number().int().positive().default(900000),
  RATE_LIMIT_MAX: z.coerce.number().int().positive().default(200),
  MIGRATION_RATE_LIMIT_WINDOW_MS: z.coerce.number().int().positive().default(900000),
  MIGRATION_RATE_LIMIT_MAX: z.coerce.number().int().positive().default(5000),
  AUTH_RATE_LIMIT_WINDOW_MS: z.coerce.number().int().positive().default(900000),
  AUTH_RATE_LIMIT_MAX: z.coerce.number().int().positive().default(10),
  SECURITY_LEVEL: z.coerce.number().int().min(0).max(5).default(5),
  SECURITY_BLOCK_TTL_MS: z.coerce.number().int().positive().default(900000),
  SECURITY_RETENTION_DAYS: z.coerce.number().int().positive().default(90),
  SECURITY_HASH_PEPPER: z.string().min(16).optional(),
  WARD_ORIGIN: z.string().url().default('https://ward.morneven.com').transform((value) => new URL(value).origin),
  TRUST_CLOUDFLARE_PROXY: z.string().optional(),
  TRUST_PROXY_HOPS: z.coerce.number().int().min(0).max(10).default(2),
  TURNSTILE_SECRET_KEY: z.string().trim().optional(),
  SECURITY_ALERT_TELEGRAM_BOT_TOKEN: z.string().trim().optional(),
  SECURITY_ALERT_TELEGRAM_CHAT_ID: z.string().trim().optional(),
  SECURITY_ALERT_TELEGRAM_TOPIC_ID: z.string().trim().optional(),
  SECURITY_ALERT_COOLDOWN_MS: z.coerce.number().int().positive().default(60000),
  MORNEVEN_OPS_INGEST_URL: z.preprocess((value) => {
    if (typeof value === 'string' && !value.trim()) return undefined;
    return value;
  }, z.string().url().optional()),
  MORNEVEN_OPS_INGEST_SECRET: z.string().trim().optional(),
  EXPOSE_VERSION_PUBLIC: z.string().optional(),
  MAX_DAILY_UPLOAD_COUNT: z.coerce.number().int().positive().default(25),
  MAX_DAILY_UPLOAD_MB: z.coerce.number().int().positive().default(50),
  MAX_CONCURRENT_UPLOADS: z.coerce.number().int().positive().default(4),
  MAX_CONCURRENT_BCRYPT: z.coerce.number().int().positive().default(4),
  WS_MAX_CONNECTIONS_PER_IP: z.coerce.number().int().positive().default(5),
  WS_MAX_CONNECTIONS_TOTAL: z.coerce.number().int().positive().default(300),
  FILE_SCAN_PROVIDER: z.enum(['none', 'mock']).default('none'),
  AUTH_COOKIE_ENABLED: boolFlag(false),
  AUTH_COOKIE_DOMAIN: z.string().optional(),
  MAX_UPLOAD_MB: z.coerce.number().int().positive().default(20),
  STORAGE_DRIVER: z.enum(['local', 'gcs', 's3']).default('local'),
  LOCAL_STORAGE_PATH: z.string().default('storage'),
  LOCAL_STORAGE_BASE_PATH: z.string().default('/storage'),
  GCS_BUCKET_NAME: z.string().optional(),
  GCS_PROJECT_ID: z.string().optional(),
  S3_BUCKET_NAME: z.string().optional(),
  S3_REGION: z.string().optional(),
  S3_ENDPOINT: z.preprocess((value) => {
    if (typeof value === 'string' && !value.trim()) return undefined;
    return value;
  }, z.string().url().optional()),
  S3_ACCESS_KEY_ID: z.string().optional(),
  S3_SECRET_ACCESS_KEY: z.string().optional(),
  S3_FORCE_PATH_STYLE: boolFlag(false),
  ARCHIVE_S3_BUCKET_NAME: z.string().optional(),
  ARCHIVE_S3_REGION: z.string().optional(),
  ARCHIVE_S3_ENDPOINT: z.preprocess((value) => {
    if (typeof value === 'string' && !value.trim()) return undefined;
    return value;
  }, z.string().url().optional()),
  ARCHIVE_S3_ACCESS_KEY_ID: z.string().optional(),
  ARCHIVE_S3_SECRET_ACCESS_KEY: z.string().optional(),
  ARCHIVE_S3_FORCE_PATH_STYLE: boolFlag(false),
  GDRIVE_WORKSPACE_ROOT_URL: z.string().optional(),
  GDRIVE_WORKSPACE_ROOT_ID: z.string().optional(),
  GDRIVE_PROJECTS_FOLDER_ID: z.string().optional(),
  GDRIVE_SERVICE_ACCOUNT_JSON: z.string().optional(),
  MIGRATION_KEY: z.string().min(16).optional(),
  EXTRACTION_KEY: z.string().min(16).optional(),
  BOT_MANAGER_KEY: z.string().min(16).optional(),
  BOT_MANAGER_ENCRYPTION_KEY: z.string().min(32).optional(),
  BOT_MANAGER_SYNC_TOKEN: z.string().min(16).optional(),
  MORNEVEN_LEGACY_BOT_RUNTIME_ENABLED: boolFlag(true),
  ZEROCLAW_INTERNAL_BASE_URL: z.preprocess((value) => {
    if (typeof value !== 'string') return value;
    const trimmed = value.trim();
    if (!trimmed) return undefined;
    return /^https?:\/\//i.test(trimmed) ? trimmed : `http://${trimmed}`;
  }, z.string().url().optional()),
  ZEROCLAW_MORNEVEN_RELOAD_TOKEN: z.string().min(16).optional()
});

const parseCorsOrigins = (value: string) =>
  value
    .split(',')
    .map((origin) => origin.trim())
    .filter((origin) => origin.length > 0);

const parseOptionalBool = (raw: string | undefined, fallback: boolean) => {
  if (!raw || !raw.trim()) return fallback;
  const n = raw.trim().toLowerCase();
  if (['1', 'true', 'yes', 'on'].includes(n)) return true;
  if (['0', 'false', 'no', 'off'].includes(n)) return false;
  return fallback;
};

// Inactive provider placeholders must not prevent a local-storage boot.
const parsed = schema.safeParse({
  ...process.env,
  S3_ENDPOINT: process.env.STORAGE_DRIVER === 's3' ? process.env.S3_ENDPOINT : undefined
});
if (!parsed.success) {
  console.error('Invalid environment variables', parsed.error.flatten().fieldErrors);
  process.exit(1);
}

const isProd = parsed.data.NODE_ENV === 'production';

export const env = {
  worldPulseUrl: parsed.data.WORLDPULSE_URL,
  worldPulseKey: parsed.data.WORLDPULSE_READ_KEY,
  worldPulseAdminKey: parsed.data.WORLDPULSE_ADMIN_KEY,
  worldPulseSyncEnabled: parsed.data.WORLDPULSE_SYNC_ENABLED,
  port: parsed.data.PORT,
  host: parsed.data.HOST,
  nodeEnv: parsed.data.NODE_ENV,
  databaseUrl: parsed.data.DATABASE_URL,
  jwtAccessSecret: parsed.data.JWT_ACCESS_SECRET,
  jwtRefreshSecret: parsed.data.JWT_REFRESH_SECRET,
  corsOrigins: parseCorsOrigins(parsed.data.CORS_ORIGIN),
  rateLimitWindowMs: parsed.data.RATE_LIMIT_WINDOW_MS,
  rateLimitMax: parsed.data.RATE_LIMIT_MAX,
  migrationRateLimitWindowMs: parsed.data.MIGRATION_RATE_LIMIT_WINDOW_MS,
  migrationRateLimitMax: parsed.data.MIGRATION_RATE_LIMIT_MAX,
  authRateLimitWindowMs: parsed.data.AUTH_RATE_LIMIT_WINDOW_MS,
  authRateLimitMax: parsed.data.AUTH_RATE_LIMIT_MAX,
  securityLevel: parsed.data.SECURITY_LEVEL,
  securityBlockTtlMs: parsed.data.SECURITY_BLOCK_TTL_MS,
  securityRetentionDays: parsed.data.SECURITY_RETENTION_DAYS,
  securityHashPepper: parsed.data.SECURITY_HASH_PEPPER ?? parsed.data.JWT_ACCESS_SECRET,
  wardOrigin: parsed.data.WARD_ORIGIN,
  trustCloudflareProxy: parseOptionalBool(parsed.data.TRUST_CLOUDFLARE_PROXY, isProd),
  trustProxyHops: parsed.data.TRUST_PROXY_HOPS,
  turnstileSecretKey: parsed.data.TURNSTILE_SECRET_KEY || undefined,
  securityAlertTelegramBotToken: parsed.data.SECURITY_ALERT_TELEGRAM_BOT_TOKEN || undefined,
  securityAlertTelegramChatId: parsed.data.SECURITY_ALERT_TELEGRAM_CHAT_ID || undefined,
  securityAlertTelegramTopicId: parsed.data.SECURITY_ALERT_TELEGRAM_TOPIC_ID || undefined,
  securityAlertCooldownMs: parsed.data.SECURITY_ALERT_COOLDOWN_MS,
  mornevenOpsIngestUrl: parsed.data.MORNEVEN_OPS_INGEST_URL || undefined,
  mornevenOpsIngestSecret: parsed.data.MORNEVEN_OPS_INGEST_SECRET || undefined,
  exposeVersionPublic: parseOptionalBool(parsed.data.EXPOSE_VERSION_PUBLIC, !isProd),
  maxDailyUploadCount: parsed.data.MAX_DAILY_UPLOAD_COUNT,
  maxDailyUploadMb: parsed.data.MAX_DAILY_UPLOAD_MB,
  maxConcurrentUploads: parsed.data.MAX_CONCURRENT_UPLOADS,
  maxConcurrentBcrypt: parsed.data.MAX_CONCURRENT_BCRYPT,
  wsMaxConnectionsPerIp: parsed.data.WS_MAX_CONNECTIONS_PER_IP,
  wsMaxConnectionsTotal: parsed.data.WS_MAX_CONNECTIONS_TOTAL,
  fileScanProvider: parsed.data.FILE_SCAN_PROVIDER,
  authCookieEnabled: parsed.data.AUTH_COOKIE_ENABLED,
  authCookieDomain: parsed.data.AUTH_COOKIE_DOMAIN,
  maxUploadMb: parsed.data.MAX_UPLOAD_MB,
  storageDriver: parsed.data.STORAGE_DRIVER,
  localStoragePath: parsed.data.LOCAL_STORAGE_PATH,
  localStorageBasePath: parsed.data.LOCAL_STORAGE_BASE_PATH,
  gcsBucketName: parsed.data.GCS_BUCKET_NAME,
  gcsProjectId: parsed.data.GCS_PROJECT_ID,
  s3BucketName: parsed.data.S3_BUCKET_NAME,
  s3Region: parsed.data.S3_REGION,
  s3Endpoint: parsed.data.S3_ENDPOINT,
  s3AccessKeyId: parsed.data.S3_ACCESS_KEY_ID,
  s3SecretAccessKey: parsed.data.S3_SECRET_ACCESS_KEY,
  s3ForcePathStyle: parsed.data.S3_FORCE_PATH_STYLE,
  archiveS3BucketName: parsed.data.ARCHIVE_S3_BUCKET_NAME,
  archiveS3Region: parsed.data.ARCHIVE_S3_REGION,
  archiveS3Endpoint: parsed.data.ARCHIVE_S3_ENDPOINT,
  archiveS3AccessKeyId: parsed.data.ARCHIVE_S3_ACCESS_KEY_ID,
  archiveS3SecretAccessKey: parsed.data.ARCHIVE_S3_SECRET_ACCESS_KEY,
  archiveS3ForcePathStyle: parsed.data.ARCHIVE_S3_FORCE_PATH_STYLE,
  gdriveWorkspaceRootUrl: parsed.data.GDRIVE_WORKSPACE_ROOT_URL?.trim() || undefined,
  gdriveWorkspaceRootId: parsed.data.GDRIVE_WORKSPACE_ROOT_ID?.trim() || undefined,
  gdriveProjectsFolderId: parsed.data.GDRIVE_PROJECTS_FOLDER_ID?.trim() || undefined,
  gdriveServiceAccountJson: parsed.data.GDRIVE_SERVICE_ACCOUNT_JSON?.trim() || undefined,
  migrationKey: parsed.data.MIGRATION_KEY,
  extractionKey: parsed.data.EXTRACTION_KEY,
  botManagerKey: parsed.data.BOT_MANAGER_KEY,
  botManagerEncryptionKey: parsed.data.BOT_MANAGER_ENCRYPTION_KEY,
  botManagerSyncToken: parsed.data.BOT_MANAGER_SYNC_TOKEN,
  mornevenLegacyBotRuntimeEnabled: parsed.data.MORNEVEN_LEGACY_BOT_RUNTIME_ENABLED,
  zeroClawInternalBaseUrl: parsed.data.ZEROCLAW_INTERNAL_BASE_URL,
  zeroClawMornevenReloadToken: parsed.data.ZEROCLAW_MORNEVEN_RELOAD_TOKEN
};
