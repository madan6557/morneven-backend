export interface BotRuntimeJob {
  id: string;
  lease: string;
  mode: 'chat' | 'content';
  audience: 'owner' | 'member';
  conversationId: string;
  triggerMessageId: string;
  text: string;
  history: { text: string; senderType: string }[];
}

export interface BotRuntimeConfig {
  id: string;
  name: string;
  runtime: 'openclaw' | 'zeroclaw' | 'nanobot' | null;
  description: string;
  username: string | null;
  active: boolean;
  allowMemberChat: boolean;
  ownerTelegramUserId: string | null;
  loreCharacter: { id: string; name: string; shortDesc: string } | null;
  policy: { version: string; rules: { id: string; rule: string; consequence: string }[] };
  config: {
    files: { path: string; text: string }[];
    schedules: { name: string; schedule: string; prompt: string }[];
  };
}

export class BotRuntimeApiError extends Error {
  constructor(readonly status: number, readonly code: string | undefined, message: string) { super(message); }
}

export class MornevenBotRuntime {
  private readonly base: URL;
  private static readonly version = '/v1/bot-runtime/';

  constructor(server: string, private readonly token?: string) {
    this.base = new URL(server);
    const loopback = this.base.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(this.base.hostname);
    if ((!loopback && this.base.protocol !== 'https:') || this.base.username || this.base.password) {
      throw new TypeError('Use a credential-free HTTPS URL for Morneven');
    }
  }

  pair(code: string) {
    return this.call<{ botId: string; token: string }>('pair', 'POST', { code });
  }

  config() { return this.call<BotRuntimeConfig>('config', 'GET'); }

  claim() { return this.call<BotRuntimeJob | null>('jobs/claim', 'POST'); }

  heartbeat() { return this.call<{ active: boolean }>('heartbeat', 'POST'); }

  complete(job: BotRuntimeJob, text: string) {
    return this.call<{ messageId: string | null }>(`jobs/${encodeURIComponent(job.id)}/result`, 'POST', { lease: job.lease, status: 'completed', text });
  }

  fail(job: BotRuntimeJob) {
    return this.call<{ messageId: string | null }>(`jobs/${encodeURIComponent(job.id)}/result`, 'POST', { lease: job.lease, status: 'failed' });
  }

  content<T>(job: BotRuntimeJob, method: 'GET' | 'POST' | 'PUT' | 'DELETE', path: string, body?: unknown, idempotencyKey?: string) {
    if (job.audience !== 'owner' || job.mode !== 'content') throw new Error('Content access requires an owner content task');
    const route = path.split('?', 1)[0];
    if (!/^\/[\w./-]+$/.test(route) || route.includes('//') || route.split('/').some(part => part === '.' || part === '..')) {
      throw new TypeError('Invalid content route');
    }
    if (method !== 'GET' && !idempotencyKey) throw new TypeError('Use a stable idempotency key for writes');
    return this.call<T>(`jobs/${encodeURIComponent(job.id)}/content${path}`, method, body,
      { 'X-Bot-Lease': job.lease, ...(idempotencyKey ? { 'Idempotency-Key': idempotencyKey } : {}) });
  }

  private async call<T>(path: string, method: string, body?: unknown, headers?: Record<string, string>) {
    const response = await fetch(new URL(MornevenBotRuntime.version + path, this.base), {
      method, redirect: 'error', signal: AbortSignal.timeout(12_000),
      headers: { Accept: 'application/json', ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
        ...(this.token ? { Authorization: `Bearer ${this.token}` } : {}), ...headers },
      body: body === undefined ? undefined : JSON.stringify(body)
    });
    const payload = await response.json() as { success: boolean; data: T; errorCode?: string; message?: string };
    if (!response.ok || !payload.success) throw new BotRuntimeApiError(response.status, payload.errorCode, payload.message ?? 'Morneven request failed');
    return payload.data;
  }
}
