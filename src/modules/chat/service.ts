import { AccountStatus, Track, type Prisma } from '@prisma/client';
import { prisma } from '../../config/prisma.js';
import { emitToUsers } from '../../realtime/events.js';

const tracks = [Track.executive, Track.field, Track.mechanic, Track.logistics];

type ChatDb = any;
type SyncOptions = { emit?: boolean };

const serializeSystemConversation = (conversation: any) => ({
  id: conversation.id,
  kind: conversation.kind,
  name: conversation.name,
  members: (conversation.members ?? []).map((member: any) => ({
    username: member.username,
    role: member.role,
    status: member.status,
    invitedBy: member.invitedBy ?? undefined,
    joinedAt: member.joinedAt.toISOString()
  })),
  source: conversation.source ?? undefined,
  systemManaged: conversation.systemManaged,
  createdBy: conversation.createdBy,
  createdAt: conversation.createdAt.toISOString()
});

const emitSystemConversationChange = async (
  db: ChatDb,
  conversationId: string,
  event: 'chat.conversation.created' | 'chat.conversation.updated',
  extraRecipients: string[] = []
) => {
  const conversation = await db.chatConversation.findUnique({
    where: { id: conversationId },
    include: { members: true }
  });
  if (!conversation) return;
  const recipients = [
    ...new Set([
      ...conversation.members.filter((member: any) => member.status === 'active').map((member: any) => member.username),
      ...extraRecipients
    ])
  ];
  if (recipients.length) emitToUsers(recipients, event, serializeSystemConversation(conversation));
};

const upsertSystemConversation = async (
  db: ChatDb,
  id: string,
  data: { kind: string; name: string; source: Record<string, unknown> }
) => {
  const existing = await db.chatConversation.findUnique({ where: { id } });
  if (!existing) {
    return {
      conversation: await db.chatConversation.upsert({
        where: { id },
        update: {},
        create: {
          id,
          kind: data.kind,
          name: data.name,
          source: data.source,
          systemManaged: true,
          createdBy: 'system'
        }
      }),
      created: true,
      changed: true
    };
  }

  const shouldUpdate = existing.name !== data.name || existing.kind !== data.kind || !existing.systemManaged;
  const conversation = shouldUpdate
    ? await db.chatConversation.update({
        where: { id },
        data: { kind: data.kind, name: data.name, source: data.source, systemManaged: true, createdBy: existing.createdBy ?? 'system' }
      })
    : existing;
  return { conversation, created: false, changed: shouldUpdate };
};

const upsertMember = async (
  db: ChatDb,
  conversationId: string,
  username: string,
  role = 'member',
  status = 'active',
  invitedBy?: string | null
) => {
  const existing = await db.chatConversationMember.findUnique({
    where: { conversationId_username: { conversationId, username } }
  });
  if (!existing) {
    await db.chatConversationMember.create({ data: { conversationId, username, role, status, invitedBy } });
    return true;
  }

  const changed = existing.role !== role || existing.status !== status || existing.invitedBy !== (invitedBy ?? null);
  if (changed) {
    await db.chatConversationMember.update({
      where: { id: existing.id },
      data: { role, status, invitedBy }
    });
  }
  return changed;
};

const divisionStatus = (level: number, userTrack: Track, division: Track) =>
  level >= 7 || (level >= 1 && userTrack === division) ? 'active' : 'removed';

export const ensureInstituteConversation = async (db: ChatDb = prisma, options: SyncOptions = {}) => {
  const result = await upsertSystemConversation(db, 'conv-institute', {
    kind: 'institute',
    name: 'Institute - All Personnel',
    source: { institute: true }
  });
  if (options.emit !== false && result.created) {
    await emitSystemConversationChange(db, result.conversation.id, 'chat.conversation.created');
  }
  return result.conversation;
};

export const ensureInstituteMembership = async (
  username: string,
  level = 1,
  db: ChatDb = prisma,
  options: SyncOptions = {}
) => {
  const conversation = await ensureInstituteConversation(db, { emit: options.emit });
  const status = level >= 1 ? 'active' : 'removed';
  const changed = await upsertMember(db, conversation.id, username, 'member', status);
  if (options.emit !== false && changed) {
    await emitSystemConversationChange(db, conversation.id, 'chat.conversation.updated', [username]);
  }
  return conversation;
};

export const syncDivisionMembership = async (
  username: string,
  track: Track,
  level = 1,
  db: ChatDb = prisma,
  options: SyncOptions = {}
) => {
  for (const divisionTrack of tracks) {
    const conversationId = `conv-div-${divisionTrack}`;
    const result = await upsertSystemConversation(db, conversationId, {
        kind: 'division',
        name: `Division - ${divisionTrack.toUpperCase()}`,
        source: { track: divisionTrack }
    });

    const changed = await upsertMember(db, conversationId, username, level >= 7 ? 'admin' : 'member', divisionStatus(level, track, divisionTrack));
    if (options.emit !== false && (result.created || result.changed || changed)) {
      await emitSystemConversationChange(
        db,
        conversationId,
        result.created ? 'chat.conversation.created' : 'chat.conversation.updated',
        [username]
      );
    }
  }
};

