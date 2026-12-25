import { EntityType, Prisma } from '@prisma/client';
import { prisma } from '../config/prisma.js';
import {
  serializeGalleryItem,
  serializeLoreItem,
  serializeNewsItem,
  serializeProject,
  serializeUser
} from './serializers.js';
import { collectReferencedStoragePaths } from './storage-cleanup.js';

const passwordResetRequestModel = (prisma as any).passwordResetRequest as {
  findMany: (args?: Record<string, unknown>) => Promise<any[]>;
  count: () => Promise<number>;
};

const activeArtifactWhere = () => ({ expiresAt: { gt: new Date() } });

export type ExportSnapshot = {
  characters: ReturnType<typeof serializeLoreItem>[];
  creatures: ReturnType<typeof serializeLoreItem>[];
  places: ReturnType<typeof serializeLoreItem>[];
  projects: ReturnType<typeof serializeProject>[];
  technology: ReturnType<typeof serializeLoreItem>[];
  events: ReturnType<typeof serializeLoreItem>[];
  others: ReturnType<typeof serializeLoreItem>[];
  gallery: ReturnType<typeof serializeGalleryItem>[];
  news: Array<{
    id: string;
    text: string;
    date: string;
    createdAt: string;
    hasDetail: boolean;
    thumbnail?: string;
    body?: string;
    attachments: Array<{ type: 'image' | 'video' | 'link'; url: string; caption?: string }>;
  }>;
  personnel: ReturnType<typeof serializeUser>[];
  passwordResetRequests: Array<{
    id: string;
    email: string;
    username: string;
    identityProof: string;
    status: string;
    reviewNote?: string;
    reviewedBy?: string;
    newPasswordHash: string;
    createdAt: string;
    updatedAt: string;
    reviewedAt?: string;
    completedAt?: string;
  }>;
  personnelReports: Array<{
    id: string;
    reporterUsername: string;
    targetUsername: string;
    category: string;
    details: string;
    status: string;
    resolutionAction?: string;
    resolutionNote?: string;
    resolvedByUsername?: string;
    createdAt: string;
    updatedAt: string;
    resolvedAt?: string;
  }>;
  contentMetrics: Awaited<ReturnType<typeof prisma.contentMetric.findMany>>;
  contentViewEvents: Awaited<ReturnType<typeof prisma.contentViewEvent.findMany>>;
  siteVisitEvents: Awaited<ReturnType<typeof prisma.siteVisitEvent.findMany>>;
  contentReactions: Awaited<ReturnType<typeof prisma.contentReaction.findMany>>;
  map: {
    mapImage: string;
    markers: Awaited<ReturnType<typeof prisma.mapMarker.findMany>>;
  };
  botManager: {
    providerAccounts: Awaited<ReturnType<typeof prisma.botManagerProviderAccount.findMany>>;
    credentials: Awaited<ReturnType<typeof prisma.botManagerCredential.findMany>>;
    openRouterProfiles: Awaited<ReturnType<typeof prisma.botManagerOpenRouterProfile.findMany>>;
    analyticsCredentials: Awaited<ReturnType<typeof prisma.botManagerProviderAnalyticsCredential.findMany>>;
    usageEvents: Awaited<ReturnType<typeof prisma.botManagerProviderUsageEvent.findMany>>;
    backupJobs: Awaited<ReturnType<typeof prisma.botManagerBackupJob.findMany>>;
    generalConfig: Awaited<ReturnType<typeof prisma.botManagerGeneralConfig.findMany>>;
    identities: Awaited<ReturnType<typeof prisma.botManagerIdentity.findMany>>;
    files: Awaited<ReturnType<typeof prisma.botManagerIdentityFile.findMany>>;
  };
};

