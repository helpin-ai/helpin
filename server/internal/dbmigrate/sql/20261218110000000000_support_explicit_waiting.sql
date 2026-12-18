-- The reason is the conversation status. Only a new explicit action starts a wait.
ALTER TABLE support_conversations ADD COLUMN IF NOT EXISTS waiting_since timestamptz;

-- Keep the shared and personal contribution functions in sync with the
-- unsnoozed list queries. The independent snoozed bucket remains unchanged.
CREATE OR REPLACE FUNCTION support_refresh_user_core_counters(
    target_conversation_id UUID,
    target_user_id UUID
)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    conversation support_conversations%ROWTYPE;
    personal_state support_conversation_user_states%ROWTYPE;
    scope_id TEXT;
    ai_active BOOLEAN;
    ai_resolved BOOLEAN;
    human_inbox BOOLEAN;
    waiting BOOLEAN;
    support_member BOOLEAN;
    effective_unread BOOLEAN;
BEGIN
    SELECT * INTO conversation FROM support_conversations WHERE id = target_conversation_id;
    SELECT * INTO personal_state
    FROM support_conversation_user_states
    WHERE conversation_id = target_conversation_id AND user_id = target_user_id;
    IF conversation.id IS NULL OR personal_state.user_id IS NULL THEN
        RETURN;
    END IF;

    scope_id := COALESCE(conversation.mailbox_id::TEXT, 'shared');
    ai_active := COALESCE(conversation.human_takeover, FALSE) = FALSE
        AND (COALESCE(conversation.flow_state, '') = 'ai_handling'
             OR (COALESCE(conversation.flow_state, '') = '' AND COALESCE(conversation.ai_state, '') = 'pending'));
    ai_resolved := COALESCE(conversation.human_takeover, FALSE) = FALSE
        AND (COALESCE(conversation.flow_state, '') = 'resolved_by_ai'
             OR (COALESCE(conversation.flow_state, '') = '' AND COALESCE(conversation.ai_state, '') = 'resolved'));
    human_inbox := conversation.status = 'open'
        AND ((NOT ai_active AND NOT ai_resolved)
             OR conversation.ai_state = 'escalated'
             OR conversation.customer_requested_human_at IS NOT NULL);
    waiting := conversation.status IN ('waiting_on_customer', 'waiting_on_team');
    support_member := conversation.status NOT IN ('resolved', 'spam') AND NOT ai_resolved;
    effective_unread := personal_state.unread_customer_message_count > 0 OR personal_state.manually_unread;

    IF conversation.merged_into_id IS NOT NULL OR conversation.snoozed_until IS NOT NULL THEN
        ai_active := FALSE; ai_resolved := FALSE; human_inbox := FALSE;
        waiting := FALSE; support_member := FALSE;
    END IF;

    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'inbox', human_inbox::INTEGER::SMALLINT,
        (human_inbox AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (human_inbox AND effective_unread)::INTEGER::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'mine',
        (human_inbox AND personal_state.relevance_mask <> 0)::INTEGER::SMALLINT,
        (human_inbox AND personal_state.relevance_mask <> 0 AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (human_inbox AND personal_state.relevance_mask <> 0 AND effective_unread)::INTEGER::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'waiting',
        (waiting)::INTEGER::SMALLINT,
        (waiting AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (waiting AND effective_unread)::INTEGER::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'ai_active', ai_active::INTEGER::SMALLINT,
        (ai_active AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (ai_active AND effective_unread)::INTEGER::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'unassigned',
        (human_inbox AND conversation.assigned_agent_id IS NULL AND conversation.assigned_user_id IS NULL)::INTEGER::SMALLINT,
        (human_inbox AND conversation.assigned_agent_id IS NULL AND conversation.assigned_user_id IS NULL
            AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (human_inbox AND conversation.assigned_agent_id IS NULL AND conversation.assigned_user_id IS NULL
            AND effective_unread)::INTEGER::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'user', personal_state.user_id::TEXT, 'support', support_member::INTEGER::SMALLINT,
        (support_member AND conversation.needs_human_reply)::INTEGER::SMALLINT,
        (support_member AND effective_unread)::INTEGER::SMALLINT);
END;
$$;

CREATE OR REPLACE FUNCTION support_refresh_core_counters(target_conversation_id UUID)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    conversation support_conversations%ROWTYPE;
    personal_state support_conversation_user_states%ROWTYPE;
    scope_id TEXT;
    ai_active BOOLEAN;
    ai_resolved BOOLEAN;
    human_inbox BOOLEAN;
    waiting BOOLEAN;
    support_member BOOLEAN;
BEGIN
    SELECT * INTO conversation
    FROM support_conversations
    WHERE id = target_conversation_id;
    IF NOT FOUND THEN
        RETURN;
    END IF;

    scope_id := COALESCE(conversation.mailbox_id::TEXT, 'shared');
    ai_active := COALESCE(conversation.human_takeover, FALSE) = FALSE
        AND (COALESCE(conversation.flow_state, '') = 'ai_handling'
             OR (COALESCE(conversation.flow_state, '') = '' AND COALESCE(conversation.ai_state, '') = 'pending'));
    ai_resolved := COALESCE(conversation.human_takeover, FALSE) = FALSE
        AND (COALESCE(conversation.flow_state, '') = 'resolved_by_ai'
             OR (COALESCE(conversation.flow_state, '') = '' AND COALESCE(conversation.ai_state, '') = 'resolved'));
    human_inbox := conversation.status = 'open'
        AND ((NOT ai_active AND NOT ai_resolved)
             OR conversation.ai_state = 'escalated'
             OR conversation.customer_requested_human_at IS NOT NULL);
    waiting := conversation.status IN ('waiting_on_customer', 'waiting_on_team');
    support_member := conversation.status NOT IN ('resolved', 'spam') AND NOT ai_resolved;

    IF conversation.merged_into_id IS NOT NULL OR conversation.snoozed_until IS NOT NULL THEN
        ai_active := FALSE; ai_resolved := FALSE; human_inbox := FALSE;
        waiting := FALSE; support_member := FALSE;
    END IF;

    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'shared', 'shared', 'inbox', human_inbox::INTEGER::SMALLINT,
        (human_inbox AND conversation.needs_human_reply)::INTEGER::SMALLINT, 0::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'shared', 'shared', 'waiting', (waiting)::INTEGER::SMALLINT,
        (waiting AND conversation.needs_human_reply)::INTEGER::SMALLINT, 0::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'shared', 'shared', 'ai_active', ai_active::INTEGER::SMALLINT,
        (ai_active AND conversation.needs_human_reply)::INTEGER::SMALLINT, 0::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'shared', 'shared', 'unassigned',
        (human_inbox AND conversation.assigned_agent_id IS NULL AND conversation.assigned_user_id IS NULL)::INTEGER::SMALLINT,
        (human_inbox AND conversation.assigned_agent_id IS NULL AND conversation.assigned_user_id IS NULL
            AND conversation.needs_human_reply)::INTEGER::SMALLINT, 0::SMALLINT);
    PERFORM support_apply_core_counter_contribution(conversation.id, conversation.workspace_id, scope_id,
        'shared', 'shared', 'support', support_member::INTEGER::SMALLINT,
        (support_member AND conversation.needs_human_reply)::INTEGER::SMALLINT, 0::SMALLINT);

    FOR personal_state IN
        SELECT * FROM support_conversation_user_states
        WHERE conversation_id = conversation.id
    LOOP
        PERFORM support_refresh_user_core_counters(conversation.id, personal_state.user_id);
    END LOOP;
END;
$$;

-- Existing waits have no start time. Preserve assignments, snoozes, read
-- state and activity. Replaying the migration leaves newly marked waits alone.
UPDATE support_conversations SET status = 'open'
WHERE status IN ('waiting', 'waiting_on_customer') AND waiting_since IS NULL;

-- The old inferred waits were already Open, so a status trigger would miss them.
DO $$
DECLARE
    target_id uuid;
BEGIN
    FOR target_id IN
        SELECT id FROM support_conversations
        WHERE status = 'open' AND last_public_sender_type = 'user'
          AND NOT COALESCE(customer_awaiting_response, FALSE)
        ORDER BY id FOR UPDATE
    LOOP
        PERFORM support_refresh_core_counters(target_id);
    END LOOP;
END;
$$;

-- Recalculate old pauses with each policy's business calendar. Preserve
-- accumulated pause seconds, achieved targets and all prior breaches.
INSERT INTO support_sla_work (conversation_id, workspace_id, enqueued_at)
SELECT conversation_id, workspace_id, now() FROM support_conversation_slas
WHERE paused_since IS NOT NULL AND resolution_achieved_at IS NULL
ON CONFLICT (conversation_id) DO NOTHING;

-- Saved built-in defaults used to serialize the full set of default states.
-- Remove only those old defaults. Keep custom views and deliberate subsets.
UPDATE support_inbox_views SET filters = filters - 'states'
WHERE view_type IN ('default', 'team')
  AND filters->>'states' = 'open,waiting_on_customer'
  AND COALESCE(filters->>'nav_filter', 'inbox') IN ('inbox', 'mine', 'snoozed');

-- Channels and automation can also close or reopen a thread. Keep their
-- partial updates from leaving stale timestamps or resetting a follow-up.
CREATE OR REPLACE FUNCTION support_set_waiting_since()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status NOT IN ('waiting_on_customer', 'waiting_on_team') THEN
        NEW.waiting_since := NULL;
    ELSIF TG_OP = 'UPDATE' AND NEW.status = OLD.status THEN
        NEW.waiting_since := OLD.waiting_since;
    ELSIF TG_OP = 'UPDATE' AND NEW.waiting_since IS NOT DISTINCT FROM OLD.waiting_since THEN
        NEW.waiting_since := statement_timestamp();
    ELSE
        NEW.waiting_since := COALESCE(NEW.waiting_since, statement_timestamp());
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS support_conversation_waiting_since ON support_conversations;
CREATE TRIGGER support_conversation_waiting_since
BEFORE INSERT OR UPDATE OF status, waiting_since ON support_conversations
FOR EACH ROW EXECUTE FUNCTION support_set_waiting_since();

CREATE INDEX IF NOT EXISTS idx_support_conversations_waiting
ON support_conversations (workspace_id, status, waiting_since, id)
WHERE status IN ('waiting_on_customer', 'waiting_on_team')
  AND merged_into_id IS NULL AND snoozed_until IS NULL;
