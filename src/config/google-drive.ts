import { createSign } from 'node:crypto';
import { env } from './env.js';

export type ProjectDriveFolder = {
  folderId: string;
  folderName: string;
  url: string;
  provider: 'google-drive';
  linkedAt: string;
};

type ServiceAccountCredentials = {
  clientEmail: string;
  privateKey: string;
  tokenUri: string;
};

type EnsureFolderResult = {
  folderId: string;
  folderName: string;
  url: string;
  created: boolean;
};

type EnsureOptions = {
  fetchImpl?: typeof fetch;
  serviceAccountRaw?: string;
  projectsFolderId?: string;
  workspaceRootId?: string;
  timeoutMs?: number;
};

const DRIVE_SCOPE = 'https://www.googleapis.com/auth/drive';
const DRIVE_API = 'https://www.googleapis.com/drive/v3/files';
const DEFAULT_TOKEN_URI = 'https://oauth2.googleapis.com/token';
const FOLDER_MIME = 'application/vnd.google-apps.folder';

let cachedToken: { email: string; token: string; expiresAt: number } | null = null;

function base64Url(value: unknown): string {
  return Buffer.from(JSON.stringify(value)).toString('base64url');
}

export function parseServiceAccount(raw?: string): ServiceAccountCredentials | null {
  const input = (raw ?? env.gdriveServiceAccountJson ?? '').trim();
  if (!input) return null;
  let jsonText = input;
  if (!input.startsWith('{')) {
    try {
      jsonText = Buffer.from(input, 'base64').toString('utf8').trim();
    } catch {
      return null;
    }
  }
  try {
    const parsed = JSON.parse(jsonText) as Record<string, unknown>;
    const clientEmail = typeof parsed.client_email === 'string' ? parsed.client_email.trim() : '';
    const rawKey = typeof parsed.private_key === 'string' ? parsed.private_key : '';
    const privateKey = rawKey.replace(/\\n/g, '\n').trim();
    const tokenUri = typeof parsed.token_uri === 'string' && parsed.token_uri.startsWith('https://')
      ? parsed.token_uri
      : DEFAULT_TOKEN_URI;
    if (!clientEmail || !privateKey) return null;
    return { clientEmail, privateKey, tokenUri };
  } catch {
    return null;
  }
}

export function isGoogleDriveConfigured(): boolean {
  return Boolean(parseServiceAccount() && (env.gdriveProjectsFolderId || env.gdriveWorkspaceRootId));
}