export type MigrationDataset = {
  syncChanges: Array<Omit<Awaited<ReturnType<typeof prisma.syncChange.findMany>>[number], 'sequence'> & { sequence: string }>;
  memberBotActions: Awaited<ReturnType<typeof prisma.memberBotAction.findMany>>;
  memberBotRuns: Awaited<ReturnType<typeof prisma.memberBotRun.findMany>>;
  memberBotConnections: Awaited<ReturnType<typeof prisma.memberBotConnection.findMany>>;
  memberBotApiActions: Awaited<ReturnType<typeof prisma.memberBotApiAction.findMany>>;
  memberBotApiTokens: Awaited<ReturnType<typeof prisma.memberBotApiToken.findMany>>;
  memberBotRuntimePairings: Awaited<ReturnType<typeof prisma.memberBotRuntimePairing.findMany>>;
  users: Awaited<ReturnType<typeof prisma.user.findMany>>;
  memberBots: Awaited<ReturnType<typeof prisma.memberBot.findMany>>;
  passwordResetRequests: any[];
  commandCenterSettings: Awaited<ReturnType<typeof prisma.commandCenterSettings.findMany>>;
  botManagerProviderAccounts: Awaited<ReturnType<typeof prisma.botManagerProviderAccount.findMany>>;
  botManagerCredentials: Awaited<ReturnType<typeof prisma.botManagerCredential.findMany>>;
  botManagerOpenRouterProfiles: Awaited<ReturnType<typeof prisma.botManagerOpenRouterProfile.findMany>>;
  botManagerProviderAnalyticsCredentials: Awaited<ReturnType<typeof prisma.botManagerProviderAnalyticsCredential.findMany>>;
  botManagerProviderUsageEvents: Awaited<ReturnType<typeof prisma.botManagerProviderUsageEvent.findMany>>;
  botManagerBackupJobs: Awaited<ReturnType<typeof prisma.botManagerBackupJob.findMany>>;
  botManagerGeneralConfigs: Awaited<ReturnType<typeof prisma.botManagerGeneralConfig.findMany>>;
  botManagerIdentities: Awaited<ReturnType<typeof prisma.botManagerIdentity.findMany>>;
  botManagerIdentityFiles: Awaited<ReturnType<typeof prisma.botManagerIdentityFile.findMany>>;
  securitySessions: Awaited<ReturnType<typeof prisma.securitySession.findMany>>;
  siteVisitEvents: Awaited<ReturnType<typeof prisma.siteVisitEvent.findMany>>;
  refreshTokens: Awaited<ReturnType<typeof prisma.refreshToken.findMany>>;
  projects: Awaited<ReturnType<typeof prisma.project.findMany>>;
  contentLayouts: Awaited<ReturnType<typeof prisma.contentLayout.findMany>>;
  contentAuthorship: Awaited<ReturnType<typeof prisma.contentAuthorship.findMany>>;
  projectWorkspaces: Awaited<ReturnType<typeof prisma.projectWorkspace.findMany>>;
  projectWorkspaceRevisions: Awaited<ReturnType<typeof prisma.projectWorkspaceRevision.findMany>>;
  projectWorkspaceComments: Awaited<ReturnType<typeof prisma.projectWorkspaceComment.findMany>>;
  projectPatches: Awaited<ReturnType<typeof prisma.projectPatch.findMany>>;
  news: Awaited<ReturnType<typeof prisma.news.findMany>>;
  newsAttachments: Awaited<ReturnType<typeof prisma.newsAttachment.findMany>>;
  loreItems: Awaited<ReturnType<typeof prisma.loreItem.findMany>>;
  entityDocs: Awaited<ReturnType<typeof prisma.entityDoc.findMany>>;
  galleryItems: Awaited<ReturnType<typeof prisma.galleryItem.findMany>>;
  galleryTags: Awaited<ReturnType<typeof prisma.galleryTag.findMany>>;
  mapImages: Awaited<ReturnType<typeof prisma.mapImage.findMany>>;
  mapMarkers: Awaited<ReturnType<typeof prisma.mapMarker.findMany>>;
  mapAtlasRevisions: Awaited<ReturnType<typeof prisma.mapAtlasRevision.findMany>>;
  comments: Awaited<ReturnType<typeof prisma.comment.findMany>>;
  replies: Awaited<ReturnType<typeof prisma.reply.findMany>>;
  mentions: Awaited<ReturnType<typeof prisma.mention.findMany>>;
  contentMetrics: Awaited<ReturnType<typeof prisma.contentMetric.findMany>>;
  contentViewEvents: Awaited<ReturnType<typeof prisma.contentViewEvent.findMany>>;
  contentReactions: Awaited<ReturnType<typeof prisma.contentReaction.findMany>>;
  managementRequests: Awaited<ReturnType<typeof prisma.managementRequest.findMany>>;
  teams: Awaited<ReturnType<typeof prisma.team.findMany>>;
  quotaRecords: Awaited<ReturnType<typeof prisma.quotaRecord.findMany>>;
  notifications: Awaited<ReturnType<typeof prisma.notification.findMany>>;
  notificationReads: Awaited<ReturnType<typeof prisma.notificationRead.findMany>>;
  chatConversations: Awaited<ReturnType<typeof prisma.chatConversation.findMany>>;
  chatConversationMembers: Awaited<ReturnType<typeof prisma.chatConversationMember.findMany>>;
  chatMessages: Awaited<ReturnType<typeof prisma.chatMessage.findMany>>;
  chatReadStates: Awaited<ReturnType<typeof prisma.chatReadState.findMany>>;
  extractionJobs: Awaited<ReturnType<typeof prisma.extractionJob.findMany>>;
  scheduledTasks: Awaited<ReturnType<typeof prisma.scheduledTask.findMany>>;
  scheduledTaskRuns: Awaited<ReturnType<typeof prisma.scheduledTaskRun.findMany>>;
  runtimeControlStates: Awaited<ReturnType<typeof prisma.runtimeControlState.findMany>>;
  auditLogs: Awaited<ReturnType<typeof prisma.auditLog.findMany>>;
  securityEvents: Awaited<ReturnType<typeof prisma.securityEvent.findMany>>;
  securityBlocks: Awaited<ReturnType<typeof prisma.securityBlock.findMany>>;
  securityPolicies: Awaited<ReturnType<typeof prisma.securityPolicy.findMany>>;
  fileScanRecords: Awaited<ReturnType<typeof prisma.fileScanRecord.findMany>>;
  personnelReports: Awaited<ReturnType<typeof prisma.personnelReport.findMany>>;
};

export type MigrationPayload = {
  version: 1;
  exportedAt: string;
  source: {
    assetEndpoint: string;
  };
  dataset: MigrationDataset;
  assets: Array<{ objectPath: string }>;
  summary: {
    tables: Record<string, number>;
    assetCount: number;
  };
};

export type MigrationVerification = {
  tables: Record<string, number>;
  assetCount: number;
  uploadedAssetCount: number;
  failedAssets: Array<{ objectPath: string; error: string }>;
  skippedAssets?: Array<{ objectPath: string; reason: string }>;
};

type MigrationTableKey = keyof MigrationDataset;

// These tables were added after older backups were produced. A missing table
// means that the older backup had no data for that feature.
const LEGACY_EMPTY_TABLE_KEYS = new Set<MigrationTableKey>([
  'memberBotRuntimePairings',
  'memberBotApiTokens',
  'memberBotApiActions',
  'memberBotConnections',
  'memberBotRuns',
  'memberBotActions',
  'syncChanges',
  'memberBots',
  'botManagerProviderAccounts',
  'scheduledTasks',
  'scheduledTaskRuns',
  'runtimeControlStates',
  'contentLayouts',
  'contentAuthorship',
  'mapAtlasRevisions',
  'projectWorkspaces',
  'projectWorkspaceRevisions',
  'projectWorkspaceComments'
]);

type MigrationTableContract = {
  key: MigrationTableKey;
  sqlTable: string;
  findMany: () => Promise<any[]>;
  count: () => Promise<number>;
  deleteMany: (tx: Prisma.TransactionClient) => Promise<unknown>;
  createMany: (tx: Prisma.TransactionClient, rows: any[]) => Promise<{ count: number }>;
};

