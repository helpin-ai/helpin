ALTER TABLE password_reset_tokens ADD COLUMN IF NOT EXISTS account_version bigint NOT NULL DEFAULT 0;
ALTER TABLE email_verification_tokens ADD COLUMN IF NOT EXISTS account_version bigint NOT NULL DEFAULT 0;
ALTER TABLE oauth_mobile_handoffs ADD COLUMN IF NOT EXISTS mfa_satisfied boolean NOT NULL DEFAULT false;
