import assert from 'node:assert/strict';
import { generateKeyPairSync } from 'node:crypto';
import test from 'node:test';

// Ensure test works cleanly even when a developer .env has inactive S3 placeholders.
process.env.STORAGE_DRIVER = 'local';
process.env.JWT_ACCESS_SECRET ||= 'test-access-secret-at-least-16';
process.env.JWT_REFRESH_SECRET ||= 'test-refresh-secret-at-least-16';
process.env.DATABASE_URL ||= 'postgresql://postgres:postgres@localhost:5432/morneven?schema=public';

const {
  ensureProjectDriveFolder,
  extractProjectDriveMeta,
  parseServiceAccount,
  resetGoogleDriveTokenCacheForTests,
  sanitizeDriveFolderName,
} = await import('./google-drive.js');

const { privateKey } = generateKeyPairSync('rsa', {
  modulusLength: 2048,
  publicKeyEncoding: { type: 'spki', format: 'pem' },
  privateKeyEncoding: { type: 'pkcs8', format: 'pem' },
});

const sampleSaJson = JSON.stringify({
  type: 'service_account',
  client_email: 'workspace-test@morneven-test.iam.gserviceaccount.com',
  private_key: privateKey,
  token_uri: 'https://oauth2.googleapis.com/token',
});

test('parseServiceAccount supports raw JSON and base64 JSON', () => {
  const fromRaw = parseServiceAccount(sampleSaJson);
  assert.ok(fromRaw);
  assert.equal(fromRaw.clientEmail, 'workspace-test@morneven-test.iam.gserviceaccount.com');

  const fromB64 = parseServiceAccount(Buffer.from(sampleSaJson, 'utf8').toString('base64'));
  assert.ok(fromB64);
  assert.equal(fromB64.clientEmail, fromRaw.clientEmail);
  assert.equal(parseServiceAccount('not-valid'), null);
});

test('sanitizeDriveFolderName strips forbidden characters and caps length', () => {
  assert.equal(sanitizeDriveFolderName('  Project: A/B*C?  '), 'Project- A-B-C-');
  assert.equal(sanitizeDriveFolderName('   '), 'Untitled-Project');
  assert.equal(sanitizeDriveFolderName('a'.repeat(140)).length, 100);
});

test('extractProjectDriveMeta returns validated drive info or null', () => {
  assert.equal(extractProjectDriveMeta(null), null);
  assert.equal(extractProjectDriveMeta({ drive: { url: 'javascript:alert(1)', folderId: 'abc' } }), null);
  const parsed = extractProjectDriveMeta({
    drive: {
      folderId: '1H0i5avPzvEcv7XsEic6-7kNs5FrOsoGo',
      folderName: 'TWINkle',
      url: 'https://drive.google.com/drive/folders/1H0i5avPzvEcv7XsEic6-7kNs5FrOsoGo',
      linkedAt: '2026-12-21T00:00:00.000Z',
    },
  });
  assert.deepEqual(parsed, {
    folderId: '1H0i5avPzvEcv7XsEic6-7kNs5FrOsoGo',
    folderName: 'TWINkle',
    url: 'https://drive.google.com/drive/folders/1H0i5avPzvEcv7XsEic6-7kNs5FrOsoGo',
    provider: 'google-drive',
    linkedAt: '2026-12-21T00:00:00.000Z',
  });
});

test('ensureProjectDriveFolder creates missing folder and reuses existing folder', async () => {
  resetGoogleDriveTokenCacheForTests();
  const calls: Array<{ url: string; method: string; body?: string }> = [];
  const fakeFetch: typeof fetch = async (input, init) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    const body = typeof init?.body === 'string' ? init.body : undefined;
    calls.push({ url, method, body });
    if (url.includes('oauth2.googleapis.com/token')) {
      return new Response(JSON.stringify({ access_token: 'tok-123', expires_in: 3600 }), { status: 200 });
    }
    if (method === 'GET' && url.includes('Nova')) {
      return new Response(JSON.stringify({ files: [] }), { status: 200 });
    }
    if (method === 'POST' && url.includes('drive/v3/files')) {
      return new Response(JSON.stringify({ id: 'fld-new-123', name: 'Project Nova' }), { status: 200 });
    }
    if (method === 'GET' && url.includes('TWINkle')) {
      return new Response(JSON.stringify({ files: [{ id: 'fld-existing-99', name: 'TWINkle' }] }), { status: 200 });
    }
    return new Response('unexpected', { status: 500 });
  };

  const created = await ensureProjectDriveFolder('Project Nova', {
    fetchImpl: fakeFetch,
    serviceAccountRaw: Buffer.from(sampleSaJson, 'utf8').toString('base64'),
    projectsFolderId: 'proj-root-1',
  });
  assert.deepEqual(created, {
    folderId: 'fld-new-123',
    folderName: 'Project Nova',
    url: 'https://drive.google.com/drive/folders/fld-new-123',
    created: true,
  });

  const reused = await ensureProjectDriveFolder('TWINkle', {
    fetchImpl: fakeFetch,
    serviceAccountRaw: sampleSaJson,
    projectsFolderId: 'proj-root-1',
  });
  assert.deepEqual(reused, {
    folderId: 'fld-existing-99',
    folderName: 'TWINkle',
    url: 'https://drive.google.com/drive/folders/fld-existing-99',
    created: false,
  });

  // Token fetched once and reused via cache.
  assert.equal(calls.filter((c) => c.url.includes('oauth2.googleapis.com/token')).length, 1);
});

test('ensureProjectDriveFolder returns null gracefully on API errors', async () => {
  resetGoogleDriveTokenCacheForTests();
  const failingFetch: typeof fetch = async () => new Response('boom', { status: 500 });
  const res = await ensureProjectDriveFolder('Broken Project', {
    fetchImpl: failingFetch,
    serviceAccountRaw: sampleSaJson,
    projectsFolderId: 'proj-root-1',
  });
  assert.equal(res, null);
});
