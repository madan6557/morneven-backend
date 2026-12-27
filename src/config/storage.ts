import type { S3Client } from '@aws-sdk/client-s3';
import type { Storage } from '@google-cloud/storage';
import { Agent } from 'node:https';
import { mkdir, readdir, rm, stat, writeFile } from 'fs/promises';
import { webcrypto } from 'node:crypto';
import path from 'path';
import { Readable } from 'stream';
import { env } from './env.js';

if (!globalThis.crypto) {
  Object.defineProperty(globalThis, 'crypto', {
    value: webcrypto,
    configurable: true
  });
}

let storageClient: Storage | null = null;
let s3Client: S3Client | null = null;
let archiveS3Client: S3Client | null = null;

const ARCHIVE_OBJECT_PREFIXES = [
  'backups/',
  'bot-manager/backups/',
  'exports/',
  'migrations/',
  'tmp/'
] as const;

const BOT_WORKSPACE_PREFIX = 'bot-manager/workspace/';

export type StorageTarget = 'local' | 'gcs' | 's3' | 'archive-s3';

export const isArchiveObjectPath = (objectPath: string): boolean => {
  const normalized = objectPath.trim().toLowerCase().replace(/^\/+/, '');
  return ARCHIVE_OBJECT_PREFIXES.some((prefix) => normalized.startsWith(prefix));
};

export const isBotWorkspaceObjectPath = (objectPath: string): boolean => {
  const normalized = objectPath.trim().toLowerCase().replace(/^\/+/, '');
  return normalized.startsWith(BOT_WORKSPACE_PREFIX);
};

export const hasArchiveS3Config = (): boolean =>
  Boolean(env.archiveS3BucketName && env.archiveS3AccessKeyId && env.archiveS3SecretAccessKey);

export const resolveStorageTarget = (objectPath: string): StorageTarget => {
  if (isArchiveObjectPath(objectPath) && hasArchiveS3Config()) {
    return 'archive-s3';
  }
  if (isBotWorkspaceObjectPath(objectPath)) {
    return 'local';
  }
  return env.storageDriver;
};

// HIVE containers reach the internet only through HTTPS_PROXY, which the SDK's own agent ignores.
// The proxy allows 32 connections for the whole environment, so leave room for the others.
const s3RequestHandler = () => ({
  httpsAgent: new Agent({ keepAlive: true, maxSockets: 16, proxyEnv: process.env })
});

// The home server uses local files. Load cloud SDKs only on the selected driver's first I/O.
const getS3 = async (target: 's3' | 'archive-s3' = 's3') => {
  const sdk = await import('@aws-sdk/client-s3');
  if (target === 'archive-s3') {
    if (!archiveS3Client) {
      archiveS3Client = new sdk.S3Client({
        region: env.archiveS3Region ?? 'auto',
        endpoint: env.archiveS3Endpoint,
        forcePathStyle: env.archiveS3ForcePathStyle,
        requestHandler: s3RequestHandler(),
        credentials:
          env.archiveS3AccessKeyId && env.archiveS3SecretAccessKey
            ? { accessKeyId: env.archiveS3AccessKeyId, secretAccessKey: env.archiveS3SecretAccessKey }
            : undefined
      });
    }
    return { client: archiveS3Client, sdk };
  }
  if (!s3Client) {
    s3Client = new sdk.S3Client({
      region: env.s3Region ?? 'auto',
      endpoint: env.s3Endpoint,
      forcePathStyle: env.s3ForcePathStyle,
      requestHandler: s3RequestHandler(),
      credentials:
        env.s3AccessKeyId && env.s3SecretAccessKey
          ? { accessKeyId: env.s3AccessKeyId, secretAccessKey: env.s3SecretAccessKey }
          : undefined
    });
  }
  return { client: s3Client, sdk };
};

type SaveFileInput = {
  objectPath: string;
  buffer: Buffer;
  contentType: string;
};

type SaveFileResult = {
  objectPath: string;
  location: string;
  url: string;
};

export type ReadFileFromStorageResult = {
  buffer: Buffer;
  contentType?: string;
  contentLength?: number;
  etag?: string;
  lastModified?: Date;
};

export type ReadStreamFromStorageResult = {
  stream: Readable;
  contentType?: string;
  contentLength?: number;
};

export type StorageObjectEntry = {
  objectPath: string;
  size?: number;
  lastModified?: Date;
};

const getStorageBucket = async () => {
  if (!env.gcsBucketName) {
    throw new Error('GCS_BUCKET_NAME is required when STORAGE_DRIVER=gcs');
  }
  if (!storageClient) {
    const { Storage } = await import('@google-cloud/storage');
    storageClient ??= new Storage({ projectId: env.gcsProjectId || undefined });
  }
  return storageClient.bucket(env.gcsBucketName);
};

