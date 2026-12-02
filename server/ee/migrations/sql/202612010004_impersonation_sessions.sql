-- Read-only "view as user" sessions started from the admin console. The
-- one-time code that opens the app tab is stored only as a SHA-256 hash.
CREATE TABLE IF NOT EXISTS impersonation_sessions (
    id              uuid PRIMARY KEY,
    actor_user_id   uuid NOT NULL,
    target_user_id  uuid NOT NULL,
    reason          text NOT NULL,
    code_hash       text NOT NULL UNIQUE,
    code_expires_at timestamptz NOT NULL,
    code_used_at    timestamptz,
    expires_at      timestamptz NOT NULL,
    ended_at        timestamptz,
    ended_by        text,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS impersonation_sessions_actor_idx
    ON impersonation_sessions (actor_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS impersonation_sessions_target_idx
    ON impersonation_sessions (target_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS impersonation_sessions_created_idx
    ON impersonation_sessions (created_at DESC, id DESC);
