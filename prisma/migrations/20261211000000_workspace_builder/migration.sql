CREATE TABLE "ContentLayout" (
    "kind" TEXT NOT NULL,
    "entityId" TEXT NOT NULL,
    "revision" INTEGER NOT NULL DEFAULT 0,
    "draft" JSONB NOT NULL,
    "published" JSONB,
    "updatedAt" TIMESTAMP(3) NOT NULL,
    CONSTRAINT "ContentLayout_pkey" PRIMARY KEY ("kind", "entityId")
);

CREATE TABLE "ProjectWorkspace" (
    "projectId" TEXT NOT NULL,
    "ownerId" TEXT NOT NULL,
    "revision" INTEGER NOT NULL DEFAULT 0,
    "data" JSONB NOT NULL,
    "people" JSONB NOT NULL DEFAULT '[]',
    "teams" JSONB NOT NULL DEFAULT '[]',
    "published" JSONB NOT NULL DEFAULT '[]',
    "updatedAt" TIMESTAMP(3) NOT NULL,
    CONSTRAINT "ProjectWorkspace_pkey" PRIMARY KEY ("projectId"),
    CONSTRAINT "ProjectWorkspace_projectId_fkey" FOREIGN KEY ("projectId") REFERENCES "Project"("id") ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE TABLE "ProjectWorkspaceRevision" (
    "projectId" TEXT NOT NULL,
    "revision" INTEGER NOT NULL,
    "actor" TEXT NOT NULL,
    "action" TEXT NOT NULL,
    "data" JSONB NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "ProjectWorkspaceRevision_pkey" PRIMARY KEY ("projectId", "revision"),
    CONSTRAINT "ProjectWorkspaceRevision_projectId_fkey" FOREIGN KEY ("projectId") REFERENCES "ProjectWorkspace"("projectId") ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE TABLE "ProjectWorkspaceComment" (
    "id" TEXT NOT NULL,
    "projectId" TEXT NOT NULL,
    "author" TEXT NOT NULL,
    "body" TEXT NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "ProjectWorkspaceComment_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "ProjectWorkspaceComment_projectId_fkey" FOREIGN KEY ("projectId") REFERENCES "ProjectWorkspace"("projectId") ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE INDEX "ProjectWorkspaceComment_projectId_createdAt_idx" ON "ProjectWorkspaceComment"("projectId", "createdAt");
