import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import test from 'node:test';

const database = process.env.MORNEVEN_BOT_TEST_DATABASE_URL;

test('system rosters, unread counts and moderation badges track current permissions', { skip: !database }, async () => {
  process.env.DATABASE_URL = database;
  const { prisma } = await import('../../config/prisma.js');
  const { reconcileAutoMemberships } = await import('../chat/service.js');
  const { canReviewManagementRequest, getChatUnreadCounts, getManagementPendingCount } = await import('./badges.js');
  const rollback = new Error('discard test fixtures');
  try {
    await assert.rejects(prisma.$transaction(async tx => {
      const name = randomUUID();
      const user = await tx.user.create({ data: {
        username: name, email: name + '@example.invalid', passwordHash: 'fixture', track: 'field', level: 4
      } });
      const bot = await tx.user.create({ data: {
        username: 'bot-' + name, email: 'bot-' + name + '@example.invalid', passwordHash: 'fixture', isBot: true
      } });
      const team = await tx.team.create({ data: {
        name, leader: name, members: [name, bot.username], track: 'field', cycleYear: 2026
      } });
      const sync = () => reconcileAutoMemberships(tx, { emit: false });
      const member = (conversationId: string) => tx.chatConversationMember.findUniqueOrThrow({
        where: { conversationId_username: { conversationId, username: name } }
      });
      await sync();
      assert.equal((await member('conv-institute')).status, 'active');
      assert.equal((await member('conv-div-field')).status, 'active');
      assert.equal((await member('conv-div-mechanic')).status, 'removed');
      assert.equal((await member('conv-team-' + team.id)).status, 'active');
      assert.equal(await tx.chatConversationMember.count({ where: { username: bot.username } }), 0);
      const room = await tx.chatConversation.create({ data: {
        name, kind: 'group', createdBy: name, members: { create: { username: name } }
      } });
      const cutoff = new Date('2026-01-01T00:00:00Z');
      const later = new Date(cutoff.getTime() + 1000);
      await tx.chatReadState.create({ data: { conversationId: room.id, username: name, lastReadAt: cutoff } });
      await tx.chatMessage.createMany({ data: [
        { author: bot.username, createdAt: cutoff }, { author: name, createdAt: later },
        { author: bot.username, createdAt: later, system: true }, { author: bot.username, createdAt: later }
      ].map(message => ({ ...message, conversationId: room.id })) });
      const counts = await getChatUnreadCounts(user, tx);
      assert.equal(counts[room.id], 1);
      assert.equal(counts['conv-team-' + team.id], 0);
      assert.equal(counts['conv-div-mechanic'], undefined);
      await tx.chatReadState.deleteMany({ where: { conversationId: room.id } });
      assert.equal((await getChatUnreadCounts(user, tx))[room.id], 2);
      await tx.chatConversationMember.updateMany({ where: { username: name, conversationId: room.id }, data: { status: 'removed' } });
      assert.equal((await getChatUnreadCounts(user, tx))[room.id], undefined);

      await tx.managementRequest.createMany({ data: [
        { kind: 'standard' }, { kind: 'transfer', payload: { targetTrack: 'field' } },
        { kind: 'transfer', payload: { targetTrack: 'mechanic' } }, { kind: 'executive_promotion' },
        { kind: 'standard', requester: name }, { kind: 'standard', status: 'approved' }
      ].map(request => ({ requester: bot.username, requesterTrack: 'field', requesterLevel: 3, reason: name, ...request })) });
      const requests = await tx.managementRequest.findMany();
      for (const level of [3, 4, 5, 6, 7]) {
        const viewer = { ...user, level };
        assert.equal(await getManagementPendingCount(viewer, tx), requests.filter(request => canReviewManagementRequest(request, viewer)).length);
      }
      await tx.user.update({ where: { id: user.id }, data: { level: 7 } });
      await sync();
      assert.equal((await member('conv-div-mechanic')).role, 'admin');
      assert.equal((await member('conv-div-mechanic')).status, 'active');
      await tx.user.update({ where: { id: user.id }, data: { accountStatus: 'suspended' } });
      await sync();
      assert.equal(await tx.chatConversationMember.count({ where: { username: name, status: 'active' } }), 0);
      throw rollback;
    }, { timeout: 15000 }), error => error === rollback);
  } finally {
    await prisma.$disconnect();
  }
});