export const MIGRATION_TABLES: MigrationTableContract[] = [
  { key: 'users', sqlTable: 'User', findMany: () => prisma.user.findMany(), count: () => prisma.user.count(), deleteMany: (tx) => tx.user.deleteMany(), createMany: (tx, rows) => tx.user.createMany({ data: rows }) },
  { key: 'memberBots', sqlTable: 'MemberBot', findMany: () => prisma.memberBot.findMany(), count: () => prisma.memberBot.count(), deleteMany: (tx) => tx.memberBot.deleteMany(), createMany: (tx, rows) => tx.memberBot.createMany({ data: rows }) },
  { key: 'memberBotRuntimePairings', sqlTable: 'MemberBotRuntimePairing', findMany: () => prisma.memberBotRuntimePairing.findMany(), count: () => prisma.memberBotRuntimePairing.count(), deleteMany: (tx) => tx.memberBotRuntimePairing.deleteMany(), createMany: (tx, rows) => tx.memberBotRuntimePairing.createMany({ data: rows }) },
  { key: 'memberBotApiTokens', sqlTable: 'MemberBotApiToken', findMany: () => prisma.memberBotApiToken.findMany(), count: () => prisma.memberBotApiToken.count(), deleteMany: (tx) => tx.memberBotApiToken.deleteMany(), createMany: (tx, rows) => tx.memberBotApiToken.createMany({ data: rows }) },
  { key: 'memberBotApiActions', sqlTable: 'MemberBotApiAction', findMany: () => prisma.memberBotApiAction.findMany(), count: () => prisma.memberBotApiAction.count(), deleteMany: (tx) => tx.memberBotApiAction.deleteMany(), createMany: (tx, rows) => tx.memberBotApiAction.createMany({ data: rows }) },
  { key: 'memberBotConnections', sqlTable: 'MemberBotConnection', findMany: () => prisma.memberBotConnection.findMany(), count: () => prisma.memberBotConnection.count(), deleteMany: (tx) => tx.memberBotConnection.deleteMany(), createMany: (tx, rows) => tx.memberBotConnection.createMany({ data: rows }) },
  { key: 'memberBotRuns', sqlTable: 'MemberBotRun', findMany: () => prisma.memberBotRun.findMany(), count: () => prisma.memberBotRun.count(), deleteMany: (tx) => tx.memberBotRun.deleteMany(), createMany: (tx, rows) => tx.memberBotRun.createMany({ data: rows }) },
  { key: 'memberBotActions', sqlTable: 'MemberBotAction', findMany: () => prisma.memberBotAction.findMany(), count: () => prisma.memberBotAction.count(), deleteMany: (tx) => tx.memberBotAction.deleteMany(), createMany: (tx, rows) => tx.memberBotAction.createMany({ data: rows }) },
  { key: 'syncChanges', sqlTable: 'SyncChange', findMany: () => prisma.syncChange.findMany().then(rows => rows.map(row => ({ ...row, sequence: row.sequence.toString() }))), count: () => prisma.syncChange.count(), deleteMany: (tx) => tx.syncChange.deleteMany(), createMany: (tx, rows) => tx.syncChange.createMany({ data: rows.map(row => ({ ...row, sequence: BigInt(row.sequence) })) }) },
  { key: 'securitySessions', sqlTable: 'SecuritySession', findMany: () => prisma.securitySession.findMany(), count: () => prisma.securitySession.count(), deleteMany: (tx) => tx.securitySession.deleteMany(), createMany: (tx, rows) => tx.securitySession.createMany({ data: rows }) },
  { key: 'siteVisitEvents', sqlTable: 'SiteVisitEvent', findMany: () => prisma.siteVisitEvent.findMany(), count: () => prisma.siteVisitEvent.count(), deleteMany: (tx) => tx.siteVisitEvent.deleteMany(), createMany: (tx, rows) => tx.siteVisitEvent.createMany({ data: rows }) },
  { key: 'passwordResetRequests', sqlTable: 'PasswordResetRequest', findMany: () => passwordResetRequestModel.findMany(), count: () => passwordResetRequestModel.count(), deleteMany: (tx) => (tx as any).passwordResetRequest.deleteMany(), createMany: (tx, rows) => (tx as any).passwordResetRequest.createMany({ data: rows }) },
  { key: 'commandCenterSettings', sqlTable: 'CommandCenterSettings', findMany: () => prisma.commandCenterSettings.findMany(), count: () => prisma.commandCenterSettings.count(), deleteMany: (tx) => tx.commandCenterSettings.deleteMany(), createMany: (tx, rows) => tx.commandCenterSettings.createMany({ data: rows }) },
  { key: 'botManagerProviderAccounts', sqlTable: 'BotManagerProviderAccount', findMany: () => prisma.botManagerProviderAccount.findMany(), count: () => prisma.botManagerProviderAccount.count(), deleteMany: (tx) => tx.botManagerProviderAccount.deleteMany(), createMany: (tx, rows) => tx.botManagerProviderAccount.createMany({ data: rows }) },
  { key: 'botManagerCredentials', sqlTable: 'BotManagerCredential', findMany: () => prisma.botManagerCredential.findMany(), count: () => prisma.botManagerCredential.count(), deleteMany: (tx) => tx.botManagerCredential.deleteMany(), createMany: (tx, rows) => tx.botManagerCredential.createMany({ data: rows }) },
  { key: 'botManagerOpenRouterProfiles', sqlTable: 'BotManagerOpenRouterProfile', findMany: () => prisma.botManagerOpenRouterProfile.findMany(), count: () => prisma.botManagerOpenRouterProfile.count(), deleteMany: (tx) => tx.botManagerOpenRouterProfile.deleteMany(), createMany: (tx, rows) => tx.botManagerOpenRouterProfile.createMany({ data: rows }) },
  { key: 'botManagerProviderAnalyticsCredentials', sqlTable: 'BotManagerProviderAnalyticsCredential', findMany: () => prisma.botManagerProviderAnalyticsCredential.findMany(), count: () => prisma.botManagerProviderAnalyticsCredential.count(), deleteMany: (tx) => tx.botManagerProviderAnalyticsCredential.deleteMany(), createMany: (tx, rows) => tx.botManagerProviderAnalyticsCredential.createMany({ data: rows }) },
  { key: 'botManagerProviderUsageEvents', sqlTable: 'BotManagerProviderUsageEvent', findMany: () => prisma.botManagerProviderUsageEvent.findMany(), count: () => prisma.botManagerProviderUsageEvent.count(), deleteMany: (tx) => tx.botManagerProviderUsageEvent.deleteMany(), createMany: (tx, rows) => tx.botManagerProviderUsageEvent.createMany({ data: rows, skipDuplicates: true }) },
  { key: 'botManagerGeneralConfigs', sqlTable: 'BotManagerGeneralConfig', findMany: () => prisma.botManagerGeneralConfig.findMany(), count: () => prisma.botManagerGeneralConfig.count(), deleteMany: (tx) => tx.botManagerGeneralConfig.deleteMany(), createMany: (tx, rows) => tx.botManagerGeneralConfig.createMany({ data: rows }) },
  { key: 'botManagerIdentities', sqlTable: 'BotManagerIdentity', findMany: () => prisma.botManagerIdentity.findMany(), count: () => prisma.botManagerIdentity.count(), deleteMany: (tx) => tx.botManagerIdentity.deleteMany(), createMany: (tx, rows) => tx.botManagerIdentity.createMany({ data: rows }) },
  { key: 'botManagerIdentityFiles', sqlTable: 'BotManagerIdentityFile', findMany: () => prisma.botManagerIdentityFile.findMany(), count: () => prisma.botManagerIdentityFile.count(), deleteMany: (tx) => tx.botManagerIdentityFile.deleteMany(), createMany: (tx, rows) => tx.botManagerIdentityFile.createMany({ data: rows }) },
  { key: 'botManagerBackupJobs', sqlTable: 'BotManagerBackupJob', findMany: () => prisma.botManagerBackupJob.findMany({ where: activeArtifactWhere() }), count: () => prisma.botManagerBackupJob.count({ where: activeArtifactWhere() }), deleteMany: (tx) => tx.botManagerBackupJob.deleteMany(), createMany: (tx, rows) => tx.botManagerBackupJob.createMany({ data: rows }) },
  { key: 'refreshTokens', sqlTable: 'RefreshToken', findMany: () => prisma.refreshToken.findMany(), count: () => prisma.refreshToken.count(), deleteMany: (tx) => tx.refreshToken.deleteMany(), createMany: (tx, rows) => tx.refreshToken.createMany({ data: rows }) },
  { key: 'projects', sqlTable: 'Project', findMany: () => prisma.project.findMany(), count: () => prisma.project.count(), deleteMany: (tx) => tx.project.deleteMany(), createMany: (tx, rows) => tx.project.createMany({ data: rows }) },
  { key: 'contentLayouts', sqlTable: 'ContentLayout', findMany: () => prisma.contentLayout.findMany(), count: () => prisma.contentLayout.count(), deleteMany: (tx) => tx.contentLayout.deleteMany(), createMany: (tx, rows) => tx.contentLayout.createMany({ data: rows }) },
  { key: 'contentAuthorship', sqlTable: 'ContentAuthorship', findMany: () => prisma.contentAuthorship.findMany(), count: () => prisma.contentAuthorship.count(), deleteMany: (tx) => tx.contentAuthorship.deleteMany(), createMany: (tx, rows) => tx.contentAuthorship.createMany({ data: rows }) },
  { key: 'projectWorkspaces', sqlTable: 'ProjectWorkspace', findMany: () => prisma.projectWorkspace.findMany(), count: () => prisma.projectWorkspace.count(), deleteMany: (tx) => tx.projectWorkspace.deleteMany(), createMany: (tx, rows) => tx.projectWorkspace.createMany({ data: rows }) },
  { key: 'projectWorkspaceRevisions', sqlTable: 'ProjectWorkspaceRevision', findMany: () => prisma.projectWorkspaceRevision.findMany(), count: () => prisma.projectWorkspaceRevision.count(), deleteMany: (tx) => tx.projectWorkspaceRevision.deleteMany(), createMany: (tx, rows) => tx.projectWorkspaceRevision.createMany({ data: rows }) },
  { key: 'projectWorkspaceComments', sqlTable: 'ProjectWorkspaceComment', findMany: () => prisma.projectWorkspaceComment.findMany(), count: () => prisma.projectWorkspaceComment.count(), deleteMany: (tx) => tx.projectWorkspaceComment.deleteMany(), createMany: (tx, rows) => tx.projectWorkspaceComment.createMany({ data: rows }) },
  { key: 'projectPatches', sqlTable: 'ProjectPatch', findMany: () => prisma.projectPatch.findMany(), count: () => prisma.projectPatch.count(), deleteMany: (tx) => tx.projectPatch.deleteMany(), createMany: (tx, rows) => tx.projectPatch.createMany({ data: rows }) },
  { key: 'news', sqlTable: 'News', findMany: () => prisma.news.findMany(), count: () => prisma.news.count(), deleteMany: (tx) => tx.news.deleteMany(), createMany: (tx, rows) => tx.news.createMany({ data: rows }) },
  { key: 'newsAttachments', sqlTable: 'NewsAttachment', findMany: () => prisma.newsAttachment.findMany(), count: () => prisma.newsAttachment.count(), deleteMany: (tx) => tx.newsAttachment.deleteMany(), createMany: (tx, rows) => tx.newsAttachment.createMany({ data: rows }) },
  { key: 'loreItems', sqlTable: 'LoreItem', findMany: () => prisma.loreItem.findMany(), count: () => prisma.loreItem.count(), deleteMany: (tx) => tx.loreItem.deleteMany(), createMany: (tx, rows) => tx.loreItem.createMany({ data: rows }) },
  { key: 'entityDocs', sqlTable: 'EntityDoc', findMany: () => prisma.entityDoc.findMany(), count: () => prisma.entityDoc.count(), deleteMany: (tx) => tx.entityDoc.deleteMany(), createMany: (tx, rows) => tx.entityDoc.createMany({ data: rows }) },
  { key: 'galleryItems', sqlTable: 'GalleryItem', findMany: () => prisma.galleryItem.findMany(), count: () => prisma.galleryItem.count(), deleteMany: (tx) => tx.galleryItem.deleteMany(), createMany: (tx, rows) => tx.galleryItem.createMany({ data: rows }) },
  { key: 'galleryTags', sqlTable: 'GalleryTag', findMany: () => prisma.galleryTag.findMany(), count: () => prisma.galleryTag.count(), deleteMany: (tx) => tx.galleryTag.deleteMany(), createMany: (tx, rows) => tx.galleryTag.createMany({ data: rows }) },
  { key: 'mapImages', sqlTable: 'MapImage', findMany: () => prisma.mapImage.findMany(), count: () => prisma.mapImage.count(), deleteMany: (tx) => tx.mapImage.deleteMany(), createMany: (tx, rows) => tx.mapImage.createMany({ data: rows }) },
  { key: 'mapMarkers', sqlTable: 'MapMarker', findMany: () => prisma.mapMarker.findMany(), count: () => prisma.mapMarker.count(), deleteMany: (tx) => tx.mapMarker.deleteMany(), createMany: (tx, rows) => tx.mapMarker.createMany({ data: rows }) },
  { key: 'mapAtlasRevisions', sqlTable: 'MapAtlasRevision', findMany: () => prisma.mapAtlasRevision.findMany(), count: () => prisma.mapAtlasRevision.count(), deleteMany: (tx) => tx.mapAtlasRevision.deleteMany(), createMany: (tx, rows) => tx.mapAtlasRevision.createMany({ data: rows }) },
  { key: 'comments', sqlTable: 'Comment', findMany: () => prisma.comment.findMany(), count: () => prisma.comment.count(), deleteMany: (tx) => tx.comment.deleteMany(), createMany: (tx, rows) => tx.comment.createMany({ data: rows }) },
  { key: 'replies', sqlTable: 'Reply', findMany: () => prisma.reply.findMany(), count: () => prisma.reply.count(), deleteMany: (tx) => tx.reply.deleteMany(), createMany: (tx, rows) => tx.reply.createMany({ data: rows }) },
  { key: 'mentions', sqlTable: 'Mention', findMany: () => prisma.mention.findMany(), count: () => prisma.mention.count(), deleteMany: (tx) => tx.mention.deleteMany(), createMany: (tx, rows) => tx.mention.createMany({ data: rows }) },
  { key: 'contentMetrics', sqlTable: 'ContentMetric', findMany: () => prisma.contentMetric.findMany(), count: () => prisma.contentMetric.count(), deleteMany: (tx) => tx.contentMetric.deleteMany(), createMany: (tx, rows) => tx.contentMetric.createMany({ data: rows }) },
  { key: 'contentViewEvents', sqlTable: 'ContentViewEvent', findMany: () => prisma.contentViewEvent.findMany(), count: () => prisma.contentViewEvent.count(), deleteMany: (tx) => tx.contentViewEvent.deleteMany(), createMany: (tx, rows) => tx.contentViewEvent.createMany({ data: rows }) },
  { key: 'contentReactions', sqlTable: 'ContentReaction', findMany: () => prisma.contentReaction.findMany(), count: () => prisma.contentReaction.count(), deleteMany: (tx) => tx.contentReaction.deleteMany(), createMany: (tx, rows) => tx.contentReaction.createMany({ data: rows }) },
  { key: 'managementRequests', sqlTable: 'ManagementRequest', findMany: () => prisma.managementRequest.findMany(), count: () => prisma.managementRequest.count(), deleteMany: (tx) => tx.managementRequest.deleteMany(), createMany: (tx, rows) => tx.managementRequest.createMany({ data: rows }) },
  { key: 'teams', sqlTable: 'Team', findMany: () => prisma.team.findMany(), count: () => prisma.team.count(), deleteMany: (tx) => tx.team.deleteMany(), createMany: (tx, rows) => tx.team.createMany({ data: rows }) },
  { key: 'quotaRecords', sqlTable: 'QuotaRecord', findMany: () => prisma.quotaRecord.findMany(), count: () => prisma.quotaRecord.count(), deleteMany: (tx) => tx.quotaRecord.deleteMany(), createMany: (tx, rows) => tx.quotaRecord.createMany({ data: rows }) },
  { key: 'notifications', sqlTable: 'Notification', findMany: () => prisma.notification.findMany(), count: () => prisma.notification.count(), deleteMany: (tx) => tx.notification.deleteMany(), createMany: (tx, rows) => tx.notification.createMany({ data: rows }) },
  { key: 'notificationReads', sqlTable: 'NotificationRead', findMany: () => prisma.notificationRead.findMany(), count: () => prisma.notificationRead.count(), deleteMany: (tx) => tx.notificationRead.deleteMany(), createMany: (tx, rows) => tx.notificationRead.createMany({ data: rows }) },
  { key: 'chatConversations', sqlTable: 'ChatConversation', findMany: () => prisma.chatConversation.findMany(), count: () => prisma.chatConversation.count(), deleteMany: (tx) => tx.chatConversation.deleteMany(), createMany: (tx, rows) => tx.chatConversation.createMany({ data: rows }) },
  { key: 'chatConversationMembers', sqlTable: 'ChatConversationMember', findMany: () => prisma.chatConversationMember.findMany(), count: () => prisma.chatConversationMember.count(), deleteMany: (tx) => tx.chatConversationMember.deleteMany(), createMany: (tx, rows) => tx.chatConversationMember.createMany({ data: rows }) },
  { key: 'chatMessages', sqlTable: 'ChatMessage', findMany: () => prisma.chatMessage.findMany(), count: () => prisma.chatMessage.count(), deleteMany: (tx) => tx.chatMessage.deleteMany(), createMany: (tx, rows) => tx.chatMessage.createMany({ data: rows }) },
  { key: 'chatReadStates', sqlTable: 'ChatReadState', findMany: () => prisma.chatReadState.findMany(), count: () => prisma.chatReadState.count(), deleteMany: (tx) => tx.chatReadState.deleteMany(), createMany: (tx, rows) => tx.chatReadState.createMany({ data: rows }) },
  { key: 'extractionJobs', sqlTable: 'ExtractionJob', findMany: () => prisma.extractionJob.findMany({ where: activeArtifactWhere() }), count: () => prisma.extractionJob.count({ where: activeArtifactWhere() }), deleteMany: (tx) => tx.extractionJob.deleteMany(), createMany: (tx, rows) => tx.extractionJob.createMany({ data: rows }) },
  { key: 'scheduledTasks', sqlTable: 'ScheduledTask', findMany: () => prisma.scheduledTask.findMany(), count: () => prisma.scheduledTask.count(), deleteMany: (tx) => tx.scheduledTask.deleteMany(), createMany: (tx, rows) => tx.scheduledTask.createMany({ data: rows }) },
  { key: 'scheduledTaskRuns', sqlTable: 'ScheduledTaskRun', findMany: () => prisma.scheduledTaskRun.findMany(), count: () => prisma.scheduledTaskRun.count(), deleteMany: (tx) => tx.scheduledTaskRun.deleteMany(), createMany: (tx, rows) => tx.scheduledTaskRun.createMany({ data: rows }) },
  { key: 'runtimeControlStates', sqlTable: 'RuntimeControlState', findMany: () => prisma.runtimeControlState.findMany(), count: () => prisma.runtimeControlState.count(), deleteMany: (tx) => tx.runtimeControlState.deleteMany(), createMany: (tx, rows) => tx.runtimeControlState.createMany({ data: rows }) },
  { key: 'auditLogs', sqlTable: 'AuditLog', findMany: () => prisma.auditLog.findMany({ where: { action: { not: 'migration.job' } } }), count: () => prisma.auditLog.count({ where: { action: { not: 'migration.job' } } }), deleteMany: (tx) => tx.auditLog.deleteMany({ where: { action: { not: 'migration.job' } } }), createMany: (tx, rows) => tx.auditLog.createMany({ data: rows }) },
  { key: 'securityEvents', sqlTable: 'SecurityEvent', findMany: () => prisma.securityEvent.findMany(), count: () => prisma.securityEvent.count(), deleteMany: (tx) => tx.securityEvent.deleteMany(), createMany: (tx, rows) => tx.securityEvent.createMany({ data: rows }) },
  { key: 'securityBlocks', sqlTable: 'SecurityBlock', findMany: () => prisma.securityBlock.findMany(), count: () => prisma.securityBlock.count(), deleteMany: (tx) => tx.securityBlock.deleteMany(), createMany: (tx, rows) => tx.securityBlock.createMany({ data: rows }) },
  { key: 'securityPolicies', sqlTable: 'SecurityPolicy', findMany: () => prisma.securityPolicy.findMany(), count: () => prisma.securityPolicy.count(), deleteMany: (tx) => tx.securityPolicy.deleteMany(), createMany: (tx, rows) => tx.securityPolicy.createMany({ data: rows }) },
  { key: 'fileScanRecords', sqlTable: 'FileScanRecord', findMany: () => prisma.fileScanRecord.findMany(), count: () => prisma.fileScanRecord.count(), deleteMany: (tx) => tx.fileScanRecord.deleteMany(), createMany: (tx, rows) => tx.fileScanRecord.createMany({ data: rows }) },
  { key: 'personnelReports', sqlTable: 'PersonnelReport', findMany: () => prisma.personnelReport.findMany(), count: () => prisma.personnelReport.count(), deleteMany: (tx) => tx.personnelReport.deleteMany(), createMany: (tx, rows) => tx.personnelReport.createMany({ data: rows }) }
];

