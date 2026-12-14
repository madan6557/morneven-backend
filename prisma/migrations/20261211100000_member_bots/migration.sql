-- AlterTable
ALTER TABLE "User" ADD COLUMN     "isBot" BOOLEAN NOT NULL DEFAULT false;

-- AlterTable
ALTER TABLE "LoreItem" ADD COLUMN     "creatorId" TEXT;

-- AlterTable
ALTER TABLE "ChatConversation" ADD COLUMN     "memberBotId" TEXT;

-- CreateTable
CREATE TABLE "MemberBot" (
    "id" TEXT NOT NULL,
    "ownerId" TEXT NOT NULL,
    "name" TEXT NOT NULL,
    "description" TEXT NOT NULL DEFAULT '',
    "loreCharacterId" TEXT,
    "active" BOOLEAN NOT NULL DEFAULT false,
    "allowMemberChat" BOOLEAN NOT NULL DEFAULT false,
    "allowContent" BOOLEAN NOT NULL DEFAULT false,
    "telegramOwnerUserId" TEXT,
    "accountId" TEXT,
    "config" JSONB NOT NULL DEFAULT '{}',
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "MemberBot_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "MemberBotConnection" (
    "botId" TEXT NOT NULL,
    "tokenDigest" TEXT,
    "pairingDigest" TEXT,
    "pairingExpires" TIMESTAMP(3),
    "lastSeenAt" TIMESTAMP(3),

    CONSTRAINT "MemberBotConnection_pkey" PRIMARY KEY ("botId")
);

-- CreateTable
CREATE TABLE "MemberBotRun" (
    "id" TEXT NOT NULL,
    "botId" TEXT NOT NULL,
    "conversationId" TEXT NOT NULL,
    "triggerMessageId" TEXT NOT NULL,
    "requesterId" TEXT NOT NULL,
    "mode" TEXT NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'queued',
    "leaseDigest" TEXT,
    "leaseUntil" TIMESTAMP(3),
    "resultMessageId" TEXT,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "MemberBotRun_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "MemberBotAction" (
    "runId" TEXT NOT NULL,
    "key" TEXT NOT NULL,
    "fingerprint" TEXT NOT NULL,
    "status" INTEGER,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "MemberBotAction_pkey" PRIMARY KEY ("runId","key")
);

-- CreateIndex
CREATE UNIQUE INDEX "MemberBot_accountId_key" ON "MemberBot"("accountId");

-- CreateIndex
CREATE INDEX "MemberBot_ownerId_idx" ON "MemberBot"("ownerId");

-- CreateIndex
CREATE UNIQUE INDEX "MemberBotConnection_tokenDigest_key" ON "MemberBotConnection"("tokenDigest");

-- CreateIndex
CREATE UNIQUE INDEX "MemberBotConnection_pairingDigest_key" ON "MemberBotConnection"("pairingDigest");

-- CreateIndex
CREATE INDEX "MemberBotRun_botId_status_createdAt_idx" ON "MemberBotRun"("botId", "status", "createdAt");

-- CreateIndex
CREATE INDEX "MemberBotRun_conversationId_createdAt_idx" ON "MemberBotRun"("conversationId", "createdAt");

-- CreateIndex
CREATE UNIQUE INDEX "MemberBotRun_botId_triggerMessageId_key" ON "MemberBotRun"("botId", "triggerMessageId");

-- CreateIndex
CREATE UNIQUE INDEX "ChatConversation_createdBy_memberBotId_key" ON "ChatConversation"("createdBy", "memberBotId");

-- AddForeignKey
ALTER TABLE "ChatConversation" ADD CONSTRAINT "ChatConversation_memberBotId_fkey" FOREIGN KEY ("memberBotId") REFERENCES "MemberBot"("id") ON DELETE SET NULL ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "MemberBot" ADD CONSTRAINT "MemberBot_ownerId_fkey" FOREIGN KEY ("ownerId") REFERENCES "User"("id") ON DELETE RESTRICT ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "MemberBot" ADD CONSTRAINT "MemberBot_accountId_fkey" FOREIGN KEY ("accountId") REFERENCES "User"("id") ON DELETE SET NULL ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "MemberBotConnection" ADD CONSTRAINT "MemberBotConnection_botId_fkey" FOREIGN KEY ("botId") REFERENCES "MemberBot"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "MemberBotRun" ADD CONSTRAINT "MemberBotRun_botId_fkey" FOREIGN KEY ("botId") REFERENCES "MemberBot"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "MemberBotAction" ADD CONSTRAINT "MemberBotAction_runId_fkey" FOREIGN KEY ("runId") REFERENCES "MemberBotRun"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- The creation audit and sync mutation share a transaction timestamp. Legacy
-- imports without a verified creation event keep a null creator.
WITH verified AS (
    SELECT a."entityId", min(s."actorId") AS "creatorId"
    FROM "AuditLog" a
    JOIN "SyncChange" s ON s."entityId" = a."entityId" AND s."createdAt" = a."createdAt"
    JOIN "User" u ON u."id" = s."actorId"
    WHERE a."action" = 'lore.create' AND a."entity" = 'LoreItem'
      AND s."entity" = 'lore' AND s."action" = 'upsert' AND NOT u."isBot"
    GROUP BY a."entityId"
    HAVING count(DISTINCT s."actorId") = 1
)
UPDATE "LoreItem" l SET "creatorId" = verified."creatorId"
FROM verified WHERE l."id" = verified."entityId" AND l."creatorId" IS NULL;

