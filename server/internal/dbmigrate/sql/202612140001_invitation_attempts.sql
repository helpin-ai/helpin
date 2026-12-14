CREATE TABLE IF NOT EXISTS invitation_attempts (
    id bigserial PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_invitation_attempt_sender ON invitation_attempts (user_id, created_at);
