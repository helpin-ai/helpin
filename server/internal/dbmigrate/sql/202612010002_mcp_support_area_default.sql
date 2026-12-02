-- SQL-only installations originally omitted Support. Installations using the
-- model default already include it (and CRM). Preserve saved workspace policies.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM pg_attrdef d
        JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
        WHERE d.adrelid = 'mcp_workspace_policies'::regclass
          AND a.attname = 'allowed_toolsets'
          AND pg_get_expr(d.adbin, d.adrelid) = format('%L::jsonb', '["context","pm","docs","agents"]'::jsonb)
    ) THEN
        ALTER TABLE mcp_workspace_policies ALTER COLUMN allowed_toolsets
            SET DEFAULT '["context","pm","docs","support","agents"]'::jsonb;
    END IF;
END $$;
