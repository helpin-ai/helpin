-- dbmigrate:no-transaction

-- Support ListByAnonymousID without sequential scan on support_conversations.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_support_conversations_workspace_anonymous
    ON support_conversations (workspace_id, anonymous_id, updated_at DESC)
    WHERE anonymous_id IS NOT NULL;

-- Support completed agent_runs time-range queries without full workspace scan.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_agent_runs_workspace_status_completed
    ON agent_runs (workspace_id, status, completed_at DESC)
    WHERE completed_at IS NOT NULL;

-- Replace idx_support_messages_public_last_reply without `content` in INCLUDE:
-- including arbitrary-length `content` exceeded PostgreSQL's 2704-byte btree tuple
-- maximum on large messages and left the index INVALID (0 bytes) in production.
DROP INDEX CONCURRENTLY IF EXISTS idx_support_messages_public_last_reply;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_support_messages_public_last_reply
    ON support_messages (conversation_id, created_at DESC, id DESC)
    INCLUDE (sender_type, sender_display_name)
    WHERE deleted_at IS NULL
      AND is_internal = FALSE
      AND message_type = 'reply'
      AND system_event_type IS NULL;