const getS3BucketName = (target: 's3' | 'archive-s3' = 's3') => {
  if (target === 'archive-s3') {
    if (!env.archiveS3BucketName) {
      throw new Error('ARCHIVE_S3_BUCKET_NAME is required when routing archive objects to S3');
    }
    return env.archiveS3BucketName;
  }
  if (!env.s3BucketName) {
    throw new Error('S3_BUCKET_NAME is required when STORAGE_DRIVER=s3');
  }
  return env.s3BucketName;
};

const buildStorageReference = (objectPath: string) =>
  `${env.localStorageBasePath.replace(/\/+$/, '')}/${objectPath}`;

const validateStorageObjectPath = (objectPath: string) => {
  if (
    !objectPath ||
    objectPath.length > 2048 ||
    objectPath.startsWith('/') ||
    objectPath.includes('\\') ||
    /[\u0000-\u001f\u007f]/.test(objectPath)
  ) {
    throw new Error('Invalid storage object path');
  }
  const segments = objectPath.split('/');
  if (segments.some((segment) => !segment || segment === '.' || segment === '..')) {
    throw new Error('Invalid storage object path');
  }
  return objectPath;
};

const localStorageFilePath = (objectPath: string) => {
  const safeObjectPath = validateStorageObjectPath(objectPath);
  const root = path.resolve(env.localStoragePath);
  const target = path.resolve(root, ...safeObjectPath.split('/'));
  if (target !== root && !target.startsWith(`${root}${path.sep}`)) {
    throw new Error('Storage object path is outside the configured root');
  }
  return target;
};

export const saveFileToStorage = async (input: SaveFileInput): Promise<SaveFileResult> => {
  validateStorageObjectPath(input.objectPath);
  const target = resolveStorageTarget(input.objectPath);
  if (target === 'local') {
    const fullPath = localStorageFilePath(input.objectPath);
    await mkdir(path.dirname(fullPath), { recursive: true });
    await writeFile(fullPath, input.buffer);

    return {
      objectPath: input.objectPath,
      location: env.localStoragePath,
      url: buildStorageReference(input.objectPath)
    };
  }

  if (target === 's3' || target === 'archive-s3') {
    const bucketName = getS3BucketName(target);
    const { client, sdk } = await getS3(target);
    await client.send(
      new sdk.PutObjectCommand({
        Bucket: bucketName,
        Key: input.objectPath,
        Body: input.buffer,
        ContentType: input.contentType
      })
    );

    return {
      objectPath: input.objectPath,
      location: bucketName,
      url: buildStorageReference(input.objectPath)
    };
  }

  const bucket = await getStorageBucket();
  const file = bucket.file(input.objectPath);
  await file.save(input.buffer, {
    metadata: { contentType: input.contentType },
    resumable: false,
    validation: 'crc32c'
  });

  return {
    objectPath: input.objectPath,
    location: bucket.name,
    url: buildStorageReference(input.objectPath)
  };
};

const streamToBuffer = async (stream: Readable): Promise<Buffer> => {
  const chunks: Buffer[] = [];
  for await (const chunk of stream) {
    chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
  }
  return Buffer.concat(chunks);
};

export const readFileWithMetadataFromStorage = async (objectPath: string): Promise<ReadFileFromStorageResult> => {
  validateStorageObjectPath(objectPath);
  const target = resolveStorageTarget(objectPath);
  if (target === 'local') {
    const fullPath = localStorageFilePath(objectPath);
    const { readFile } = await import('fs/promises');
    const buffer = await readFile(fullPath);
    return {
      buffer,
      contentLength: buffer.byteLength
    };
  }

  if (target === 's3' || target === 'archive-s3') {
    const bucketName = getS3BucketName(target);
    const { client, sdk } = await getS3(target);
    const response = await client.send(
      new sdk.GetObjectCommand({
        Bucket: bucketName,
        Key: objectPath
      })
    );
    if (!response.Body) throw new Error('S3 object body is empty');
    const buffer = await streamToBuffer(response.Body as Readable);
    return {
      buffer,
      contentType: response.ContentType,
      contentLength: response.ContentLength,
      etag: response.ETag,
      lastModified: response.LastModified
    };
  }

  const bucket = await getStorageBucket();
  const file = bucket.file(objectPath);
  const [[buffer], [metadata]] = await Promise.all([file.download(), file.getMetadata()]);
  return {
    buffer,
    contentType: metadata.contentType,
    contentLength: metadata.size ? Number(metadata.size) : undefined,
    etag: metadata.etag,
    lastModified: metadata.updated ? new Date(metadata.updated) : undefined
  };
};

export const readFileFromStorage = async (objectPath: string): Promise<Buffer> => {
  const file = await readFileWithMetadataFromStorage(objectPath);
  return file.buffer;
};

