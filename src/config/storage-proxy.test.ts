import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import test from 'node:test';

test('S3 requests go through HTTPS_PROXY', async (t) => {
  const seen = new Set<string>();
  const proxy = createServer();
  proxy.on('connect', (req, socket) => {
    seen.add(req.url ?? '');
    socket.end('HTTP/1.1 502 Bad Gateway\r\n\r\n');
  });
  await new Promise<void>((resolve) => proxy.listen(0, '127.0.0.1', resolve));
  t.after(() => proxy.close());

  const url = `http://127.0.0.1:${(proxy.address() as AddressInfo).port}`;
  Object.assign(process.env, {
    NODE_ENV: 'test',
    HTTPS_PROXY: url,
    https_proxy: url,
    NO_PROXY: 'localhost',
    no_proxy: 'localhost',
    AWS_MAX_ATTEMPTS: '1',
    STORAGE_DRIVER: 's3',
    S3_ENDPOINT: 'https://storage.example',
    S3_BUCKET_NAME: 'files',
    S3_ACCESS_KEY_ID: 'test',
    S3_SECRET_ACCESS_KEY: 'test',
    S3_FORCE_PATH_STYLE: 'true',
    ARCHIVE_S3_ENDPOINT: 'https://archive.example',
    ARCHIVE_S3_BUCKET_NAME: 'archive',
    ARCHIVE_S3_ACCESS_KEY_ID: 'test',
    ARCHIVE_S3_SECRET_ACCESS_KEY: 'test',
    ARCHIVE_S3_FORCE_PATH_STYLE: 'true',
    DATABASE_URL: 'postgresql://localhost/test',
    JWT_ACCESS_SECRET: 'storage-proxy-test-access',
    JWT_REFRESH_SECRET: 'storage-proxy-test-refresh'
  });
  const storage = await import('./storage.js');
  await assert.rejects(storage.readFileFromStorage('uploads/check.txt'));
  await assert.rejects(storage.readFileFromStorage('backups/db.zip'));
  assert.deepEqual([...seen].sort(), ['archive.example:443', 'storage.example:443']);
});
