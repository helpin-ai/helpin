-- dbmigrate:no-transaction

-- Drop unused bloated last_active_at B-tree indexes on support_widget_sessions
-- (~4.95 GB in production, 0 scans; prevented HOT updates on heartbeat writes).
DROP INDEX CONCURRENTLY IF EXISTS idx_support_widget_sessions_workspace_active;
DROP INDEX CONCURRENTLY IF EXISTS idx_support_widget_sessions_last_active_at;
DROP INDEX CONCURRENTLY IF EXISTS idx_support_widget_sessions_workspace_anon_active;

-- Drop exact-duplicate indexes on hot tables.
DROP INDEX CONCURRENTLY IF EXISTS idx_support_conversations_workspace_status_updated;
DROP INDEX CONCURRENTLY IF EXISTS idx_support_conversations_workspace_updated_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_action_attempt;
DROP INDEX CONCURRENTLY IF EXISTS idx_docs_block_parent;
DROP INDEX CONCURRENTLY IF EXISTS idx_crm_identity_links_contact;
DROP INDEX CONCURRENTLY IF EXISTS idx_crm_identity_links_company;
