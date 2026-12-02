-- Admin console sign-out ends every admin session issued before it, and each
-- TOTP time step is accepted once for admin sign-in and step-up.
ALTER TABLE users ADD COLUMN IF NOT EXISTS admin_sessions_revoked_at timestamptz;
ALTER TABLE users ADD COLUMN IF NOT EXISTS admin_totp_last_step bigint;
