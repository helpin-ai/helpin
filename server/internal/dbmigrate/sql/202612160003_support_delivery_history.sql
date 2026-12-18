CREATE TABLE IF NOT EXISTS support_delivery_events (
 id text PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 conversation_id text, log_id text, address text NOT NULL, kind text, reason text,
 provider_id text, server_id bigint, bounce_id bigint, stream text,
 actor_id text, actor_name text, source text, occurred_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_delivery_address ON support_delivery_events(workspace_id,address,occurred_at);
CREATE INDEX IF NOT EXISTS idx_support_delivery_events_log_id ON support_delivery_events(log_id);
CREATE INDEX IF NOT EXISTS idx_support_delivery_events_conversation_id ON support_delivery_events(conversation_id);
CREATE TABLE IF NOT EXISTS support_email_operations (
 id text PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 conversation_id text, actor_id text, address text, message_id text, parent_id text,
 request_id text, kind text, state text, provider_id text,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_support_email_operations_workspace_id ON support_email_operations(workspace_id);
CREATE INDEX IF NOT EXISTS idx_support_email_operations_conversation_id ON support_email_operations(conversation_id);
CREATE INDEX IF NOT EXISTS idx_support_email_operations_state ON support_email_operations(state);

ALTER TABLE support_email_webhook_events ADD COLUMN IF NOT EXISTS projection_state text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_support_unprojected_receipts
 ON support_email_webhook_events(created_at)
 WHERE projection_state IN ('','pending') AND provider = 'postmark'
 AND event_type IN ('bounce','spam_complaint','delivery','open');
