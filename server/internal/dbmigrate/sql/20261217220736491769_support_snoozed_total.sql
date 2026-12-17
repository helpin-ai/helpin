-- Migration: support_snoozed_total

-- Snoozed has a shared total per mailbox, with no unread or reply badge.
-- The existing core counter delete trigger removes all contributions.
CREATE OR REPLACE FUNCTION support_refresh_snoozed_counter()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM support_apply_core_counter_contribution(
        NEW.id, NEW.workspace_id, COALESCE(NEW.mailbox_id::TEXT, 'shared'),
        'shared', 'shared', 'snoozed',
        (NEW.snoozed_until IS NOT NULL AND NEW.merged_into_id IS NULL
            AND NEW.status NOT IN ('resolved', 'spam'))::INTEGER::SMALLINT,
        0::SMALLINT, 0::SMALLINT);
    RETURN NEW;
END;
$$;

-- Avoid creating a zero contribution for every unsnoozed conversation.
DROP TRIGGER IF EXISTS support_snoozed_counter_inserted ON support_conversations;
CREATE TRIGGER support_snoozed_counter_inserted
AFTER INSERT ON support_conversations
FOR EACH ROW WHEN (NEW.snoozed_until IS NOT NULL)
EXECUTE FUNCTION support_refresh_snoozed_counter();

DROP TRIGGER IF EXISTS support_snoozed_counter_updated ON support_conversations;
CREATE TRIGGER support_snoozed_counter_updated
AFTER UPDATE OF snoozed_until, status, merged_into_id, mailbox_id ON support_conversations
FOR EACH ROW WHEN (OLD.snoozed_until IS NOT NULL OR NEW.snoozed_until IS NOT NULL)
EXECUTE FUNCTION support_refresh_snoozed_counter();

-- Seed existing snoozes through the same idempotent contribution mechanism.
DO $$
BEGIN
    PERFORM support_apply_core_counter_contribution(
        id, workspace_id, COALESCE(mailbox_id::TEXT, 'shared'),
        'shared', 'shared', 'snoozed', 1::SMALLINT, 0::SMALLINT, 0::SMALLINT)
    FROM support_conversations
    WHERE snoozed_until IS NOT NULL AND merged_into_id IS NULL
      AND status NOT IN ('resolved', 'spam');
END;
$$;