const serializePasswordResetRequestForExtraction = (
  item: {
    id: string;
    email: string;
    username: string;
    identityProof: string;
    status: string;
    reviewNote?: string | null;
    reviewedBy?: { username: string } | null;
    newPasswordHash: string;
    createdAt: Date;
    updatedAt: Date;
    reviewedAt?: Date | null;
    completedAt?: Date | null;
  }
): ExportSnapshot['passwordResetRequests'][number] => ({
  id: item.id,
  email: item.email,
  username: item.username,
  identityProof: item.identityProof,
  status: item.status,
  reviewNote: item.reviewNote ?? undefined,
  reviewedBy: item.reviewedBy?.username ?? undefined,
  newPasswordHash: item.newPasswordHash,
  createdAt: item.createdAt.toISOString(),
  updatedAt: item.updatedAt.toISOString(),
  reviewedAt: item.reviewedAt?.toISOString(),
  completedAt: item.completedAt?.toISOString()
});

const serializePersonnelReportForExtraction = (
  item: Prisma.PersonnelReportGetPayload<{ include: { reporter: true; target: true; resolvedBy: true } }>
): ExportSnapshot['personnelReports'][number] => ({
  id: item.id,
  reporterUsername: item.reporter.username,
  targetUsername: item.target.username,
  category: item.category,
  details: item.details,
  status: item.status,
  resolutionAction: item.resolutionAction ?? undefined,
  resolutionNote: item.resolutionNote ?? undefined,
  resolvedByUsername: item.resolvedBy?.username ?? undefined,
  createdAt: item.createdAt.toISOString(),
  updatedAt: item.updatedAt.toISOString(),
  resolvedAt: item.resolvedAt?.toISOString()
});

