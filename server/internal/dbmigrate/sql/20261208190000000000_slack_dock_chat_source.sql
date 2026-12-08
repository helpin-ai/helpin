ALTER TABLE dock_chats
    ADD COLUMN IF NOT EXISTS slack_permalink text,
    ADD COLUMN IF NOT EXISTS slack_channel_label text,
    ADD COLUMN IF NOT EXISTS slack_parent_excerpt text,
    ADD COLUMN IF NOT EXISTS slack_parent_author text;

-- Older runs kept Slack's thread permalink in their trigger. A successor run
-- started from Helpin may have none, so consider the chat's whole run history.
WITH sources AS (
    SELECT DISTINCT ON (c.id) c.id, c.workspace_id, r.input #>> '{trigger,context,slack_permalink}' AS permalink
    FROM dock_chats c
    JOIN agent_runs r ON r.dock_chat_id = c.id AND r.workspace_id = c.workspace_id
    WHERE c.slack_thread AND NULLIF(c.slack_permalink, '') IS NULL
      AND r.input #>> '{trigger,context,dock_chat_id}' = c.id::text
      AND r.input #>> '{trigger,context,slack_permalink}' ~ '^https://([a-z0-9-]+\.)*slack(-gov)?\.com/archives/[A-Za-z0-9]+/p[0-9]+([?].*)?$'
    ORDER BY c.id, r.created_at DESC, r.id DESC
), channels AS (
    SELECT sources.*, split_part(permalink, '/', 5) AS channel_id FROM sources
)
UPDATE dock_chats c
SET slack_permalink = s.permalink,
    slack_channel_label = COALESCE(NULLIF(c.slack_channel_label, ''),
        CASE WHEN s.channel_id LIKE 'D%' THEN 'DM' ELSE (
            SELECT '#' || ltrim(min(route.channel_name), '#')
            FROM support_channel_accounts a
            LEFT JOIN slack_channel_ids ids ON ids.account_id = a.id AND ids.channel_id = s.channel_id
            JOIN slack_channel_routes route ON route.account_id = a.id
                AND route.channel_id = COALESCE(ids.routing_id, s.channel_id)
            WHERE a.workspace_id = s.workspace_id AND a.provider = 'slack' AND route.channel_name <> ''
            HAVING count(DISTINCT route.channel_name) = 1
        ) END)
FROM channels s WHERE c.id = s.id;
