ALTER TABLE mcp_audit_events
    ADD COLUMN IF NOT EXISTS access_route text,
    ADD COLUMN IF NOT EXISTS request_client text;
