-- Refresh tokens issued before this time are rejected ("sign out everywhere").
ALTER TABLE users ADD COLUMN IF NOT EXISTS sessions_revoked_at timestamptz;
