CREATE INDEX IF NOT EXISTS idx_mcp_audit_connection_context_check
    ON mcp_audit_events (workspace_id, connection_id, created_at DESC)
    WHERE event_type = 'tool.call'
      AND tool_name = 'get_current_context'
      AND outcome = 'success';
