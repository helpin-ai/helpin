-- Migration: support_handoff_needs_reply

CREATE OR REPLACE FUNCTION project_support_conversation_workload()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    ai_owns_response BOOLEAN;
    last_response_at TIMESTAMPTZ;
    last_response_id UUID;
BEGIN
    IF NEW.status IN ('resolved', 'spam') THEN
        NEW.customer_awaiting_response := FALSE;
        NEW.needs_human_reply := FALSE;
        NEW.unanswered_customer_message_count := 0;
        RETURN NEW;
    END IF;

    -- Resolving/spamming deliberately clears the workload projection, but a
    -- later reopen must restore it when the newest surviving public reply is
    -- still from the customer. Derive the burst again rather than trusting
    -- the zeroed value left by the terminal state.
    IF TG_OP = 'UPDATE'
       AND OLD.status IN ('resolved', 'spam')
       AND NEW.status NOT IN ('resolved', 'spam')
       AND NEW.last_public_sender_type = 'customer' THEN
        SELECT created_at, id INTO last_response_at, last_response_id
        FROM support_messages
        WHERE conversation_id = NEW.id
          AND deleted_at IS NULL
          AND system_event_type IS NULL
          AND message_type = 'reply'
          AND is_internal = FALSE
          AND sender_type <> 'customer'
        ORDER BY created_at DESC, id DESC
        LIMIT 1;

        SELECT COUNT(*)::INTEGER INTO NEW.unanswered_customer_message_count
        FROM support_messages
        WHERE conversation_id = NEW.id
          AND deleted_at IS NULL
          AND system_event_type IS NULL
          AND message_type = 'reply'
          AND is_internal = FALSE
          AND sender_type = 'customer'
          AND (last_response_at IS NULL OR (created_at, id) > (last_response_at, last_response_id));
        NEW.customer_awaiting_response := NEW.unanswered_customer_message_count > 0;
    END IF;

    -- A public AI acknowledgment still leaves the customer waiting for the
    -- team. Derive this here so message inserts, edits and routing agree.
    -- The public sender and personal read cursors remain unchanged.
    IF NEW.last_public_sender_type = 'ai' AND NEW.ai_escalated_at IS NOT NULL THEN
        NEW.customer_awaiting_response := NEW.status = 'open'
            AND NEW.ai_state IS NOT DISTINCT FROM 'escalated'
            AND NEW.human_takeover IS TRUE
            AND (NEW.ai_resumed_at IS NULL OR NEW.ai_escalated_at > NEW.ai_resumed_at)
            AND NEW.merged_into_id IS NULL AND NEW.anonymized_at IS NULL;
    END IF;

    ai_owns_response := COALESCE((COALESCE(NEW.human_takeover, FALSE) = FALSE
        AND (
            NEW.flow_state = 'ai_handling'
            OR (NEW.flow_state IS NULL AND NEW.ai_state = 'pending')
        )), FALSE);
    NEW.needs_human_reply := NEW.customer_awaiting_response AND NOT ai_owns_response;
    RETURN NEW;
END;
$$;

-- Restore outstanding handoffs without changing activity or personal unread.
-- The workload and counter triggers update the shared Inbox totals.
UPDATE support_conversations
SET customer_awaiting_response = TRUE
WHERE status = 'open' AND ai_state = 'escalated' AND human_takeover IS TRUE
  AND ai_escalated_at IS NOT NULL
  AND (ai_resumed_at IS NULL OR ai_escalated_at > ai_resumed_at)
  AND last_public_sender_type = 'ai'
  AND merged_into_id IS NULL AND anonymized_at IS NULL
  AND (NOT customer_awaiting_response OR NOT needs_human_reply);
