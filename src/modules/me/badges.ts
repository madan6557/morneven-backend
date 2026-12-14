import { Prisma, Track } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { AuthUser } from '../../types/auth.js';

const canReviewManagementRequest = (
  request: { status: string; kind: string; requester: string; requesterTrack: Track; payload: Prisma.JsonValue },
  viewer: AuthUser
) => {
  if (request.status !== 'pending') return false;
  if (request.requester === viewer.username) return false;
  if (viewer.level >= 7) return true;

  const payload =
    request.payload && typeof request.payload === 'object' && !Array.isArray(request.payload)
      ? (request.payload as Record<string, unknown>)
      : {};

  if (request.kind === 'executive_promotion') return viewer.level >= 6;
  if (request.kind === 'transfer') return viewer.level >= 5 && viewer.track === payload.targetTrack;
  return viewer.level >= 4 && viewer.track === request.requesterTrack;
};

export const getChatUnreadCounts = async (user: AuthUser, db: Prisma.TransactionClient = prisma): Promise<Record<string, number>> => {
  const rows = await db.$queryRaw<{ conversationId: string; unread: bigint }[]>`
    SELECT m."conversationId", count(msg.id) AS unread
    FROM "ChatConversationMember" m
    LEFT JOIN "ChatReadState" r
      ON r."conversationId" = m."conversationId" AND r.username = m.username
    LEFT JOIN "ChatMessage" msg
      ON msg."conversationId" = m."conversationId"
      AND msg."createdAt" > coalesce(r."lastReadAt", timestamp '1970-01-01')
      AND msg.author <> m.username AND NOT msg.system
    WHERE m.username = ${user.username} AND m.status = 'active'
    GROUP BY m."conversationId"`;
  return Object.fromEntries(rows.map(row => [row.conversationId, Number(row.unread)]));
};

export const getChatUnreadCount = async (user: AuthUser) =>
  Object.values(await getChatUnreadCounts(user)).reduce((sum, count) => sum + count, 0);

export const getManagementPendingCount = async (user: AuthUser, db: Prisma.TransactionClient = prisma) => {
  if (user.level < 4) return 0;
  const eligibleKinds: Prisma.ManagementRequestWhereInput[] = [
    { requesterTrack: user.track, kind: { notIn: ['executive_promotion', 'transfer'] } }
  ];
  if (user.level >= 5) eligibleKinds.push({ kind: 'transfer', payload: { path: ['targetTrack'], equals: user.track } });
  if (user.level >= 6) eligibleKinds.push({ kind: 'executive_promotion' });
  return db.managementRequest.count({
    where: { status: 'pending', requester: { not: user.username }, OR: user.level < 7 ? eligibleKinds : undefined }
  });
};

export const getNotificationUnreadCount = (user: AuthUser) => prisma.notification.count({
  where: { OR: [
    { recipient: user.username, read: false },
    { recipient: '*', readStates: { none: { username: user.username } } }
  ] }
});

export const getNavigationBadges = async (user: AuthUser) => {
  const [chatUnreadCount, managementPendingCount, notificationUnreadCount] = await Promise.all([
    getChatUnreadCount(user),
    getManagementPendingCount(user),
    getNotificationUnreadCount(user)
  ]);

  return {
    chatUnreadCount,
    managementPendingCount,
    notificationUnreadCount
  };
};

export { canReviewManagementRequest };
