-- Admin console role (operator or support) and account suspension.
ALTER TABLE users ADD COLUMN IF NOT EXISTS platform_role text;
ALTER TABLE users ADD COLUMN IF NOT EXISTS suspended_at timestamptz;
