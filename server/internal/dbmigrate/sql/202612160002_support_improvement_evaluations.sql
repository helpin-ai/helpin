-- Short-lived, reviewer-scoped evaluation results. No proposal is ever read by
-- customer answers, the coverage dashboard or a production merge operation.
CREATE TABLE IF NOT EXISTS support_improvement_evaluations (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    fingerprint text NOT NULL,
    policy_version text NOT NULL,
    lease_id uuid,
    lease_until timestamptz,
    result jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, user_id, policy_version, fingerprint)
);
CREATE INDEX IF NOT EXISTS idx_support_improvement_evaluations_expiry
    ON support_improvement_evaluations (expires_at);