export function sanitizeDriveFolderName(title: string): string {
  const cleaned = title
    .replace(/[\x00-\x1f\x7f/\\:*?"<>|]/g, '-')
    .replace(/\s+/g, ' ')
    .replace(/-{2,}/g, '-')
    .trim()
    .slice(0, 100);
  return cleaned || 'Untitled-Project';
}

export function extractProjectDriveMeta(meta: unknown): ProjectDriveFolder | null {
  if (!meta || typeof meta !== 'object' || Array.isArray(meta)) return null;
  const drive = (meta as Record<string, unknown>).drive;
  if (!drive || typeof drive !== 'object' || Array.isArray(drive)) return null;
  const obj = drive as Record<string, unknown>;
  const url = typeof obj.url === 'string' ? obj.url.trim() : '';
  const folderId = typeof obj.folderId === 'string' ? obj.folderId.trim() : '';
  const folderName = typeof obj.folderName === 'string' ? obj.folderName.trim() : '';
  if (!url || !folderId || !/^https:\/\//i.test(url)) return null;
  return {
    folderId,
    folderName: folderName || folderId,
    url,
    provider: 'google-drive',
    linkedAt: typeof obj.linkedAt === 'string' ? obj.linkedAt : '',
  };
}

function escapeDriveQuery(value: string): string {
  return value.replace(/\\/g, '\\\\').replace(/'/g, "\\'");
}

async function getAccessToken(creds: ServiceAccountCredentials, fetchImpl: typeof fetch, timeoutMs: number): Promise<string> {
  const nowSec = Math.floor(Date.now() / 1000);
  if (cachedToken && cachedToken.email === creds.clientEmail && cachedToken.expiresAt > nowSec + 60) {
    return cachedToken.token;
  }
  const header = base64Url({ alg: 'RS256', typ: 'JWT' });
  const claim = base64Url({
    iss: creds.clientEmail,
    scope: DRIVE_SCOPE,
    aud: creds.tokenUri,
    iat: nowSec,
    exp: nowSec + 3600,
  });
  const signer = createSign('RSA-SHA256');
  signer.update(`${header}.${claim}`);
  const assertion = `${header}.${claim}.${signer.sign(creds.privateKey, 'base64url')}`;

  const response = await fetchImpl(creds.tokenUri, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({
      grant_type: 'urn:ietf:params:oauth:grant-type:jwt-bearer',
      assertion,
    }),
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!response.ok) {
    throw new Error(`Drive token request failed (${response.status})`);
  }
  const data = await response.json() as { access_token?: string; expires_in?: number };
  if (!data.access_token) {
    throw new Error('Drive token response missing access_token');
  }
  cachedToken = {
    email: creds.clientEmail,
    token: data.access_token,
    expiresAt: nowSec + (typeof data.expires_in === 'number' ? data.expires_in : 3600),
  };
  return data.access_token;
}

async function findFolder(
  accessToken: string,
  parentId: string,
  name: string,
  fetchImpl: typeof fetch,
  timeoutMs: number,
): Promise<{ id: string; name: string } | null> {
  const q = `'${escapeDriveQuery(parentId)}' in parents and name = '${escapeDriveQuery(name)}' and mimeType = '${FOLDER_MIME}' and trashed = false`;
  const url = `${DRIVE_API}?q=${encodeURIComponent(q)}&fields=files(id,name)&pageSize=1&supportsAllDrives=true&includeItemsFromAllDrives=true`;
  const response = await fetchImpl(url, {
    headers: { Authorization: `Bearer ${accessToken}` },
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!response.ok) {
    throw new Error(`Drive search failed (${response.status})`);
  }
  const body = await response.json() as { files?: Array<{ id?: string; name?: string }> };
  const hit = body.files?.[0];
  return hit?.id ? { id: hit.id, name: hit.name ?? name } : null;
}

async function createFolder(
  accessToken: string,
  parentId: string,
  name: string,
  fetchImpl: typeof fetch,
  timeoutMs: number,
): Promise<{ id: string; name: string }> {
  const response = await fetchImpl(`${DRIVE_API}?fields=id,name&supportsAllDrives=true`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${accessToken}`,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({
      name,
      mimeType: FOLDER_MIME,
      parents: [parentId],
    }),
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!response.ok) {
    throw new Error(`Drive folder create failed (${response.status})`);
  }
  const body = await response.json() as { id?: string; name?: string };
  if (!body.id) {
    throw new Error('Drive folder create response missing id');
  }
  return { id: body.id, name: body.name ?? name };
}

export async function ensureProjectDriveFolder(title: string, opts: EnsureOptions = {}): Promise<EnsureFolderResult | null> {
  const creds = parseServiceAccount(opts.serviceAccountRaw);
  const directParent = (opts.projectsFolderId ?? env.gdriveProjectsFolderId ?? '').trim();
  const rootParent = (opts.workspaceRootId ?? env.gdriveWorkspaceRootId ?? '').trim();
  if (!creds || (!directParent && !rootParent)) return null;

  const fetchImpl = opts.fetchImpl ?? fetch;
  const timeoutMs = opts.timeoutMs ?? 8000;
  const folderName = sanitizeDriveFolderName(title);

  try {
    const token = await getAccessToken(creds, fetchImpl, timeoutMs);
    let projectsId = directParent;
    if (!projectsId) {
      const existingProjects = await findFolder(token, rootParent, 'Projects', fetchImpl, timeoutMs);
      projectsId = existingProjects
        ? existingProjects.id
        : (await createFolder(token, rootParent, 'Projects', fetchImpl, timeoutMs)).id;
    }
    const existing = await findFolder(token, projectsId, folderName, fetchImpl, timeoutMs);
    if (existing) {
      return {
        folderId: existing.id,
        folderName: existing.name,
        url: `https://drive.google.com/drive/folders/${existing.id}`,
        created: false,
      };
    }
    const created = await createFolder(token, projectsId, folderName, fetchImpl, timeoutMs);
    return {
      folderId: created.id,
      folderName: created.name,
      url: `https://drive.google.com/drive/folders/${created.id}`,
      created: true,
    };
  } catch (error) {
    console.warn('[google-drive] Failed to ensure project folder:', error instanceof Error ? error.message : String(error));
    return null;
  }
}

export function resetGoogleDriveTokenCacheForTests(): void {
  cachedToken = null;
}
