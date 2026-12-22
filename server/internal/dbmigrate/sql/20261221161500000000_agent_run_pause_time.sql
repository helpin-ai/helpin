-- A run can pause several times. Only the current request belongs in Waiting.
ALTER TABLE agent_runs ADD COLUMN IF NOT EXISTS paused_at timestamptz;

-- A pending request is the only reliable clock for an existing human wait.
UPDATE agent_runs AS r
SET paused_at = pending.since
FROM (
    SELECT workspace_id, run_id, max(created_at) AS since
    FROM agent_run_interactions
    WHERE status = 'pending' AND resolved_at IS NULL
    GROUP BY workspace_id, run_id
) AS pending
WHERE r.workspace_id = pending.workspace_id AND r.id = pending.run_id
  AND r.status = 'paused' AND r.paused_at IS NULL
  AND r.pause_reason IN ('human_input', 'human_approval', 'authentication')
  AND pending.since >= r.created_at;
