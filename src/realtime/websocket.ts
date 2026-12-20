import { beginActivity, isSleepPrepared, serverlessEnabled } from '../serverless.js';
import { IncomingMessage, Server } from 'node:http';
import { isIP, Socket } from 'node:net';
import { createHash } from 'node:crypto';
import { URL } from 'node:url';
import jwt from 'jsonwebtoken';
import { AccountStatus, Role, Track } from '@prisma/client';
import { prisma } from '../config/prisma.js';
import { env } from '../config/env.js';
import { AuthUser } from '../types/auth.js';
import { emitToMatchingClients, emitToUsers, registerRealtimeClient, replayRealtimeEvents, RealtimeEventMeta } from './events.js';
import { markPresenceOffline, markPresenceOnline } from '../modules/presence/service.js';
import { normalizeUserRole } from '../utils/serializers.js';
import { securityFeatures } from '../security/config.js';
import { restoreExpiredAccountStatus } from '../modules/personnel/service.js';
import { recordSecurityAlertSignal } from '../security/alerts/telegram.js';

const WS_MAX_FRAME_BYTES = 16 * 1024;
const WS_IDLE_TIMEOUT_MS = 90 * 1000;
const WS_MSG_WINDOW_MS = 10 * 1000;
const WS_MSG_MAX_PER_WINDOW = 20;

const connectionsByIp = new Map<string, number>();
let totalConnections = 0;

const extractUpgradeIp = (req: IncomingMessage): string => {
  if (env.trustCloudflareProxy) {
    const cf = req.headers['cf-connecting-ip'];
    const raw = Array.isArray(cf) ? cf[0] : cf;
    const trimmed = raw?.trim().replace(/^::ffff:/i, '');
    if (trimmed && isIP(trimmed) !== 0) return trimmed;
  }
  const remote = req.socket?.remoteAddress?.trim().replace(/^::ffff:/i, '');
  return remote || 'unknown';
};

const acceptKey = (key: string) =>
  createHash('sha1')
    .update(`${key}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`)
    .digest('base64');

const writeFrame = (socket: Socket, value: unknown) => {
  if (socket.destroyed || !socket.writable) return;
  const payload = Buffer.from(JSON.stringify(value));
  const header = payload.length < 126 ? Buffer.from([0x81, payload.length]) : Buffer.from([0x81, 126, payload.length >> 8, payload.length & 0xff]);
  socket.write(Buffer.concat([header, payload]));
};

const decodeTextFrame = (buffer: Buffer) => {
  if (buffer.length < 6 || buffer.length > WS_MAX_FRAME_BYTES + 16) return null;
  const opcode = buffer[0] & 0x0f;
  if (opcode === 0x8) return '__close__';
  if (opcode !== 0x1) return null;

  let offset = 2;
  let length = buffer[1] & 0x7f;
  if (length === 126) {
    length = buffer.readUInt16BE(offset);
    offset += 2;
  } else if (length === 127) {
    return null;
  }

  if (length > WS_MAX_FRAME_BYTES || buffer.length < offset + 4 + length) return null;

  const masked = (buffer[1] & 0x80) === 0x80;
  if (!masked) return null;
  const mask = buffer.subarray(offset, offset + 4);
  offset += 4;
  const payload = buffer.subarray(offset, offset + length);
  const decoded = Buffer.alloc(payload.length);
  for (let i = 0; i < payload.length; i += 1) decoded[i] = payload[i] ^ mask[i % 4];
  return decoded.toString('utf8');
};

const getToken = (req: IncomingMessage) => {
  try {
    const url = new URL(req.url ?? '/', 'http://localhost');
    const queryToken = url.searchParams.get('token');
    if (queryToken) return queryToken;
  } catch {
    // ignore malformed query
  }
  const header = req.headers.authorization;
  if (header?.startsWith('Bearer ')) return header.slice(7);
  return null;
};

