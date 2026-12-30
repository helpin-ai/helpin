-- Keep the address reserved to recognize late forwards and threaded replies.
ALTER TABLE support_email_routes
    ADD COLUMN IF NOT EXISTS archived_at timestamptz,
    ADD COLUMN IF NOT EXISTS archived_by_id uuid,
    ADD COLUMN IF NOT EXISTS archived_inbound_count bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS archived_last_inbound_at timestamptz,
    ADD COLUMN IF NOT EXISTS archive_alert_stage integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS archive_alert_count bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS archive_claim_until timestamptz,
    ADD COLUMN IF NOT EXISTS archive_ops_alerted boolean NOT NULL DEFAULT false;

-- Start measuring at cutover. updated_at is not a reliable archive timestamp.
UPDATE support_email_routes r
SET active = false, archived_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
FROM support_mailboxes m
WHERE m.workspace_id = r.workspace_id AND m.id = r.mailbox_id AND NOT m.active AND r.active;

UPDATE support_triage_rules t
SET active = false, updated_at = CURRENT_TIMESTAMP
FROM support_mailboxes m
WHERE m.workspace_id = t.workspace_id AND m.id = t.target_mailbox_id AND NOT m.active AND t.active;

CREATE INDEX IF NOT EXISTS idx_support_archived_route_alerts
    ON support_email_routes (archived_last_inbound_at)
    WHERE archived_at IS NOT NULL AND archived_inbound_count > 0 AND NOT active;

-- Both the webhook and worker resolve branded addresses case-insensitively.
CREATE INDEX IF NOT EXISTS idx_support_email_routes_lower_inbound
    ON support_email_routes (LOWER(inbound_address));
