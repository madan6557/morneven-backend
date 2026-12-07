import { Router } from 'express';
import { randomUUID } from 'crypto';
import { Role } from '@prisma/client';
import { z } from 'zod';
import { auth, hasPl7MaintenanceAccess } from '../../middleware/auth.js';
import { uploadSingle } from '../../middleware/upload.js';
import { readFileWithMetadataFromStorage, saveFileToStorage } from '../../config/storage.js';
import { env } from '../../config/env.js';
import { fail, ok } from '../../utils/response.js';
import { isReadableObjectPath, normalizeObjectPath } from './object-path.js';
import { scanUploadBuffer } from '../../security/files/scanner.js';
import { recordSecurityEvent } from '../../security/audit/events.js';

export const filesRouter = Router();

const REGULAR_UPLOAD_FOLDERS = new Set(['uploads', 'chat']);
const ADMIN_ONLY_FOLDERS = new Set(['bot-manager', 'exports']);
const STAFF_UPLOAD_FOLDERS = new Set(['gallery', 'lore', 'projects', 'news', 'map']);

type DailyQuota = {
  dayKey: string;
  count: number;
  bytes: number;
};

const userUploadQuota = new Map<string, DailyQuota>();
let activeUploads = 0;

const todayKey = () => new Date().toISOString().slice(0, 10);

const checkAndReserveDailyQuota = (userId: string, incomingBytes: number): { allowed: boolean; reason?: string } => {
  const key = todayKey();
  const maxBytes = env.maxDailyUploadMb * 1024 * 1024;
  let quota = userUploadQuota.get(userId);
  if (!quota || quota.dayKey !== key) {
    if (userUploadQuota.size > 4000) userUploadQuota.clear();
    quota = { dayKey: key, count: 0, bytes: 0 };
  }
  if (quota.count + 1 > env.maxDailyUploadCount) {
    return { allowed: false, reason: `Daily upload count limit (${env.maxDailyUploadCount}) reached` };
  }
  if (quota.bytes + incomingBytes > maxBytes) {
    return { allowed: false, reason: `Daily upload volume limit (${env.maxDailyUploadMb} MB) reached` };
  }
  quota.count += 1;
  quota.bytes += incomingBytes;
  userUploadQuota.set(userId, quota);
  return { allowed: true };
};

const querySchema = z.object({
  folder: z
    .enum(['gallery', 'lore', 'projects', 'news', 'map', 'chat', 'bot-manager', 'exports', 'uploads'])
    .optional()
});

const objectQuerySchema = z.object({
  path: z.string().min(1).max(2048),
  download: z.string().optional()
});

const activeContentTypes = new Set([
  'image/svg+xml',
  'text/html',
  'application/xhtml+xml',
  'text/xml',
  'application/xml',
  'text/javascript',
  'application/javascript',
  'application/ecmascript',
  'text/css',
  'application/pdf'
]);

const shouldForceDownload = (contentType?: string) => {
  const type = (contentType ?? '').split(';')[0].trim().toLowerCase();
  return activeContentTypes.has(type);
};

const canUploadToFolder = (user: Express.Request['user'], folder: string): boolean => {
  if (!user || user.role === Role.guest) return false;
  if (hasPl7MaintenanceAccess(user)) return true;
  if (ADMIN_ONLY_FOLDERS.has(folder)) return false;
  if (STAFF_UPLOAD_FOLDERS.has(folder)) return user.level >= 6;
  return REGULAR_UPLOAD_FOLDERS.has(folder);
};

