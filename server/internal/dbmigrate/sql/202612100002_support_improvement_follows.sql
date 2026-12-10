CREATE TABLE IF NOT EXISTS support_improvement_follows (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    gap_id uuid NOT NULL REFERENCES support_coverage_gaps(id) ON DELETE CASCADE,
    decision text NOT NULL DEFAULT 'watch',
    followed_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, user_id, gap_id)
);
