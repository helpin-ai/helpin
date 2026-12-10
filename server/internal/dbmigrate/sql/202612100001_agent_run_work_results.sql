CREATE TABLE IF NOT EXISTS agent_run_work_results (
    run_id uuid NOT NULL CONSTRAINT fk_agent_run_work_results_run REFERENCES agent_runs(id) ON DELETE CASCADE,
    entity_type text NOT NULL,
    entity_id uuid NOT NULL,
    action text NOT NULL,
    detail_type text NOT NULL,
    detail_id text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (run_id, entity_type, entity_id, detail_type, detail_id)
);