const authenticate = async (req: IncomingMessage): Promise<AuthUser | null> => {
  const token = getToken(req);
  if (!token) return null;

  try {
    const payload = jwt.verify(token, env.jwtAccessSecret, { algorithms: ['HS256'] }) as {
      sub: string;
      username?: string;
      role?: Role;
      level?: number;
      track?: Track;
      sid?: string;
    };

    if (payload.sub === 'guest' && payload.role === Role.guest) {
      return { id: 'guest', username: 'guest', role: Role.guest, accountStatus: AccountStatus.active, level: 0, track: Track.executive, sessionId: payload.sid };
    }

    let user = await prisma.user.findUnique({ where: { id: payload.sub } });
    if (!user) return null;
    user = await restoreExpiredAccountStatus(prisma, user);
    if (user.accountStatus !== AccountStatus.active) return null;
    if (securityFeatures.routeRateLimit && payload.sid) {
      const session = await prisma.securitySession.findUnique({ where: { id: payload.sid } });
      if (session?.revokedAt) return null;
      if (session) {
        await prisma.securitySession.update({
          where: { id: session.id },
          data: { lastSeenAt: new Date() }
        });
      }
    }
    return {
      id: user.id,
      username: user.username,
      role: normalizeUserRole(user.role, user.level),
      accountStatus: user.accountStatus,
      level: user.level,
      track: user.track,
      sessionId: payload.sid
    };
  } catch {
    return null;
  }
};

const conversationRecipients = async (conversationId: string, exclude?: string) => {
  const members = await prisma.chatConversationMember.findMany({
    where: { conversationId, status: { in: ['active', 'invited'] }, ...(exclude ? { username: { not: exclude } } : {}) }
  });
  return members.map((member) => member.username);
};

const handleClientEvent = async (
  user: AuthUser,
  raw: string,
  send: (event: string, payload: Record<string, unknown>, meta?: RealtimeEventMeta) => void
) => {
  const parsed = JSON.parse(raw) as { event?: string; clientEventId?: string; payload?: Record<string, unknown> };
  if (parsed.event === 'chat.resume') {
    const afterSequence = typeof parsed.payload?.afterSequence === 'number' ? parsed.payload.afterSequence : 0;
    const replayed = replayRealtimeEvents(user.username, afterSequence, send);
    send('socket.resume.completed', { afterSequence, replayed, latestSequence: afterSequence + replayed });
    return;
  }
  const conversationId = typeof parsed.payload?.conversationId === 'string' ? parsed.payload.conversationId : undefined;
  if (!conversationId) return;

  const member = await prisma.chatConversationMember.findUnique({
    where: { conversationId_username: { conversationId, username: user.username } }
  });
  if (!member || !['active', 'invited'].includes(member.status)) return;

  if (parsed.event === 'chat.typing.started' || parsed.event === 'chat.typing.stopped' || parsed.event === 'chat.read.updated') {
    emitToUsers(await conversationRecipients(conversationId, user.username), parsed.event, {
      conversationId,
      username: user.username,
      at: new Date().toISOString()
    });
    if (parsed.clientEventId) {
      send('client.ack', { clientEventId: parsed.clientEventId, event: parsed.event, accepted: true });
    }
  }
};

