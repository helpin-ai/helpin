-- Snapshot existing custom names once. Later settings inserts default to false.
ALTER TABLE crm_meeting_settings ADD COLUMN IF NOT EXISTS legacy_custom_notetaker_name boolean;
UPDATE crm_meeting_settings
SET legacy_custom_notetaker_name = btrim(bot_name) NOT IN ('', 'Helpin.ai Notetaker')
WHERE legacy_custom_notetaker_name IS NULL;
ALTER TABLE crm_meeting_settings
    ALTER COLUMN legacy_custom_notetaker_name SET DEFAULT false,
    ALTER COLUMN legacy_custom_notetaker_name SET NOT NULL;
