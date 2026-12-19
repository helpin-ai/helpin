-- A replay is private until a reviewer publishes it. In particular these
-- rows never enter the daily worker's unmaterialized findings query.
CREATE TABLE support_improvement_rebuilds (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    requested_by uuid NOT NULL,
    status text NOT NULL CHECK (status IN
        ('queued','analyzing','reconciling','failed','ready','applied','discarded','undone')),
    generation int NOT NULL DEFAULT 1,
    total int NOT NULL DEFAULT 0,
    processed int NOT NULL DEFAULT 0,
    excluded int NOT NULL DEFAULT 0,
    groups int NOT NULL DEFAULT 0,
    compared int NOT NULL DEFAULT 0,
    added int NOT NULL DEFAULT 0,
    retired int NOT NULL DEFAULT 0,
    preserved int NOT NULL DEFAULT 0,
    failure text NOT NULL DEFAULT '',
    snapshot text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX support_improvement_single_preview ON support_improvement_rebuilds(workspace_id)
    WHERE status IN ('queued','analyzing','reconciling','failed','ready');
CREATE INDEX support_improvement_recent_rebuild ON support_improvement_rebuilds(workspace_id, created_at DESC);

-- One entry for each public customer exchange between resolutions. No
-- transcripts, prompts or raw provider errors are copied into the work queue.
CREATE TABLE support_improvement_rebuild_sources (
    workspace_id uuid NOT NULL,
    rebuild_id uuid NOT NULL,
    seq bigint NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL,
    mailbox_id uuid,
    source_updated_at timestamptz NOT NULL,
    segment_start uuid NOT NULL,
    customer_at timestamptz NOT NULL,
    excluded boolean NOT NULL DEFAULT false,
    analysis jsonb,
    evidence jsonb,
    fingerprint text,
    normalized_need text,
    embedding vector(1536),
    group_id uuid,
    -- Preserve the chronological grouping across refreshes. A later
    -- comparison may split it when human decisions differ by report.
    original_group_id uuid,
    is_seed boolean NOT NULL DEFAULT false,
    proposal jsonb,
    matched_id uuid,
    compared boolean NOT NULL DEFAULT false,
    PRIMARY KEY (rebuild_id, seq),
    FOREIGN KEY (workspace_id, rebuild_id) REFERENCES support_improvement_rebuilds(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX support_improvement_rebuild_conversation ON support_improvement_rebuild_sources(rebuild_id, conversation_id);
CREATE INDEX support_improvement_rebuild_group ON support_improvement_rebuild_sources(rebuild_id, group_id);
CREATE INDEX support_improvement_rebuild_candidates ON support_improvement_rebuild_sources(rebuild_id, mailbox_id, seq)
    WHERE is_seed AND NOT excluded;
CREATE INDEX support_improvement_rebuild_remaining ON support_improvement_rebuild_sources(rebuild_id,seq)
    WHERE group_id IS NOT NULL AND NOT compared AND NOT excluded;

CREATE TABLE support_improvement_rebuild_previous (
    workspace_id uuid NOT NULL,
    rebuild_id uuid NOT NULL,
    gap_id uuid NOT NULL,
    retire boolean NOT NULL,
    PRIMARY KEY (rebuild_id,gap_id),
    FOREIGN KEY (workspace_id, rebuild_id) REFERENCES support_improvement_rebuilds(workspace_id,id) ON DELETE CASCADE
);
