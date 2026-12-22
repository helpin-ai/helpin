-- Do not start sending from a previously paused or unverified link when the
-- old audience check goes away. Keep its discussion and imported replies.
DO $$
BEGIN
  IF to_regprocedure('slack_allows_task_threads(uuid,text)') IS NULL THEN
    UPDATE slack_task_threads l
       SET sync_mode=CASE WHEN EXISTS (SELECT 1 FROM slack_channel_routes r
             WHERE r.account_id=l.account_id AND r.channel_id=l.channel_id AND r.purpose='pm')
             THEN 'import' ELSE 'linked' END, can_send=NULL
     WHERE l.sync_mode IN ('import','two_way') AND
       ((l.sync_mode='two_way' AND l.can_send IS NOT TRUE)
        OR NOT EXISTS (SELECT 1 FROM slack_channel_routes r
           WHERE r.account_id=l.account_id AND r.channel_id=l.channel_id AND r.purpose='pm'));
  END IF;
END $$;

CREATE OR REPLACE FUNCTION slack_allows_task_threads(account uuid, channel text)
RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT NOT EXISTS (SELECT 1 FROM slack_channel_routes r
    WHERE r.account_id=$1 AND r.channel_id=$2 AND r.purpose<>'pm')
$$;

-- Only shared discussions queue outbound work. The worker checks again at delivery.
CREATE OR REPLACE FUNCTION slack_enqueue_task_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
         json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'completed',
           CASE WHEN TG_OP='UPDATE' THEN NEW.completed AND NOT OLD.completed ELSE false END)::text,'pending',now()
    FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
    WHERE slack_allows_task_threads(l.account_id,l.channel_id)
      AND l.task_id=NEW.id AND l.sync_mode='two_way' AND l.comment_id IS NOT NULL;
  RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION slack_enqueue_linked_comment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
         json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'comment',NEW.id)::text,'pending',now()
    FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
    WHERE slack_allows_task_threads(l.account_id,l.channel_id)
      AND l.sync_mode='two_way' AND l.comment_id=NEW.parent_id AND l.task_id=NEW.entity_id;
  RETURN NEW;
END $$;