export const collectExtractionSnapshot = async (): Promise<ExportSnapshot> => {
  const [
    projects,
    gallery,
    news,
    personnel,
    passwordResetRequests,
    personnelReports,
    contentMetrics,
    contentViewEvents,
    siteVisitEvents,
    contentReactions,
    mapMarkers,
    mapImage,
    botManagerProviderAccounts,
    botManagerCredentials,
    botManagerOpenRouterProfiles,
    botManagerProviderAnalyticsCredentials,
    botManagerProviderUsageEvents,
    botManagerBackupJobs,
    botManagerGeneralConfig,
    botManagerIdentities,
    botManagerFiles,
    lore,
    docs
  ] = await Promise.all([
    prisma.project.findMany({ include: { patches: true } }),
    prisma.galleryItem.findMany({ include: { tags: true, uploader: true } }),
    prisma.news.findMany({ include: { attachments: true } }),
    prisma.user.findMany(),
    passwordResetRequestModel.findMany({ include: { reviewedBy: true } }),
    prisma.personnelReport.findMany({ include: { reporter: true, target: true, resolvedBy: true } }),
    prisma.contentMetric.findMany(),
    prisma.contentViewEvent.findMany(),
    prisma.siteVisitEvent.findMany(),
    prisma.contentReaction.findMany(),
    prisma.mapMarker.findMany(),
    prisma.mapImage.findUnique({ where: { id: 'main' } }),
    prisma.botManagerProviderAccount.findMany(),
    prisma.botManagerCredential.findMany(),
    prisma.botManagerOpenRouterProfile.findMany(),
    prisma.botManagerProviderAnalyticsCredential.findMany(),
    prisma.botManagerProviderUsageEvent.findMany(),
    prisma.botManagerBackupJob.findMany({ where: activeArtifactWhere() }),
    prisma.botManagerGeneralConfig.findMany(),
    prisma.botManagerIdentity.findMany(),
    prisma.botManagerIdentityFile.findMany(),
    prisma.loreItem.findMany(),
    prisma.entityDoc.findMany()
  ]);

  const docsByEntity = new Map<string, typeof docs>();
  for (const doc of docs) {
    const key = `${doc.entityType}:${doc.entityId}`;
    docsByEntity.set(key, [...(docsByEntity.get(key) ?? []), doc]);
  }

  const loreByType = (category: EntityType) =>
    lore
      .filter((item) => item.category === category)
      .map((item) => serializeLoreItem(item, docsByEntity.get(`${item.category}:${item.id}`) ?? []));

  return {
    characters: loreByType(EntityType.character),
    creatures: loreByType(EntityType.creature),
    places: loreByType(EntityType.place),
    projects: projects.map(serializeProject),
    technology: loreByType(EntityType.technology),
    events: loreByType(EntityType.event),
    others: loreByType(EntityType.other),
    gallery: gallery.map((item) => serializeGalleryItem(item)),
    news: news.map(serializeNewsItem),
    personnel: personnel.map(serializeUser),
    passwordResetRequests: passwordResetRequests.map(serializePasswordResetRequestForExtraction),
    personnelReports: personnelReports.map(serializePersonnelReportForExtraction),
    contentMetrics,
    contentViewEvents,
    siteVisitEvents,
    contentReactions,
    map: {
      mapImage: mapImage?.imageUrl ?? '',
      markers: mapMarkers
    },
    botManager: {
      providerAccounts: botManagerProviderAccounts,
      credentials: botManagerCredentials,
      openRouterProfiles: botManagerOpenRouterProfiles,
      analyticsCredentials: botManagerProviderAnalyticsCredentials,
      usageEvents: botManagerProviderUsageEvents,
      backupJobs: botManagerBackupJobs,
      generalConfig: botManagerGeneralConfig,
      identities: botManagerIdentities,
      files: botManagerFiles
    }
  };
};