filesRouter.post('/upload', auth, (req, res) => {
  if (!req.user || req.user.role === Role.guest) {
    void recordSecurityEvent(req, {
      action: 'file.upload.blocked',
      severity: 'medium',
      decision: 'deny',
      resource: 'FileUpload',
      metadata: { reason: 'guest-upload-denied' }
    });
    return fail(res, 403, 'Authenticated member account is required to upload files', 'FORBIDDEN');
  }

  const parsedQuery = querySchema.safeParse(req.query);
  if (!parsedQuery.success) {
    return fail(res, 400, 'Validation failed', 'VALIDATION_ERROR', parsedQuery.error.flatten());
  }

  const folder = parsedQuery.data.folder ?? 'uploads';
  if (!canUploadToFolder(req.user, folder)) {
    void recordSecurityEvent(req, {
      action: 'file.upload.blocked',
      severity: 'high',
      decision: 'deny',
      resource: 'FileUpload',
      metadata: { folder, reason: 'folder-acl-denied' }
    });
    return fail(res, 403, `Upload to folder '${folder}' requires elevated permissions`, 'FORBIDDEN');
  }

  if (activeUploads >= env.maxConcurrentUploads) {
    return fail(res, 503, 'Upload service busy, please retry shortly', 'UPLOAD_BUSY');
  }

  // Extend request timeout ONLY for authenticated, ACL-approved upload stream
  req.setTimeout(10 * 60 * 1000);
  activeUploads += 1;

  uploadSingle(req, res, async (err) => {
    try {
      if (err) {
        return fail(res, 400, 'Upload failed', 'UPLOAD_ERROR', err.message);
      }

      if (!req.file) {
        return fail(res, 400, 'File is required', 'VALIDATION_ERROR');
      }

      const isElevated = hasPl7MaintenanceAccess(req.user!) || req.user!.level >= 6;
      if (!isElevated) {
        const regularMaxBytes = Math.min(env.maxUploadMb, 10) * 1024 * 1024;
        if (req.file.size > regularMaxBytes) {
          return fail(res, 413, `File exceeds standard account limit (${Math.min(env.maxUploadMb, 10)} MB)`, 'FILE_TOO_LARGE');
        }
        const quota = checkAndReserveDailyQuota(req.user!.id, req.file.size);
        if (!quota.allowed) {
          void recordSecurityEvent(req, {
            action: 'file.upload.blocked',
            severity: 'medium',
            decision: 'deny',
            resource: 'FileUpload',
            metadata: { reason: quota.reason }
          });
          return fail(res, 429, quota.reason ?? 'Daily upload quota exceeded', 'UPLOAD_QUOTA_EXCEEDED');
        }
      }

      const safeName = req.file.originalname.replace(/[^a-zA-Z0-9._-]/g, '_');
      if (!safeName || safeName === '.' || safeName === '..') {
        return fail(res, 400, 'Invalid file name', 'VALIDATION_ERROR');
      }
      const objectPath = `${folder}/${Date.now()}-${randomUUID()}-${safeName}`;
      const scan = await scanUploadBuffer({
        objectPath,
        buffer: req.file.buffer,
        mime: req.file.mimetype
      });

      if (scan.verdict === 'blocked' || scan.verdict === 'quarantined') {
        void recordSecurityEvent(req, {
          action: 'file.upload.blocked',
          severity: scan.verdict === 'quarantined' ? 'high' : 'medium',
          decision: 'deny',
          resource: 'FileUpload',
          metadata: {
            objectPath,
            verdict: scan.verdict,
            reason: scan.reason,
            mime: scan.mime,
            size: scan.size,
            sha256: scan.sha256
          }
        });
        return fail(res, 400, scan.reason ?? 'Upload blocked by security policy', 'FILE_BLOCKED');
      }

      const stored = await saveFileToStorage({
        objectPath,
        buffer: req.file.buffer,
        contentType: req.file.mimetype
      });

      return ok(res, {
        objectPath: stored.objectPath,
        provider: env.storageDriver,
        location: stored.location,
        contentType: req.file.mimetype,
        size: req.file.size,
        sha256: scan.sha256,
        scanVerdict: scan.verdict,
        url: stored.url
      });
    } catch (error) {
      return fail(res, 500, 'Storage upload failed', 'STORAGE_ERROR', (error as Error).message);
    } finally {
      activeUploads = Math.max(0, activeUploads - 1);
    }
  });
});

filesRouter.get('/object', auth, async (req, res) => {
  const parsedQuery = objectQuerySchema.safeParse(req.query);
  if (!parsedQuery.success) {
    return fail(res, 400, 'Validation failed', 'VALIDATION_ERROR', parsedQuery.error.flatten());
  }

  const objectPath = normalizeObjectPath(parsedQuery.data.path);
  if (!isReadableObjectPath(objectPath)) {
    return fail(res, 400, 'Invalid object path', 'VALIDATION_ERROR');
  }

  const topFolder = objectPath.split('/')[0] ?? '';
  if (ADMIN_ONLY_FOLDERS.has(topFolder) && (!req.user || !hasPl7MaintenanceAccess(req.user))) {
    return fail(res, 403, 'Access to restricted storage folder denied', 'FORBIDDEN');
  }

  try {
    const file = await readFileWithMetadataFromStorage(objectPath);
    const shouldDownload = /^(1|true)$/i.test(parsedQuery.data.download ?? '');
    const forceDownload = shouldForceDownload(file.contentType);
    const rawFilename = objectPath.split('/').pop() ?? 'file';
    const safeFilename = rawFilename.replace(/["\\\r\n]/g, '_');

    res.setHeader('Content-Type', forceDownload ? 'application/octet-stream' : file.contentType ?? 'application/octet-stream');
    res.setHeader('X-Content-Type-Options', 'nosniff');
    res.setHeader('X-Frame-Options', 'DENY');
    res.setHeader('Content-Security-Policy', "sandbox; default-src 'none'; script-src 'none'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'");
    if (typeof file.contentLength === 'number' && Number.isFinite(file.contentLength)) {
      res.setHeader('Content-Length', String(file.contentLength));
    }
    if (file.etag) {
      res.setHeader('ETag', file.etag);
    }
    if (file.lastModified) {
      res.setHeader('Last-Modified', file.lastModified.toUTCString());
    }
    res.setHeader('Cache-Control', 'private, max-age=3600, stale-while-revalidate=86400');
    if (shouldDownload || forceDownload) {
      res.setHeader('Content-Disposition', `attachment; filename="${safeFilename}"`);
    }

    return res.status(200).send(file.buffer);
  } catch (error) {
    const message = (error as Error).message;
    if (/NoSuchKey|not found|ENOENT/i.test(message)) {
      return fail(res, 404, 'File not found', 'NOT_FOUND');
    }
    return fail(res, 500, 'Storage read failed', 'STORAGE_ERROR', message);
  }
});
