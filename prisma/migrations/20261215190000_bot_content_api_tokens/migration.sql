CREATE TYPE "MemberBotApiScope" AS ENUM ('read', 'manage');

CREATE TABLE "MemberBotApiToken" (
    "id" TEXT NOT NULL,
    "botId" TEXT NOT NULL,
    "name" TEXT NOT NULL,
    "digest" TEXT NOT NULL,
    "scope" "MemberBotApiScope" NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "expiresAt" TIMESTAMP(3) NOT NULL,
    "revokedAt" TIMESTAMP(3),
    "lastUsedAt" TIMESTAMP(3),

    CONSTRAINT "MemberBotApiToken_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "MemberBotApiToken_botId_fkey" FOREIGN KEY ("botId") REFERENCES "MemberBot"("id") ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE UNIQUE INDEX "MemberBotApiToken_digest_key" ON "MemberBotApiToken"("digest");
CREATE INDEX "MemberBotApiToken_botId_createdAt_idx" ON "MemberBotApiToken"("botId", "createdAt");

CREATE TABLE "MemberBotApiAction" (
    "tokenId" TEXT NOT NULL,
    "key" TEXT NOT NULL,
    "fingerprint" TEXT NOT NULL,
    "status" INTEGER,

    CONSTRAINT "MemberBotApiAction_pkey" PRIMARY KEY ("tokenId", "key"),
    CONSTRAINT "MemberBotApiAction_tokenId_fkey" FOREIGN KEY ("tokenId") REFERENCES "MemberBotApiToken"("id") ON DELETE CASCADE ON UPDATE CASCADE
);