export function assertMigrationDatasetShape(raw: unknown): asserts raw is MigrationDataset {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    throw new Error('Migration dataset must be an object');
  }
  const dataset = raw as Record<string, unknown>;
  const invalidKeys = MIGRATION_TABLES
    .map((table) => table.key)
    .filter((key) => !Array.isArray(dataset[key]) && (Object.hasOwn(dataset, key) || !LEGACY_EMPTY_TABLE_KEYS.has(key)));
  if (invalidKeys.length) {
    throw new Error(`Migration dataset is missing required table arrays: ${invalidKeys.join(', ')}`);
  }
}

export const normalizeMigrationDataset = (dataset: Partial<MigrationDataset>): MigrationDataset =>
  Object.fromEntries(
    MIGRATION_TABLES.map((table) => [table.key, Array.isArray(dataset[table.key]) ? dataset[table.key] : []])
  ) as MigrationDataset;

const restoreChatSequences = ({ chatConversations, chatMessages }: MigrationDataset) => {
  const messagesByRoom = new Map<string, MigrationDataset['chatMessages']>();
  for (const message of chatMessages) {
    const room = messagesByRoom.get(message.conversationId);
    if (room) room.push(message);
    else messagesByRoom.set(message.conversationId, [message]);
  }

  const sequence = (message: MigrationDataset['chatMessages'][number]) =>
    Number.isInteger(message.serverSequence) && message.serverSequence > 0 ? message.serverSequence : 0;
  const restoredSequences = new Map<string, number>();
  const counters = new Map<string, number>();
  for (const [id, messages] of messagesByRoom) {
    const used = new Set<number>();
    let highest = 0;
    for (const message of messages) {
      const current = sequence(message);
      used.add(current);
      highest = Math.max(highest, current);
    }
    if (used.has(0) || used.size !== messages.length) {
      // Messages from before serverSequence precede already-numbered ones.
      messages.sort((left, right) => sequence(left) - sequence(right)
        || new Date(left.createdAt).getTime() - new Date(right.createdAt).getTime()
        || left.id.localeCompare(right.id));
      for (const [offset, message] of messages.entries()) restoredSequences.set(message.id, offset + 1);
      highest = messages.length;
    }
    counters.set(id, highest);
  }

  return {
    chatMessages: chatMessages.map(message => {
      const next = restoredSequences.get(message.id);
      return next === undefined ? message : { ...message, serverSequence: next };
    }),
    chatConversations: chatConversations.map(room => {
      const highest = counters.get(room.id) ?? 0;
      return Number.isInteger(room.lastServerSequence) && room.lastServerSequence >= highest
        ? room : { ...room, lastServerSequence: highest };
    })
  };
};

