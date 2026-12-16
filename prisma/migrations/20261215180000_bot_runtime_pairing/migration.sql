CREATE TYPE "MemberBotRuntimeKind" AS ENUM ('openclaw', 'zeroclaw', 'nanobot');

ALTER TABLE "MemberBot" ADD COLUMN "runtime" "MemberBotRuntimeKind";

CREATE TABLE "MemberBotRuntimePairing" (
    "ownerId" TEXT NOT NULL,
    "runtime" "MemberBotRuntimeKind" NOT NULL,
    "digest" TEXT NOT NULL,
    "expiresAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "MemberBotRuntimePairing_pkey" PRIMARY KEY ("ownerId"),
    CONSTRAINT "MemberBotRuntimePairing_ownerId_fkey" FOREIGN KEY ("ownerId") REFERENCES "User"("id") ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE UNIQUE INDEX "MemberBotRuntimePairing_digest_key" ON "MemberBotRuntimePairing"("digest");
