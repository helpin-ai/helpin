-- Keep confirmed historical copies as delivery records on the authored reply.
-- Soft-hiding their former customer messages invokes the inbox projection and unread triggers.
WITH copies AS (
    SELECT received.id, received.message_ids AS old_ids,
           sent.message_ids[array_upper(sent.message_ids, 1)] AS original_id
    FROM support_email_logs received
    JOIN support_conversations conv ON conv.id = received.conversation_id AND conv.workspace_id = received.workspace_id
      AND conv.anonymized_at IS NULL
    JOIN support_email_logs sent ON sent.workspace_id = received.workspace_id
      AND sent.conversation_id = received.conversation_id
      AND sent.direction = 'outbound'
      AND received.rfc_message_id = sent.rfc_message_id
      AND left(sent.rfc_message_id, 44) = '<helpin-' || sent.id::text
      AND sent.from_email <> ''
      AND lower(received.from_email) = lower(sent.from_email)
    JOIN support_messages original ON original.id::text = sent.message_ids[array_upper(sent.message_ids, 1)]
      AND original.workspace_id = sent.workspace_id AND original.conversation_id = sent.conversation_id
      AND original.deleted_at IS NULL
    JOIN support_messages duplicate ON duplicate.id::text = received.message_ids[1]
      AND duplicate.workspace_id = received.workspace_id AND duplicate.conversation_id = received.conversation_id
      AND duplicate.via_channel = 'email' AND duplicate.message_type = 'reply'
      AND duplicate.id::text <> sent.message_ids[array_upper(sent.message_ids, 1)]
    WHERE received.direction = 'inbound' AND cardinality(received.message_ids) = 1
      AND cardinality(sent.message_ids) > 0
), relinked AS (
    UPDATE support_email_logs log SET direction = 'returned', status = 'received',
        message_ids = ARRAY[copies.original_id]
    FROM copies WHERE log.id = copies.id
    RETURNING log.workspace_id, log.conversation_id, copies.old_ids, copies.original_id
)
UPDATE support_messages message SET deleted_at = CURRENT_TIMESTAMP
FROM relinked WHERE message.workspace_id = relinked.workspace_id
  AND message.conversation_id = relinked.conversation_id AND message.id::text = ANY(relinked.old_ids)
  AND message.id::text <> relinked.original_id AND message.deleted_at IS NULL
  AND message.via_channel = 'email' AND message.message_type = 'reply';
