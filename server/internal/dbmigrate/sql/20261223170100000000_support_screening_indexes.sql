-- dbmigrate:no-transaction

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_support_messages_screening_bucket
    ON support_messages (workspace_id, ((metadata->'support_screening'->>'bucket')), created_at DESC)
    WHERE sender_type = 'customer' AND (metadata->'support_screening'->>'bucket') IS NOT NULL;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_support_messages_screening_review
    ON support_messages (workspace_id, conversation_id, created_at DESC)
    WHERE sender_type = 'customer' AND (metadata->'support_screening'->>'action') IN ('review', 'suppress');
