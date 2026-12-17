CREATE TABLE IF NOT EXISTS support_email_health_changes (
 id uuid PRIMARY KEY, scope text NOT NULL, workspace_id uuid NOT NULL,
 status text NOT NULL, reason text, sent bigint, bounced bigint, burst bigint,
 actor_id text, review text, reset_at timestamptz, created_at timestamptz NOT NULL,
 claim_until timestamptz, notified_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_support_health_scope ON support_email_health_changes(scope, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_support_health_pending ON support_email_health_changes(created_at) WHERE notified_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_support_health_sends ON support_email_logs(workspace_id, created_at)
 WHERE direction='outbound' AND postmark_message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_support_health_bounces ON support_delivery_events(occurred_at, workspace_id)
 WHERE kind='bounce' AND reason='hard_bounce';
