import { lookup } from 'node:dns/promises';
import net from 'node:net';

export interface OutboundUrlOptions {
  allowHttp?: boolean;
  allowedHosts?: string[];
  timeoutMs?: number;
}

const BLOCKED_EXACT_HOSTS = new Set([
  'localhost',
  'localhost.localdomain',
  'ip6-localhost',
  'ip6-loopback',
  'metadata.google.internal',
  'metadata',
  'dokploy',
  'dokploy-postgres',
  'dokploy-redis',
  'dokploy-traefik',
  'traefik',
  'postgres',
  'postgresql',
  'redis',
  'morneven-opsd',
  'morneven_opsd',
  'filebrowser',
  'morneven_filebrowser',
  'cloudflared',
  'morneven_cloudflared',
  'zeroclaw',
  'host.docker.internal',
  'gateway.docker.internal'
]);

const BLOCKED_SUFFIXES = [
  '.localhost',
  '.local',
  '.localdomain',
  '.internal',
  '.home.arpa',
  '.lan',
  '.ts.net'
];

const parseIpv4 = (ip: string): number[] | null => {
  const parts = ip.split('.');
  if (parts.length !== 4) return null;
  const nums = parts.map((part) => (/^\d+$/.test(part) ? Number(part) : Number.NaN));
  if (nums.some((n) => !Number.isInteger(n) || n < 0 || n > 255)) return null;
  return nums;
};

export const isPrivateOrReservedIp = (rawIp: string): boolean => {
  const ip = rawIp.trim().toLowerCase().replace(/^\[|\]$/g, '').split('%')[0];
  if (!ip) return true;

  const ipVersion = net.isIP(ip);
  if (ipVersion === 4) {
    const octets = parseIpv4(ip);
    if (!octets) return true;
    const [a, b] = octets;
    if (a === 0) return true; // 0.0.0.0/8 "this network"
    if (a === 10) return true; // 10.0.0.0/8 RFC1918
    if (a === 100 && b >= 64 && b <= 127) return true; // 100.64.0.0/10 CGNAT / Tailscale
    if (a === 127) return true; // 127.0.0.0/8 loopback
    if (a === 169 && b === 254) return true; // 169.254.0.0/16 link-local / cloud metadata
    if (a === 172 && b >= 16 && b <= 31) return true; // 172.16.0.0/12 Docker / RFC1918
    if (a === 192 && b === 168) return true; // 192.168.0.0/16 LAN
    if (a === 192 && b === 0 && octets[2] === 0) return true; // 192.0.0.0/24 IETF protocol
    if (a === 192 && b === 0 && octets[2] === 2) return true; // 192.0.2.0/24 TEST-NET-1
    if (a === 198 && (b === 18 || b === 19)) return true; // 198.18.0.0/15 benchmark
    if (a >= 224) return true; // multicast & reserved
    return false;
  }

  if (ipVersion === 6) {
    if (ip === '::' || ip === '::1') return true;
    if (ip.startsWith('::ffff:')) {
      const mapped = ip.slice('::ffff:'.length);
      if (net.isIP(mapped) === 4) return isPrivateOrReservedIp(mapped);
      // Handle hex form ::ffff:7f00:0001
      const hexParts = mapped.split(':');
      if (hexParts.length === 2) {
        const hi = parseInt(hexParts[0], 16);
        const lo = parseInt(hexParts[1], 16);
        if (Number.isFinite(hi) && Number.isFinite(lo)) {
          const ipv4 = `${(hi >> 8) & 0xff}.${hi & 0xff}.${(lo >> 8) & 0xff}.${lo & 0xff}`;
          return isPrivateOrReservedIp(ipv4);
        }
      }
      return true;
    }
    const firstHextet = parseInt(ip.split(':')[0] || '0', 16);
    if (!Number.isFinite(firstHextet)) return true;
    if ((firstHextet & 0xfe00) === 0xfc00) return true; // fc00::/7 ULA
    if ((firstHextet & 0xffc0) === 0xfe80) return true; // fe80::/10 link-local
    if ((firstHextet & 0xff00) === 0xff00) return true; // ff00::/8 multicast
    if (ip.startsWith('64:ff9b::')) return true; // NAT64 well-known prefix
    return false;
  }

  return true;
};

export const assertSafeOutboundUrl = async (
  rawUrl: string,
  options: OutboundUrlOptions = {}
): Promise<URL> => {
  let parsed: URL;
  try {
    parsed = new URL(rawUrl);
  } catch {
    throw new Error('Blocked outbound request: invalid URL');
  }

  const allowedProtocols = options.allowHttp ? new Set(['https:', 'http:']) : new Set(['https:']);
  if (!allowedProtocols.has(parsed.protocol)) {
    throw new Error(`Blocked outbound request: unsupported protocol ${parsed.protocol}`);
  }

  if (parsed.username || parsed.password) {
    throw new Error('Blocked outbound request: credentials in URL are not allowed');
  }

  const hostname = parsed.hostname.toLowerCase().replace(/^\[|\]$/g, '').replace(/\.$/, '');
  if (!hostname) {
    throw new Error('Blocked outbound request: missing hostname');
  }

  const explicitAllow = new Set((options.allowedHosts ?? []).map((h) => h.trim().toLowerCase()));
  if (explicitAllow.has(hostname)) {
    return parsed;
  }

  if (BLOCKED_EXACT_HOSTS.has(hostname) || BLOCKED_SUFFIXES.some((suffix) => hostname.endsWith(suffix))) {
    throw new Error(`Blocked outbound request: internal host '${hostname}' is forbidden`);
  }

  // Block single-label Docker service hostnames (e.g. "dokploy", "backend", "db")
  if (net.isIP(hostname) === 0 && !hostname.includes('.')) {
    throw new Error(`Blocked outbound request: non-FQDN internal host '${hostname}' is forbidden`);
  }

  if (net.isIP(hostname) !== 0) {
    if (isPrivateOrReservedIp(hostname)) {
      throw new Error(`Blocked outbound request: private or reserved IP '${hostname}' is forbidden`);
    }
    return parsed;
  }

  // Pre-flight DNS resolution to prevent DNS rebinding / split-horizon SSRF
  let records: Array<{ address: string }>;
  try {
    records = await lookup(hostname, { all: true, verbatim: true });
  } catch {
    throw new Error(`Blocked outbound request: unable to resolve host '${hostname}'`);
  }

  if (!records.length) {
    throw new Error(`Blocked outbound request: host '${hostname}' resolved to no addresses`);
  }

  for (const record of records) {
    if (isPrivateOrReservedIp(record.address)) {
      throw new Error(`Blocked outbound request: host '${hostname}' resolved to forbidden IP '${record.address}'`);
    }
  }

  return parsed;
};

export const safeFetch = async (
  rawUrl: string,
  init: RequestInit = {},
  options: OutboundUrlOptions = {}
): Promise<globalThis.Response> => {
  const safeUrl = await assertSafeOutboundUrl(rawUrl, options);
  const timeoutMs = options.timeoutMs ?? 10_000;
  const signal = init.signal ?? AbortSignal.timeout(timeoutMs);

  return fetch(safeUrl.toString(), {
    ...init,
    redirect: 'error',
    signal
  });
};
