CREATE INDEX "EntityDoc_entityId_entityType_idx" ON "EntityDoc" ("entityId", "entityType");
CREATE INDEX "Notification_recipient_createdAt_id_idx" ON "Notification" ("recipient", "createdAt", "id");
CREATE INDEX "ChatConversationMember_username_status_conversationId_idx"
    ON "ChatConversationMember" ("username", "status", "conversationId");
CREATE INDEX "ChatMessage_conversationId_createdAt_idx" ON "ChatMessage" ("conversationId", "createdAt");
