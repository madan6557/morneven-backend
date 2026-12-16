-- AlterTable
ALTER TABLE "Project" ADD COLUMN     "creatorId" TEXT;

-- CreateTable
CREATE TABLE "ContentAuthorship" (
    "entityType" TEXT NOT NULL,
    "entityId" TEXT NOT NULL,
    "placeholderRevision" TEXT,
    "reviewRevision" TEXT,
    "reviewStatus" TEXT,
    "evidence" TEXT,
    "reviewedById" TEXT,
    "reviewedAt" TIMESTAMP(3),
    "reviewNote" TEXT,
    "updatedAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "ContentAuthorship_pkey" PRIMARY KEY ("entityType","entityId")
);

-- Restore known OP identities only when the creation audit and sync event agree.
WITH verified_creator AS (
    SELECT a."entityId", min(s."actorId") AS "creatorId"
    FROM "AuditLog" a
    JOIN "SyncChange" s ON s."entityId" = a."entityId" AND s."createdAt" = a."createdAt"
    JOIN "User" u ON u."id" = s."actorId"
    WHERE a."action" = 'project.create' AND a."entity" = 'Project'
      AND s."entity" = 'project' AND s."action" = 'upsert' AND NOT u."isBot"
    GROUP BY a."entityId"
    HAVING count(DISTINCT s."actorId") = 1
)
UPDATE "Project" p SET "creatorId" = verified_creator."creatorId"
FROM verified_creator WHERE p."id" = verified_creator."entityId" AND p."creatorId" IS NULL;

