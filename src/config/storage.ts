import type { S3Client } from '@aws-sdk/client-s3';
import type { Storage } from '@google-cloud/storage';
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

// The home server uses local files. Load cloud SDKs only on the selected driver's first I/O.
const getS3 = async () => {
  const sdk = await import('@aws-sdk/client-s3');
  if (!s3Client) {
    s3Client = new sdk.S3Client({
      region: env.s3Region ?? 'auto',
      endpoint: env.s3Endpoint,
      forcePathStyle: env.s3ForcePathStyle,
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

const getS3BucketName = () => {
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
  if (env.storageDriver === 'local') {
    const fullPath = localStorageFilePath(input.objectPath);
    await mkdir(path.dirname(fullPath), { recursive: true });
    await writeFile(fullPath, input.buffer);

    return {
      objectPath: input.objectPath,
      location: env.localStoragePath,
      url: buildStorageReference(input.objectPath)
    };
  }

  if (env.storageDriver === 's3') {
    const bucketName = getS3BucketName();
    const { client, sdk } = await getS3();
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
  if (env.storageDriver === 'local') {
    const fullPath = localStorageFilePath(objectPath);
    const { readFile } = await import('fs/promises');
    const buffer = await readFile(fullPath);
    return {
      buffer,
      contentLength: buffer.byteLength
    };
  }

  if (env.storageDriver === 's3') {
    const bucketName = getS3BucketName();
    const { client, sdk } = await getS3();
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
  if (env.storageDriver === 'local') {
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

  if (env.storageDriver === 's3') {
    const bucketName = getS3BucketName();
    const { client, sdk } = await getS3();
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
      if (dirent.isDirectory()) {
        return walkLocalStorage(fullPath, objectPath);
      }
      const meta = await stat(fullPath);
      return [{ objectPath: objectPath.replace(/\\/g, '/'), size: meta.size, lastModified: meta.mtime }];
    })
  );

  return entries.flat();
};

export const listStorageObjects = async (): Promise<StorageObjectEntry[]> => {
  if (env.storageDriver === 'local') {
    try {
      return await walkLocalStorage(env.localStoragePath);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code === 'ENOENT') return [];
      throw error;
    }
  }

  if (env.storageDriver === 's3') {
    const bucketName = getS3BucketName();
    const { client, sdk } = await getS3();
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
  }

  const bucket = await getStorageBucket();
  const [files] = await bucket.getFiles();
  return files
    .map((file) => ({
      objectPath: file.name,
      size: file.metadata.size ? Number(file.metadata.size) : undefined,
      lastModified: file.metadata.updated ? new Date(file.metadata.updated) : undefined
    }))
    .filter((entry) => Boolean(entry.objectPath));
};

export const deleteFileFromStorage = async (objectPath: string): Promise<void> => {
  validateStorageObjectPath(objectPath);
  if (env.storageDriver === 'local') {
    const fullPath = localStorageFilePath(objectPath);
    await rm(fullPath, { force: true });
    return;
  }

  if (env.storageDriver === 's3') {
    const bucketName = getS3BucketName();
    const { client, sdk } = await getS3();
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
