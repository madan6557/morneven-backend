import { AccountStatus, type Notification, Prisma } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { emitNavigationBadgesUpdated, emitNavigationBadgesUpdatedForUsers, emitToMatchingClients, emitToUser } from '../../realtime/events.js';

type NotificationDb = {
  notification: {
    create(args: Prisma.NotificationCreateArgs): Promise<Notification>;
  };
};

export const createNotification = (
  input: {
    kind?: string;
    title: string;
    body?: string;
    recipient: string;
    sender?: string;
    link?: string;
  },
  db: NotificationDb = prisma
) =>
  db.notification.create({
    data: {
      kind: input.kind ?? 'info',
      title: input.title,
      body: input.body,
      recipient: input.recipient,
      sender: input.sender,
      link: input.link
    }
  }).then(async notification => {
    await broadcastCreatedNotification(notification);
    return notification;
  });

const broadcastCreatedNotification = async (notification: Notification) => {
  const { recipient } = notification;
  if (recipient === '*') {
    const users = await prisma.user.findMany({
      where: { level: { gte: 1 }, accountStatus: AccountStatus.active },
      select: { username: true }
    });
    await emitNavigationBadgesUpdatedForUsers(users.map(user => user.username));
    emitToMatchingClients(() => true, 'notification.created', { notification });
  } else {
    await emitNavigationBadgesUpdated(recipient);
    emitToUser(recipient, 'notification.created', { notification });
  }
};
