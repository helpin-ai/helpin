ALTER TABLE pm_comments ADD COLUMN IF NOT EXISTS mcp_client_name text;
ALTER TABLE crm_activities ADD COLUMN IF NOT EXISTS mcp_client_name text;
ALTER TABLE docs_change_proposals ADD COLUMN IF NOT EXISTS mcp_client_name text;