export const createReadStreamFromStorage = async (objectPath: string): Promise<ReadStreamFromStorageResult> => {
  validateStorageObjectPath(objectPath);
  const target = resolveStorageTarget(objectPath);
  if (target === 'local') {
    const fullPath = localStorageFilePath(objectPath);
    const [{ createReadStream }, metadata] = await Promise.all([
      import('fs'),
      stat(fullPath)
    ]);
    return {
      stream: createReadStream(fullPath),
      contentLength: metadata.size
    };
  }

  if (target === 's3' || target === 'archive-s3') {
    const bucketName = getS3BucketName(target);
    const { client, sdk } = await getS3(target);
    const response = await client.send(
      new sdk.GetObjectCommand({
        Bucket: bucketName,
        Key: objectPath
      })
    );
    if (!response.Body) throw new Error('S3 object body is empty');
    return {
      stream: response.Body as Readable,
      contentType: response.ContentType,
      contentLength: response.ContentLength
    };
  }

  const bucket = await getStorageBucket();
  const file = bucket.file(objectPath);
  const [metadata] = await file.getMetadata();
  return {
    stream: file.createReadStream(),
    contentType: metadata.contentType,
    contentLength: metadata.size ? Number(metadata.size) : undefined
  };
};

const walkLocalStorage = async (rootPath: string, prefix = ''): Promise<StorageObjectEntry[]> => {
  const dirents = await readdir(rootPath, { withFileTypes: true });
  const entries = await Promise.all(
    dirents.map(async (dirent) => {
      const fullPath = path.join(rootPath, dirent.name);
      const objectPath = prefix ? `${prefix}/${dirent.name}` : dirent.name;
      if (dirent.isSymbolicLink()) return [];
      // Every ext4 volume has this system folder at its root, and only root can open it.
      if (!prefix && dirent.name === 'lost+found') return [];
      if (dirent.isDirectory()) {
        return walkLocalStorage(fullPath, objectPath);
      }
      const meta = await stat(fullPath);
      return [{ objectPath: objectPath.replace(/\\/g, '/'), size: meta.size, lastModified: meta.mtime }];
    })
  );

  return entries.flat();
};

const listS3BucketObjects = async (target: 's3' | 'archive-s3'): Promise<StorageObjectEntry[]> => {
  const bucketName = getS3BucketName(target);
  const { client, sdk } = await getS3(target);
  const entries: StorageObjectEntry[] = [];
  let continuationToken: string | undefined;

  do {
    const response = await client.send(
      new sdk.ListObjectsV2Command({
        Bucket: bucketName,
        ContinuationToken: continuationToken
      })
    );

    for (const object of response.Contents ?? []) {
      if (!object.Key) continue;
      entries.push({
        objectPath: object.Key,
        size: typeof object.Size === 'number' ? object.Size : undefined,
        lastModified: object.LastModified
      });
    }

    continuationToken = response.IsTruncated ? response.NextContinuationToken : undefined;
  } while (continuationToken);

  return entries;
};

const listLocalObjectsSafe = async (): Promise<StorageObjectEntry[]> => {
  try {
    return await walkLocalStorage(env.localStoragePath);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') return [];
    throw error;
  }
};

export const listStorageObjects = async (): Promise<StorageObjectEntry[]> => {
  const byPath = new Map<string, StorageObjectEntry>();
  const add = (entries: StorageObjectEntry[]) => {
    for (const entry of entries) {
      byPath.set(entry.objectPath, entry);
    }
  };

  if (env.storageDriver === 'local') {
    add(await listLocalObjectsSafe());
  } else if (env.storageDriver === 's3') {
    add(await listS3BucketObjects('s3'));
    add((await listLocalObjectsSafe()).filter((entry) => isBotWorkspaceObjectPath(entry.objectPath)));
  } else {
    const bucket = await getStorageBucket();
    const [files] = await bucket.getFiles();
    add(
      files
        .map((file) => ({
          objectPath: file.name,
          size: file.metadata.size ? Number(file.metadata.size) : undefined,
          lastModified: file.metadata.updated ? new Date(file.metadata.updated) : undefined
        }))
        .filter((entry) => Boolean(entry.objectPath))
    );
    add((await listLocalObjectsSafe()).filter((entry) => isBotWorkspaceObjectPath(entry.objectPath)));
  }

  if (hasArchiveS3Config()) {
    add((await listS3BucketObjects('archive-s3')).filter((entry) => isArchiveObjectPath(entry.objectPath)));
  }

  return Array.from(byPath.values());
};

export const deleteFileFromStorage = async (objectPath: string): Promise<void> => {
  validateStorageObjectPath(objectPath);
  const target = resolveStorageTarget(objectPath);
  if (target === 'local') {
    const fullPath = localStorageFilePath(objectPath);
    await rm(fullPath, { force: true });
    return;
  }

  if (target === 's3' || target === 'archive-s3') {
    const bucketName = getS3BucketName(target);
    const { client, sdk } = await getS3(target);
    await client.send(
      new sdk.DeleteObjectCommand({
        Bucket: bucketName,
        Key: objectPath
      })
    );
    return;
  }

  const bucket = await getStorageBucket();
  await bucket.file(objectPath).delete({ ignoreNotFound: true });
};
