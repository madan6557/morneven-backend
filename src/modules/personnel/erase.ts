import { randomBytes } from 'node:crypto';
import { AccountStatus, Prisma, Role } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { writeAudit } from '../../utils/audit.js';
import { updateAccountStatus } from './service.js';

const ERASED_DOMAIN = '@deleted.invalid';

/** Matches accounts that were erased, unlike those that were only deleted. */
export const erasedAccount = {
  accountStatus: AccountStatus.deleted,
  email: { endsWith: ERASED_DOMAIN }
} satisfies Prisma.UserWhereInput;

/**
 * Erases a person's account for good. The row stays without its personal data,
 * because everything they published refers to it: removing it would remove that
 * content, and another owner would undo the review of its authorship. The
 * username stays taken, because chats, teams and workspaces grant access by it.
 *
 * Returns the reason when the account may not be erased.
 */
export const eraseAccount = (id: string): Promise<string | null> =>
  prisma.$transaction(async (tx) => {
    // Two erasures at once must not both find another author.
    await tx.$queryRaw`SELECT 1 FROM "User" WHERE "level" >= 7 AND "role" = 'author' ORDER BY "id" FOR UPDATE`;
    const user = await tx.user.findUnique({ where: { id } });
    // Asking again after an answer was lost must succeed.
    if (!user || (user.accountStatus === AccountStatus.deleted && user.email.endsWith(ERASED_DOMAIN))) return null;
    if (user.isBot) return 'A bot account cannot be deleted here';
    const author = { accountStatus: AccountStatus.active, role: Role.author, level: { gte: 7 }, isBot: false };
    if (
      user.accountStatus === AccountStatus.active && user.role === Role.author && user.level >= 7 &&
      !(await tx.user.count({ where: { ...author, id: { not: id } } }))
    ) {
      return 'This is the last PL-7 author of the website. Give another account that role first';
    }

    // Signs the person out everywhere and takes them out of every chat.
    await updateAccountStatus(tx, user, AccountStatus.deleted, null);
    await tx.user.update({
      where: { id },
      data: { email: id + ERASED_DOMAIN, passwordHash: `erased:${randomBytes(16).toString('hex')}`, note: null, statusReason: null }
    });
    await tx.passwordResetRequest.deleteMany({ where: { targetUserId: id } });
    await tx.notification.deleteMany({ where: { recipient: user.username } });
    await tx.notificationRead.deleteMany({ where: { username: user.username } });
    await tx.siteVisitEvent.deleteMany({ where: { userId: id } });
    await tx.chatReadState.deleteMany({ where: { username: user.username } });

    const bots = { bot: { ownerId: id } };
    await tx.memberBotRuntimePairing.deleteMany({ where: { ownerId: id } });
    await tx.memberBotConnection.deleteMany({ where: bots });
    await tx.memberBotApiToken.updateMany({ where: { ...bots, revokedAt: null }, data: { revokedAt: new Date() } });
    await tx.memberBot.updateMany({ where: { ownerId: id }, data: { active: false, allowMemberChat: false, allowContent: false } });
    await writeAudit(tx, { actor: 'WARD', action: 'account.erase', entity: 'User', entityId: id });
    return null;
  }, { timeout: 20_000 });
