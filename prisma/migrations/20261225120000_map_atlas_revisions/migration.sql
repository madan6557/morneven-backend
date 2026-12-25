-- Each published version of the world atlas. The highest revision is live.
CREATE TABLE "MapAtlasRevision" (
    "revision" INTEGER NOT NULL,
    "edits" JSONB NOT NULL,
    "note" TEXT NOT NULL DEFAULT '',
    "authorId" TEXT NOT NULL,
    "authorName" TEXT NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "MapAtlasRevision_pkey" PRIMARY KEY ("revision")
);
