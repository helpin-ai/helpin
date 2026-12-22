-- Null mode is reserved for support handoffs, DMs and unclassified legacy links.
ALTER TABLE slack_task_threads
  ADD COLUMN IF NOT EXISTS link_id uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN IF NOT EXISTS sync_mode text CHECK (sync_mode IN ('linked','import','two_way')),
  ADD COLUMN IF NOT EXISTS source_url text,
  ADD COLUMN IF NOT EXISTS channel_label text,
  ADD COLUMN IF NOT EXISTS can_send boolean;
CREATE UNIQUE INDEX IF NOT EXISTS slack_task_link_id ON slack_task_threads(link_id);
CREATE INDEX IF NOT EXISTS slack_threads_by_task ON slack_task_threads(task_id,account_id);
UPDATE slack_task_threads l
SET sync_mode='two_way',source_url=c.slack_permalink,channel_label=c.slack_discussion_channel
FROM pm_comments c WHERE l.comment_id=c.id AND l.sync_mode IS NULL;

-- Move the delivery promise to the live status label. Leave edited text alone.
UPDATE pm_comments c
SET body='Slack discussion in #' || c.slack_discussion_channel
FROM slack_task_threads l
WHERE l.comment_id=c.id AND c.body='Replies in this discussion are shared with #' || c.slack_discussion_channel || '.';

-- Only shared discussions queue outbound work. The worker checks again at delivery.
CREATE OR REPLACE FUNCTION slack_enqueue_task_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
         json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'completed',
           CASE WHEN TG_OP='UPDATE' THEN NEW.completed AND NOT OLD.completed ELSE false END)::text,'pending',now()
    FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
    JOIN slack_channel_routes r ON r.account_id=l.account_id AND r.channel_id=l.channel_id AND r.purpose='pm'
    WHERE l.task_id=NEW.id AND l.sync_mode='two_way' AND l.comment_id IS NOT NULL;
  RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION slack_enqueue_linked_comment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
         json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'comment',NEW.id)::text,'pending',now()
    FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
    JOIN slack_channel_routes r ON r.account_id=l.account_id AND r.channel_id=l.channel_id AND r.purpose='pm'
    WHERE l.sync_mode='two_way' AND l.comment_id=NEW.parent_id AND l.task_id=NEW.entity_id;
  RETURN NEW;
END $$;
