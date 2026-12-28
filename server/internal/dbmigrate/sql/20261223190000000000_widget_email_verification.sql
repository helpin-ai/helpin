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
CREATE INDEX IF NOT EXISTS idx_verification_session ON support_email_verifications (session_id);

-- A previous proof must stay invalid if an address is changed and later
-- restored. Identity edits can come from the widget, a teammate or CRM sync.
-- Leave send reservations intact so an edit cannot replenish the budget.
CREATE OR REPLACE FUNCTION support_clear_email_verification()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'support_widget_sessions' THEN
        DELETE FROM support_email_verifications WHERE session_id = OLD.id;
    ELSE
        DELETE FROM support_email_verifications WHERE conversation_id = OLD.id;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS support_clear_conversation_verification ON support_conversations;
CREATE TRIGGER support_clear_conversation_verification
AFTER UPDATE OF customer_email, anonymous_id, anonymized_at, merged_into_id ON support_conversations
FOR EACH ROW WHEN (
    LOWER(TRIM(OLD.customer_email)) IS DISTINCT FROM LOWER(TRIM(NEW.customer_email))
    OR OLD.anonymous_id IS DISTINCT FROM NEW.anonymous_id
    OR OLD.anonymized_at IS DISTINCT FROM NEW.anonymized_at
    OR OLD.merged_into_id IS DISTINCT FROM NEW.merged_into_id
) EXECUTE FUNCTION support_clear_email_verification();

DROP TRIGGER IF EXISTS support_clear_session_verification ON support_widget_sessions;
CREATE TRIGGER support_clear_session_verification
AFTER UPDATE OF customer_email, anonymous_id, session_token, revoked_at ON support_widget_sessions
FOR EACH ROW WHEN (
    LOWER(TRIM(OLD.customer_email)) IS DISTINCT FROM LOWER(TRIM(NEW.customer_email))
    OR OLD.anonymous_id IS DISTINCT FROM NEW.anonymous_id
    OR OLD.session_token IS DISTINCT FROM NEW.session_token
    OR OLD.revoked_at IS DISTINCT FROM NEW.revoked_at
) EXECUTE FUNCTION support_clear_email_verification();
