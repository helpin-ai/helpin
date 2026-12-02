-- Admin console audit trail. Every admin write adds one row in the same
-- transaction as the change. Rows are never updated or deleted by the app.
CREATE TABLE IF NOT EXISTS admin_audit_events (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id uuid NOT NULL,
    actor_email   text NOT NULL,
    action        text NOT NULL,
    target_type   text NOT NULL,
    target_id     text NOT NULL,
    reason        text NOT NULL,
    changes       jsonb NOT NULL DEFAULT '{}'::jsonb,
    request_id    text NOT NULL DEFAULT '',
    ip            text NOT NULL DEFAULT '',
    user_agent    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS admin_audit_events_target_idx
    ON admin_audit_events (target_type, target_id, created_at DESC);
CREATE INDEX IF NOT EXISTS admin_audit_events_actor_idx
    ON admin_audit_events (actor_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS admin_audit_events_created_idx
    ON admin_audit_events (created_at DESC, id DESC);
