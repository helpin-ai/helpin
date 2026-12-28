ALTER TABLE support_email_verifications
    ADD COLUMN IF NOT EXISTS verified_at timestamptz,
    ADD COLUMN IF NOT EXISTS ai_source_message_id uuid,
    ADD COLUMN IF NOT EXISTS ai_run_id uuid,
    ADD COLUMN IF NOT EXISTS ai_control_version bigint NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_ai_verification_ready ON ai_message_processing (updated_at)
    WHERE status = 'verification_ready';
