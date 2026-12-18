-- One renewable workspace lease. A NULL due_at means the sweep has
-- finished or automatic retries have stopped. No customer text is copied.
CREATE TABLE IF NOT EXISTS support_coverage_rebuild_jobs (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    due_at timestamptz,
    lease_id uuid,
    lease_until timestamptz,
    after_gap_id uuid,
    failures integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_support_coverage_rebuild_due
    ON support_coverage_rebuild_jobs(workspace_id, due_at) WHERE due_at IS NOT NULL;

-- Active gaps have been checked against one another. The job cursor
-- records how far they have been compared against earlier completed gaps.
CREATE TABLE IF NOT EXISTS support_coverage_rebuild_items (
    workspace_id uuid NOT NULL REFERENCES support_coverage_rebuild_jobs(workspace_id) ON DELETE CASCADE,
    gap_id uuid NOT NULL REFERENCES support_coverage_gaps(id) ON DELETE CASCADE,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active', 'done', 'exhausted')),
    attempts integer NOT NULL DEFAULT 0,
    retry_at timestamptz,
    PRIMARY KEY (workspace_id, gap_id)
);
CREATE INDEX IF NOT EXISTS idx_support_coverage_rebuild_page
    ON support_coverage_rebuild_items(workspace_id, state, gap_id);

-- Pick up work left behind by the previous 1,000-gap limit or a partial
-- comparison. Discovery still applies the workspace rollout policy.
INSERT INTO support_coverage_rebuild_jobs(workspace_id, due_at)
SELECT w.id, now() FROM workspaces w JOIN (
    SELECT workspace_id FROM support_coverage_gaps
    WHERE status = 'open' AND COALESCE(metadata ->> 'source', '') <> 'event_detection'
    GROUP BY workspace_id HAVING COUNT(*) > 1000
    UNION
    SELECT workspace_id FROM (
        SELECT DISTINCT ON (workspace_id) workspace_id, metadata FROM support_coverage_cluster_rebuild_runs
        ORDER BY workspace_id, started_at DESC, id DESC
    ) latest WHERE metadata ->> 'embedding_status' IN ('partial','failed')
) backlog ON backlog.workspace_id = w.id
ON CONFLICT (workspace_id) DO NOTHING;
