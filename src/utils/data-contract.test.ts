import assert from 'node:assert/strict';
import test from 'node:test';

process.env.DATABASE_URL ??= 'postgresql://user:pass@localhost:5432/morneven_test';
process.env.JWT_ACCESS_SECRET ??= 'test-access-secret-at-least-16';
process.env.JWT_REFRESH_SECRET ??= 'test-refresh-secret-at-least-16';
process.env.S3_ENDPOINT = 'http://localhost:9000';

test('migration dataset validation accepts legacy runtime tables as empty', async () => {
  const { assertMigrationDatasetShape, MIGRATION_TABLES } = await import('./data-contract.js');
  const complete = Object.fromEntries(MIGRATION_TABLES.map((table) => [table.key, []]));
  assert.doesNotThrow(() => assertMigrationDatasetShape(complete));

  const legacy: Record<string, unknown> = { ...complete };
  delete legacy.scheduledTasks;
  delete legacy.scheduledTaskRuns;
  delete legacy.runtimeControlStates;
  delete legacy.memberBots;
  delete legacy.contentAuthorship;
  delete legacy.projectWorkspaces;
  delete legacy.mapAtlasRevisions;
  assert.doesNotThrow(() => assertMigrationDatasetShape(legacy));
  assert.throws(() => assertMigrationDatasetShape({ ...legacy, memberBots: {} }), /memberBots/);

  const incomplete: Record<string, unknown> = { ...complete };
  delete incomplete.users;
  assert.throws(
    () => assertMigrationDatasetShape(incomplete),
    /users/
  );
});

test('restore preparation disables schedules and clears transient runtime state', async () => {
  const { MIGRATION_TABLES, prepareMigrationDatasetForRestore } = await import('./data-contract.js');
  const source = Object.fromEntries(MIGRATION_TABLES.map((table) => [table.key, []])) as Record<string, any[]>;
  source.extractionJobs = [{ id: 'extraction-1' }];
  source.botManagerBackupJobs = [{ id: 'manager-backup-1' }];
  source.scheduledTasks = [{
    id: 'task-1',
    enabled: true,
    nextRunAt: new Date('2026-07-20T00:00:00.000Z'),
    lastStatus: 'completed',
    lastError: 'old error',
    leaseOwner: 'worker-1',
    leaseUntil: new Date('2026-07-16T01:00:00.000Z')
  }];
  source.scheduledTaskRuns = [{ id: 'run-1' }];
  source.runtimeControlStates = [{
    id: 'global',
    frozen: true,
    frozenAt: new Date('2026-07-16T00:00:00.000Z'),
    reason: 'freeze',
    updatedBy: 'author'
  }];

  const prepared = prepareMigrationDatasetForRestore(source);

  assert.deepEqual(prepared.extractionJobs, []);
  assert.deepEqual(prepared.botManagerBackupJobs, []);
  assert.deepEqual(prepared.scheduledTaskRuns, []);
  assert.equal(prepared.scheduledTasks[0]?.enabled, false);
  assert.equal(prepared.scheduledTasks[0]?.nextRunAt, null);
  assert.equal(prepared.scheduledTasks[0]?.lastStatus, 'restored-disabled');
  assert.equal(prepared.scheduledTasks[0]?.leaseOwner, null);
  assert.equal(prepared.runtimeControlStates[0]?.frozen, false);
  assert.equal(prepared.runtimeControlStates[0]?.frozenAt, null);
  assert.equal(prepared.runtimeControlStates[0]?.updatedBy, 'restore');
  assert.equal(source.scheduledTasks[0]?.enabled, true);
  assert.equal(source.runtimeControlStates[0]?.frozen, true);
});

test('restore preparation migrates legacy provider credentials into default accounts', async () => {
  const { MIGRATION_TABLES, prepareMigrationDatasetForRestore } = await import('./data-contract.js');
  const source = Object.fromEntries(MIGRATION_TABLES
    .filter((table) => table.key !== 'botManagerProviderAccounts')
    .map((table) => [table.key, []])) as Record<string, any[]>;
  source.botManagerCredentials = [{
    id: 'credential-openai',
    provider: 'openai',
    encryptedValue: 'encrypted-openai',
    keyPreview: 'sk-***',
    metadata: { modelId: 'gpt-4.1-mini' },
    createdAt: '2026-08-17T00:00:00.000Z',
    updatedAt: '2026-08-17T00:00:00.000Z'
  }];
  const prepared = prepareMigrationDatasetForRestore(source);
  assert.equal(prepared.botManagerProviderAccounts.length, 1);
  assert.equal(prepared.botManagerProviderAccounts[0]?.provider, 'openai');
  assert.equal(prepared.botManagerProviderAccounts[0]?.name, 'default');
  assert.equal(prepared.botManagerProviderAccounts[0]?.isActive, true);
});

test('older chat histories get deterministic cursors without renumbering valid rooms', async () => {
  const { MIGRATION_TABLES, prepareMigrationDatasetForRestore } = await import('./data-contract.js');
  const source: Record<string, unknown> = Object.fromEntries(MIGRATION_TABLES.map(({ key }) => [key, []]));
  source.chatConversations = [
    { id: 'legacy', lastServerSequence: 1 },
    { id: 'current', lastServerSequence: 10 },
    { id: 'stale-counter', lastServerSequence: 1 }
  ];
  const createdAt = '2026-08-15T12:00:00.000Z';
  const messages = [
    { id: 'b', conversationId: 'legacy', createdAt, serverSequence: 0 },
    { id: 'a', conversationId: 'legacy', createdAt },
    { id: 'c', conversationId: 'legacy', createdAt, serverSequence: 1 },
    { id: 'd', conversationId: 'current', createdAt, serverSequence: 7 },
    { id: 'e', conversationId: 'stale-counter', createdAt, serverSequence: 4 }
  ];
  source.chatMessages = messages;

  const prepared = prepareMigrationDatasetForRestore(source);
  assert.deepEqual(prepared.chatMessages.map(({ serverSequence }) => serverSequence), [2, 1, 3, 7, 4]);
  assert.deepEqual(prepared.chatConversations.map(({ lastServerSequence }) => lastServerSequence), [3, 10, 4]);
  assert.equal(messages[0].serverSequence, 0);
  assert.deepEqual(prepareMigrationDatasetForRestore(prepared), prepared);
});


test('backup covers every Prisma model and preserves legacy compatibility', async () => {
  const { assertMigrationTableCoverage, MIGRATION_TABLES, prepareMigrationDatasetForRestore } = await import('./data-contract.js');
  assert.doesNotThrow(assertMigrationTableCoverage);
  const added = ['memberBotRuntimePairings', 'memberBotApiTokens', 'memberBotApiActions', 'memberBotConnections', 'memberBotRuns', 'memberBotActions', 'syncChanges'];
  const legacy = Object.fromEntries(MIGRATION_TABLES.filter(t => !added.includes(t.key)).map(t => [t.key, []]));
  const restored = prepareMigrationDatasetForRestore(legacy);
  for (const key of added) assert.deepEqual((restored as any)[key], []);
  const removed = MIGRATION_TABLES.pop()!;
  try { assert.throws(assertMigrationTableCoverage, /coverage incomplete/); }
  finally { MIGRATION_TABLES.push(removed); }
});