export const prepareMigrationDatasetForRestore = (rawDataset: unknown): MigrationDataset => {
  assertMigrationDatasetShape(rawDataset);
  const dataset = normalizeMigrationDataset(rawDataset);
  const hasProviderAccounts = Boolean(rawDataset && typeof rawDataset === 'object' && Array.isArray((rawDataset as Record<string, unknown>).botManagerProviderAccounts));
  if (!hasProviderAccounts) {
    const profiles = [...(dataset.botManagerOpenRouterProfiles as any[])].sort((left, right) => String(right.updatedAt ?? '').localeCompare(String(left.updatedAt ?? '')));
    const hasActiveOpenRouterProfile = profiles.some((profile) => profile.isActive === true);
    const legacyAccounts = (dataset.botManagerCredentials as any[]).map((credential) => ({
      id: credential.id,
      provider: credential.provider,
      name: credential.provider === 'openrouter' && profiles.some((profile) => profile.name === 'default') ? `default-legacy-${String(credential.id).slice(0, 8)}` : 'default',
      encryptedValue: credential.encryptedValue,
      keyPreview: credential.keyPreview ?? null,
      modelId: String(credential.metadata?.modelId ?? 'runtime-import'),
      apiBase: credential.metadata?.apiBase ?? null,
      tags: [],
      notes: '',
      metadata: credential.metadata ?? {},
      isActive: credential.provider === 'openrouter' ? !hasActiveOpenRouterProfile : true,
      updatedBy: credential.updatedBy ?? null,
      createdAt: credential.createdAt,
      updatedAt: credential.updatedAt
    }));
    const profileAccounts = profiles.map((profile, index) => ({
      id: profile.id,
      provider: 'openrouter',
      name: profile.name,
      encryptedValue: profile.encryptedValue,
      keyPreview: profile.keyPreview ?? null,
      modelId: profile.modelId,
      apiBase: profile.apiBase ?? null,
      tags: profile.tags ?? [],
      notes: profile.notes ?? '',
      metadata: {},
      isActive: profile.isActive === true && index === 0,
      updatedBy: profile.updatedBy ?? null,
      createdAt: profile.createdAt,
      updatedAt: profile.updatedAt
    }));
    dataset.botManagerProviderAccounts = [...legacyAccounts, ...profileAccounts] as MigrationDataset['botManagerProviderAccounts'];
  }
  return {
    ...dataset,
    ...restoreChatSequences(dataset),
    memberBots: dataset.memberBots.map((bot) => ({ ...bot, active: false })),
    extractionJobs: [],
    botManagerBackupJobs: [],
    scheduledTasks: dataset.scheduledTasks.map((task) => ({
      ...task,
      enabled: false,
      nextRunAt: null,
      lastStatus: 'restored-disabled',
      lastError: null,
      leaseOwner: null,
      leaseUntil: null
    })),
    scheduledTaskRuns: [],
    runtimeControlStates: dataset.runtimeControlStates.map((state) => ({
      ...state,
      frozen: false,
      frozenAt: null,
      reason: null,
      updatedBy: 'restore'
    }))
  };
};

