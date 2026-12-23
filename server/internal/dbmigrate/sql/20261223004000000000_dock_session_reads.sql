-- One initial cursor per viewer and one per viewed run, including multi-turn chats.
CREATE TABLE IF NOT EXISTS dock_session_reads (
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL,
    scope text NOT NULL,
    through timestamptz NOT NULL,
    sequence bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, user_id, scope)
);
