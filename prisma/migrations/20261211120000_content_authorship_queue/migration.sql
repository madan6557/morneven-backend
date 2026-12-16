CREATE INDEX "content_authorship_queue_idx"
    ON "ContentAuthorship"("reviewStatus", "updatedAt", "entityType", "entityId");
