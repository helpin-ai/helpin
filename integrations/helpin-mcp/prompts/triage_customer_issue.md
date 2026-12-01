# Triage a customer issue

Start with `list_support_conversation_tasks`. Review the subject and all pages of visible linked tasks. Reuse a matching primary or related task and report its key. If several cover the same issue, present their keys and titles for a choice. Read relevant public messages when more evidence is needed.

Search existing tasks before creating work. For an authorized addition, use `link_support_conversation_task` with `related: true`. Create a separate task first if needed. Use `create_task` with `support_conversation_id` for the first task on an unlinked conversation. Change the primary only on explicit request with `replace_primary` set to the current primary task ID (or `none` if unset). After a partial failure or timeout, check the linked tasks and repair the missing link with the existing task. Retry the same operation with its original key and arguments.

Report evidence, uncertainty, and link status. On read-only connections, propose the next action. Keep customer replies outside this workflow.
