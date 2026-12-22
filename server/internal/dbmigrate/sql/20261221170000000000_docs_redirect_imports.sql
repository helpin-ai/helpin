CREATE TABLE IF NOT EXISTS docs_redirect_imports (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    filename text NOT NULL,
    created integer NOT NULL,
    updated integer NOT NULL,
    snapshot text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    restored_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_docs_redirect_imports_ws_created
    ON docs_redirect_imports (workspace_id, created_at DESC);
