CREATE TABLE IF NOT EXISTS support_email_verifications (
 conversation_id uuid PRIMARY KEY REFERENCES support_conversations(id) ON DELETE CASCADE,
 workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 session_id uuid NOT NULL REFERENCES support_widget_sessions(id) ON DELETE CASCADE,
 request_id uuid NOT NULL,
 recipient_key text NOT NULL,
 state text NOT NULL,
 code_mac text NOT NULL,
 attempts integer NOT NULL,
 sends integer NOT NULL,
 requested_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL,
 last_sent_at timestamptz
);

CREATE TABLE IF NOT EXISTS support_verification_sends (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 recipient_key text NOT NULL,
 created_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_verification_budget ON support_verification_sends (workspace_id, created_at);