export const attachRealtimeWebSocket = (server: Server) => {
  let draining = false;
  const sockets = new Set<Socket>();
  server.on('upgrade', async (req, rawSocket) => {
    const socket = rawSocket as Socket;
    if (draining || isSleepPrepared()) {
      socket.destroy();
      return;
    }
    if (serverlessEnabled) {
      const finish = beginActivity();
      socket.once('close', finish); socket.once('error', finish);
    }
    try {
      let pathname = '/';
      try {
        pathname = new URL(req.url ?? '/', 'http://localhost').pathname;
      } catch {
        socket.write('HTTP/1.1 400 Bad Request\r\n\r\n');
        socket.destroy();
        return;
      }

      if (pathname !== '/ws/chat' && pathname !== '/ws') {
        socket.destroy();
        return;
      }

      const clientIp = extractUpgradeIp(req);
      const currentForIp = connectionsByIp.get(clientIp) ?? 0;
      if (totalConnections >= env.wsMaxConnectionsTotal || currentForIp >= env.wsMaxConnectionsPerIp) {
        recordSecurityAlertSignal('ws_abuse', pathname);
        socket.write('HTTP/1.1 429 Too Many Requests\r\nConnection: close\r\n\r\n');
        socket.destroy();
        return;
      }

      const key = req.headers['sec-websocket-key'];
      if (!key || typeof key !== 'string' || key.length > 64) {
        socket.destroy();
        return;
      }

      const user = await authenticate(req);
      if (draining || socket.destroyed) {
        socket.destroy();
        return;
      }
      if (!user || user.role === Role.guest) {
        socket.write('HTTP/1.1 401 Unauthorized\r\nConnection: close\r\n\r\n');
        socket.destroy();
        return;
      }

      // Authentication can overlap with other upgrades from the same client.
      const activeForIp = connectionsByIp.get(clientIp) ?? 0;
      if (totalConnections >= env.wsMaxConnectionsTotal || activeForIp >= env.wsMaxConnectionsPerIp) {
        socket.end('HTTP/1.1 429 Too Many Requests\r\nConnection: close\r\n\r\n');
        return;
      }
      sockets.add(socket);
      totalConnections += 1;
      connectionsByIp.set(clientIp, activeForIp + 1);
      let cleanedUp = false;

      socket.setTimeout(WS_IDLE_TIMEOUT_MS);
      socket.on('timeout', () => {
        socket.end();
        socket.destroy();
      });

      socket.write(
        [
          'HTTP/1.1 101 Switching Protocols',
          'Upgrade: websocket',
          'Connection: Upgrade',
          `Sec-WebSocket-Accept: ${acceptKey(key)}`,
          '\r\n'
        ].join('\r\n')
      );

      const unregister = registerRealtimeClient({
        user,
        send: (event, payload, meta) => writeFrame(socket, { event, payload, ...(meta ? { meta } : {}) }),
        close: () => socket.end()
      });

      const onlineSnapshot = markPresenceOnline(user.username);
      if (onlineSnapshot.changed) {
        emitToMatchingClients(
          (viewer) => viewer.level >= 4,
          'presence.updated',
          { username: user.username, ...onlineSnapshot }
        );
      }

      writeFrame(socket, { event: 'socket.ready', payload: { username: user.username, resumeSupported: true } });

      let msgCount = 0;
      let msgWindowStart = Date.now();

      socket.on('data', (buffer) => {
        if (!Buffer.isBuffer(buffer)) return;
        const now = Date.now();
        if (now - msgWindowStart > WS_MSG_WINDOW_MS) {
          msgWindowStart = now;
          msgCount = 0;
        }
        msgCount += 1;
        if (msgCount > WS_MSG_MAX_PER_WINDOW) {
          recordSecurityAlertSignal('ws_abuse', pathname);
          socket.end();
          socket.destroy();
          return;
        }
        const text = decodeTextFrame(buffer);
        if (text === '__close__') {
          socket.end();
          return;
        }
        if (!text) return;
        void handleClientEvent(user, text, (event, payload, meta) => {
          writeFrame(socket, { event, payload, ...(meta ? { meta } : {}) });
        }).catch(() => undefined);
      });

      const teardown = () => {
        if (cleanedUp) return;
        cleanedUp = true;
        sockets.delete(socket);
        totalConnections = Math.max(0, totalConnections - 1);
        const rem = (connectionsByIp.get(clientIp) ?? 1) - 1;
        if (rem <= 0) connectionsByIp.delete(clientIp);
        else connectionsByIp.set(clientIp, rem);

        unregister();
        const offlineSnapshot = markPresenceOffline(user.username);
        if (offlineSnapshot.changed) {
          emitToMatchingClients(
            (viewer) => viewer.level >= 4,
            'presence.updated',
            { username: user.username, ...offlineSnapshot }
          );
        }
      };
      socket.on('close', teardown);
      socket.on('error', teardown);
    } catch {
      if (!socket.destroyed) socket.destroy();
    }
  });

  return () => {
    draining = true;
    // WebSocket close frame, code 1001 (going away).
    for (const socket of sockets) socket.end(Buffer.from([0x88, 0x02, 0x03, 0xe9]));
  };
};
