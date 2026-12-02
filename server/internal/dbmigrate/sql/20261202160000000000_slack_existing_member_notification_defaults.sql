-- Bring existing linked members in every workspace onto the direct-alert defaults.
-- Per-category choices in notify_categories still take precedence, including
-- explicit opt-outs saved through either the current UI or legacy family switches.
-- Customer replies and other activity rows keep their existing defaults/choices.
UPDATE slack_members
SET notify_assignments = true,
    notify_mentions = true
WHERE notify_assignments = false OR notify_mentions = false;