export const summarizeMigrationDataset = (dataset: MigrationDataset, assetCount: number) => ({
  tables: Object.fromEntries(
    MIGRATION_TABLES.map((table) => [table.key, Array.isArray(dataset[table.key]) ? dataset[table.key].length : 0])
  ),
  assetCount
});

export const assertMigrationTableCoverage = () => {
  const covered = new Set(MIGRATION_TABLES.map(table => table.sqlTable));
  const missing = Prisma.dmmf.datamodel.models.map(model => model.dbName ?? model.name).filter(name => !covered.has(name));
  if (missing.length) throw new Error(`Backup table coverage incomplete: ${missing.join(', ')}`);
};

export const collectMigrationDataset = async (): Promise<MigrationDataset> => {
  assertMigrationTableCoverage();
  const entries = await Promise.all(
    MIGRATION_TABLES.map(async (table) => [table.key, await table.findMany()] as const)
  );
  return Object.fromEntries(entries) as MigrationDataset;
};

export const collectMigrationPayload = async (assetEndpoint: string): Promise<MigrationPayload> => {
  const dataset = prepareMigrationDatasetForRestore(await collectMigrationDataset());
  const assets = Array.from(await collectReferencedStoragePaths())
    .filter((objectPath) => {
      const normalized = objectPath.toLowerCase().replace(/^\/+/, '');
      return !normalized.startsWith('backups/') && !normalized.startsWith('bot-manager/backups/');
    })
    .sort((left, right) => left.localeCompare(right))
    .map((objectPath) => ({ objectPath }));

  return {
    version: 1,
    exportedAt: new Date().toISOString(),
    source: { assetEndpoint },
    dataset,
    assets,
    summary: summarizeMigrationDataset(dataset, assets.length)
  };
};

export const countCurrentMigrationState = async () => {
  const tableCounts = await Promise.all(
    MIGRATION_TABLES.map(async (table) => [table.key, await table.count()] as const)
  );
  const assets = await collectReferencedStoragePaths();
  return {
    tables: Object.fromEntries(tableCounts),
    assetCount: assets.size
  };
};

export const importMigrationDataset = async (rawDataset: Partial<MigrationDataset>) => {
  const dataset = prepareMigrationDatasetForRestore(rawDataset);
  return prisma.$transaction(async (tx) => {
    for (const table of [...MIGRATION_TABLES].reverse()) {
      await table.deleteMany(tx);
    }

    const inserted = {} as Record<MigrationTableKey, number>;
    for (const table of MIGRATION_TABLES) {
      const rows = dataset[table.key] as any[];
      inserted[table.key] = rows.length ? (await table.createMany(tx, rows)).count : 0;
    }
    await tx.$queryRawUnsafe(`SELECT setval(pg_get_serial_sequence('"SyncChange"', 'sequence'), COALESCE((SELECT MAX(sequence) FROM "SyncChange"), 1), EXISTS (SELECT 1 FROM "SyncChange"))`);
    return inserted;
  });
};

const jsonColumns = new Set([
  'metadata',
  'draft',
  'published',
  'data',
  'people',
  'teams',
  'docs',
  'meta',
  'itemLimits',
  'manualSelections',
  'payload',
  'members',
  'monthly',
  'yearly',
  'supervised',
  'source',
  'attachments',
  'replyTo',
  'progress',
  'config',
  'request',
  'schedule',
  'result'
]);

const sqlString = (value: string) => `'${value.replace(/'/g, "''")}'`;
const sqlIdent = (value: string) => `"${value.replace(/"/g, '""')}"`;

const sqlValue = (column: string, value: unknown) => {
  if (value === null || value === undefined) return 'NULL';
  if (value instanceof Date) return sqlString(value.toISOString());
  if (typeof value === 'boolean') return value ? 'TRUE' : 'FALSE';
  if (typeof value === 'number') return Number.isFinite(value) ? String(value) : 'NULL';
  if (typeof value === 'bigint') return value.toString();
  if (typeof value === 'object' || jsonColumns.has(column)) return `${sqlString(JSON.stringify(value))}::jsonb`;
  return sqlString(String(value));
};

const sqlInsertBlock = (table: string, rows: Array<Record<string, unknown>>) => {
  if (!rows.length) return `-- ${table}: no rows`;
  const columns = Object.keys(rows[0]);
  const columnSql = columns.map(sqlIdent).join(', ');
  const values = rows
    .map((row) => `(${columns.map((column) => sqlValue(column, row[column])).join(', ')})`)
    .join(',\n');
  return `INSERT INTO ${sqlIdent(table)} (${columnSql}) VALUES\n${values};`;
};

export const buildDatabaseSqlDump = (dataset: MigrationDataset) => {
  return [
    '-- Morneven full database backup',
    `-- Generated at ${new Date().toISOString()}`,
    '-- Apply migrations before restoring this file.',
    'BEGIN;',
    `TRUNCATE TABLE ${MIGRATION_TABLES.map((table) => sqlIdent(table.sqlTable)).join(', ')} RESTART IDENTITY CASCADE;`,
    ...MIGRATION_TABLES.map((table) =>
      sqlInsertBlock(table.sqlTable, dataset[table.key] as Array<Record<string, unknown>>)
    ),
    `SELECT setval(pg_get_serial_sequence('"SyncChange"', 'sequence'), COALESCE((SELECT MAX(sequence) FROM "SyncChange"), 1), EXISTS (SELECT 1 FROM "SyncChange"));`,
    'COMMIT;',
    ''
  ].join('\n\n');
};
