-- One edit can change several properties. Capture the old/new pairs together,
-- never a description, private comment, blocker reason or other free text.
-- Completion is derived from the workflow state and can be written separately.
CREATE OR REPLACE FUNCTION slack_enqueue_task_update() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  source text := current_setting('helpin.task_actor', true);
  actor text;
BEGIN
  IF split_part(source,':',1)=NEW.id::text THEN
    actor := split_part(source,':',2);
    -- Do not attribute a later, unrelated write in an outer transaction.
    PERFORM set_config('helpin.task_actor','',true);
  END IF;
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',NEW.workspace_id,l.account_id,
    jsonb_strip_nulls(jsonb_build_object(
      'task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'link',l.link_id,
      'actor',actor,
      'state',CASE WHEN OLD.workflow_state_id IS DISTINCT FROM NEW.workflow_state_id THEN jsonb_build_array(OLD.workflow_state_id,NEW.workflow_state_id) END,
      'priority',CASE WHEN OLD.priority IS DISTINCT FROM NEW.priority THEN jsonb_build_array(OLD.priority,NEW.priority) END,
      'severity',CASE WHEN OLD.severity IS DISTINCT FROM NEW.severity THEN jsonb_build_array(OLD.severity,NEW.severity) END,
      'kind',CASE WHEN OLD.task_type IS DISTINCT FROM NEW.task_type THEN jsonb_build_array(OLD.task_type,NEW.task_type) END,
      'deadline',CASE WHEN OLD.deadline IS DISTINCT FROM NEW.deadline THEN jsonb_build_array(OLD.deadline,NEW.deadline) END,
      'blocked',CASE WHEN OLD.blocked IS DISTINCT FROM NEW.blocked THEN NEW.blocked END
    ))::text,'pending',now()
    FROM slack_task_threads l
    WHERE l.task_id=NEW.id AND l.sync_mode='two_way' AND l.comment_id IS NOT NULL
      AND slack_allows_task_threads(l.account_id,l.channel_id);
  RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS slack_task_update ON pm_tasks;
CREATE TRIGGER slack_task_update
AFTER UPDATE OF name,workflow_state_id,priority,severity,task_type,deadline,blocked ON pm_tasks
FOR EACH ROW WHEN (
  OLD.name IS DISTINCT FROM NEW.name OR OLD.workflow_state_id IS DISTINCT FROM NEW.workflow_state_id OR
  OLD.priority IS DISTINCT FROM NEW.priority OR OLD.severity IS DISTINCT FROM NEW.severity OR
  OLD.task_type IS DISTINCT FROM NEW.task_type OR OLD.deadline IS DISTINCT FROM NEW.deadline OR
  OLD.blocked IS DISTINCT FROM NEW.blocked
) EXECUTE FUNCTION slack_enqueue_task_update();