export const syncTeamGroup = async (
  teamId: string,
  teamName: string,
  members: string[],
  db: ChatDb = prisma,
  options: SyncOptions = {}
) => {
  const conversationId = `conv-team-${teamId}`;
  const result = await upsertSystemConversation(db, conversationId, {
      kind: 'team',
      name: `Team - ${teamName}`,
      source: { teamId }
  });

  const uniqueMembers = [...new Set(members.filter(Boolean))];
  let changed = result.created || result.changed;
  for (const username of uniqueMembers) {
    changed = (await upsertMember(db, result.conversation.id, username, 'member', 'active')) || changed;
  }

  const removedMembers = await db.chatConversationMember.findMany({
    where: { conversationId, username: { notIn: uniqueMembers }, status: { not: 'removed' } },
    select: { username: true }
  });
  if (removedMembers.length) {
    await db.chatConversationMember.updateMany({
      where: { conversationId, username: { notIn: uniqueMembers } },
      data: { status: 'removed' }
    });
    changed = true;
  }

  if (options.emit !== false && changed) {
    await emitSystemConversationChange(
      db,
      conversationId,
      result.created ? 'chat.conversation.created' : 'chat.conversation.updated',
      removedMembers.map((member: { username: string }) => member.username)
    );
  }

  return result.conversation;
};

export const revokeConversationAccessForUser = async (
  username: string,
  db: ChatDb = prisma,
  options: SyncOptions = {}
) => {
  const memberships = await db.chatConversationMember.findMany({
    where: {
      username,
      status: { in: ['active', 'invited'] },
      conversation: { systemManaged: false }
    },
    select: { conversationId: true }
  });
  if (!memberships.length) return;

  await db.chatConversationMember.updateMany({
    where: {
      username,
      status: { in: ['active', 'invited'] },
      conversation: { systemManaged: false }
    },
    data: { status: 'removed' }
  });

  if (options.emit === false) return;

  for (const conversationId of [...new Set(memberships.map((membership: { conversationId: string }) => membership.conversationId))]) {
    const conversation = await db.chatConversation.findUnique({
      where: { id: conversationId },
      include: { members: true }
    });
    if (!conversation) continue;
    const recipients = [
      ...new Set([
        ...conversation.members.filter((member: any) => member.status === 'active').map((member: any) => member.username),
        username
      ])
    ];
    if (recipients.length) {
      emitToUsers(recipients, 'chat.conversation.updated', { conversationId, invalidated: true });
    }
  }
};

type RosterMember = { username: string; role: string; status: string };

// Compare and repair one system room at a time. Ordinary conversation reads
// now check each room in one read instead of looking up every user separately.
async function reconcileRoom(db: Prisma.TransactionClient, id: string, data: { kind: string; name: string; source: Record<string, unknown> },
  desired: RosterMember[], removeUnlisted: boolean, options: SyncOptions) {
  const room = await upsertSystemConversation(db, id, data);
  const members = await db.chatConversationMember.findMany({
    where: { conversationId: id }, select: { username: true, role: true, status: true },
  });
  const existing = new Map(members.map(member => [member.username, member]));
  const additions: Prisma.ChatConversationMemberCreateManyInput[] = [];
  const updates = new Map<string, { role: string; status: string; names: string[] }>();
  const affected: string[] = [];
  for (const member of desired) {
    const current = existing.get(member.username);
    existing.delete(member.username);
    if (current?.role === member.role && current.status === member.status) continue;
    affected.push(member.username);
    if (!current) {
      additions.push({ conversationId: id, ...member });
    } else {
      const key = member.role + '/' + member.status;
      const group = updates.get(key) ?? { role: member.role, status: member.status, names: [] };
      group.names.push(member.username);
      updates.set(key, group);
    }
  }
  if (additions.length) await db.chatConversationMember.createMany({ data: additions, skipDuplicates: true });
  for (const { role, status, names } of updates.values()) {
    await db.chatConversationMember.updateMany({ where: { conversationId: id, username: { in: names } }, data: { role, status } });
  }
  if (removeUnlisted) {
    const removed = [...existing.values()].filter(member => member.status !== 'removed').map(member => member.username);
    if (removed.length) {
      await db.chatConversationMember.updateMany({ where: { conversationId: id, username: { in: removed } }, data: { status: 'removed' } });
      for (const name of removed) affected.push(name);
    }
  }
  if (options.emit !== false && (room.changed || affected.length)) {
    await emitSystemConversationChange(db, id, room.created ? 'chat.conversation.created' : 'chat.conversation.updated', affected);
  }
}

export const reconcileAutoMemberships = async (db: Prisma.TransactionClient = prisma, options: SyncOptions = {}) => {
  const [users, teams] = await Promise.all([
    db.user.findMany({ where: { isBot: false }, select: { username: true, track: true, level: true, accountStatus: true } }),
    db.team.findMany({ select: { id: true, name: true, leader: true, members: true } }),
  ]);
  const personnel = users.map(user => ({ ...user, level: user.accountStatus === AccountStatus.active ? user.level : 0 }));
  const active = new Set(personnel.filter(user => user.level >= 1).map(user => user.username));
  await reconcileRoom(db, 'conv-institute', { kind: 'institute', name: 'Institute - All Personnel', source: { institute: true } },
    personnel.map(user => ({ username: user.username, role: 'member', status: active.has(user.username) ? 'active' : 'removed' })), true, options);
  if (personnel.length) {
    for (const division of tracks) {
      await reconcileRoom(db, 'conv-div-' + division, { kind: 'division', name: 'Division - ' + division.toUpperCase(), source: { track: division } },
        personnel.map(user => ({ username: user.username, role: user.level >= 7 ? 'admin' : 'member', status: divisionStatus(user.level, user.track, division) })), false, options);
    }
  }
  for (const team of teams) {
    const names = new Set([team.leader, ...(Array.isArray(team.members) ? team.members : [])]);
    const members = [...names].filter((name): name is string => typeof name === 'string' && active.has(name));
    await reconcileRoom(db, 'conv-team-' + team.id, { kind: 'team', name: 'Team - ' + team.name, source: { teamId: team.id } },
      members.map(username => ({ username, role: 'member', status: 'active' })), true, options);
  }
};
