import assert from 'node:assert/strict';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';

test('local storage works without cloud configuration', async (t) => {
  const directory = await mkdtemp(join(tmpdir(), 'morneven-storage-'));
  t.after(() => rm(directory, { force: true, recursive: true }));
  Object.assign(process.env, {
    NODE_ENV: 'test',
    STORAGE_DRIVER: 'local',
    LOCAL_STORAGE_PATH: directory,
    LOCAL_STORAGE_BASE_PATH: '/tmp/storage',
    S3_ENDPOINT: 'unused-placeholder',
    DATABASE_URL: 'postgresql://localhost/test',
    JWT_ACCESS_SECRET: 'local-storage-test-access',
    JWT_REFRESH_SECRET: 'local-storage-test-refresh'
  });
  const storage = await import('./storage.js');
  const objectPath = 'uploads/check.txt';
  const buffer = Buffer.from('Morneven');
  const saved = await storage.saveFileToStorage({ objectPath, buffer, contentType: 'text/plain' });
  assert.equal(saved.url, '/storage/uploads/check.txt');
  assert.deepEqual(await storage.readFileFromStorage(objectPath), buffer);
  const { stream, contentLength } = await storage.createReadStreamFromStorage(objectPath);
  assert.equal(contentLength, buffer.length);
  const chunks: Buffer[] = [];
  for await (const chunk of stream) chunks.push(chunk);
  assert.deepEqual(Buffer.concat(chunks), buffer);
  await mkdir(join(directory, 'lost+found'));
  await writeFile(join(directory, 'lost+found', '#12'), 'recovered');
  assert.deepEqual((await storage.listStorageObjects()).map((f) => f.objectPath), [objectPath]);
  await storage.deleteFileFromStorage(objectPath);
  assert.deepEqual(await storage.listStorageObjects(), []);
  assert.equal(storage.isArchiveObjectPath('backups/db.zip'), true);
  assert.equal(storage.isArchiveObjectPath('exports/report.zip'), true);
  assert.equal(storage.isArchiveObjectPath('bot-manager/backups/sora.zip'), true);
  assert.equal(storage.isArchiveObjectPath('uploads/check.txt'), false);
  assert.equal(storage.isBotWorkspaceObjectPath('bot-manager/workspace/sora/AGENTS.md'), true);
  assert.equal(storage.isBotWorkspaceObjectPath('gallery/photo.png'), false);
  assert.equal(storage.resolveStorageTarget('bot-manager/workspace/sora/AGENTS.md'), 'local');
  assert.equal(storage.resolveStorageTarget('backups/db.zip'), 'local');
});
