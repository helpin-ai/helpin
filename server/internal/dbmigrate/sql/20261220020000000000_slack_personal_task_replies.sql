-- Personal OAuth grants are separate from the workspace bot and account links.
-- An account link by itself never authorizes a message as the member.
CREATE TABLE IF NOT EXISTS slack_task_reply_grants (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id uuid NOT NULL,
  user_id uuid NOT NULL,
  slack_user text NOT NULL,
  member_id uuid NOT NULL REFERENCES workspace_members(id) ON DELETE CASCADE,
  token_encrypted text NOT NULL,
  granted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  expires_at timestamptz,
  UNIQUE(account_id,user_id),
  FOREIGN KEY(account_id,user_id) REFERENCES slack_members(account_id,user_id) ON DELETE CASCADE
);

-- Slack can omit blocks on events or historical messages. Keep a receipt
-- without a copy of the message, so those replies never import as new comments.
CREATE TABLE IF NOT EXISTS slack_task_reply_receipts (
  account_id uuid NOT NULL REFERENCES support_channel_accounts(id) ON DELETE CASCADE,
  channel_id text NOT NULL,
  message_ts text NOT NULL,
  delivery_id uuid NOT NULL UNIQUE,
  PRIMARY KEY(account_id,channel_id,message_ts)
);

CREATE OR REPLACE FUNCTION slack_clear_task_reply_grants() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_TABLE_NAME='workspace_members' THEN
    DELETE FROM slack_task_reply_grants WHERE member_id=NEW.id;
  ELSE
    DELETE FROM slack_task_reply_grants WHERE account_id=NEW.id;
    DELETE FROM slack_install_states WHERE workspace_id=NEW.workspace_id AND state_hash LIKE 'task-reply:%';
  END IF;
  RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS slack_clear_installation_grants ON support_channel_accounts;
CREATE TRIGGER slack_clear_installation_grants AFTER UPDATE OF disabled_at ON support_channel_accounts
FOR EACH ROW WHEN (NEW.provider='slack' AND NEW.disabled_at IS NOT NULL)
EXECUTE FUNCTION slack_clear_task_reply_grants();
DROP TRIGGER IF EXISTS slack_clear_member_grants ON workspace_members;
CREATE TRIGGER slack_clear_member_grants AFTER UPDATE OF status,user_id ON workspace_members
FOR EACH ROW WHEN (NEW.status IS DISTINCT FROM 'active' OR NEW.user_id IS DISTINCT FROM OLD.user_id)
EXECUTE FUNCTION slack_clear_task_reply_grants();

-- Pin the grant at the time of writing. A delayed job cannot pick up a new
-- permission, an unrelated installation or a different user's credential.
CREATE OR REPLACE FUNCTION slack_enqueue_linked_comment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
  SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
    jsonb_strip_nulls(jsonb_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,
      'comment',NEW.id,'link',l.link_id,'grant',g.id))::text,'pending',now()
    FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
    LEFT JOIN slack_task_reply_grants g ON g.account_id=l.account_id AND g.user_id=NEW.author_id
      AND (g.expires_at IS NULL OR g.expires_at>now())
      AND NEW.agent_id IS NULL AND NEW.agent_run_id IS NULL AND coalesce(NEW.agent_name,'')=''
      AND coalesce(NEW.mcp_client_name,'')='' AND NEW.slack_permalink IS NULL
    WHERE slack_allows_task_threads(l.account_id,l.channel_id)
      AND l.sync_mode='two_way' AND l.comment_id=NEW.parent_id AND l.task_id=NEW.entity_id;
  RETURN NEW;
END $$;
