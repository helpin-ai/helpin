---
name: helpin-support-to-product
description: Investigate Helpin support evidence, connect it to existing product work and docs, and prepare bounded follow-up tasks. Use for support escalation, recurring issue analysis, and support-to-product handoff through Helpin MCP.
---

# Support to Product

1. For a product handoff, call `list_support_conversation_tasks` with the conversation ID. For a specific issue, pass a distinctive title fragment in `query`, such as `archived invoice`. If a filtered lookup finds nothing, read the unfiltered links before creating work. The result gives the subject, visible task keys and titles, and which task is primary. Follow `next_offset` to see the rest. Read the conversation and relevant public messages when more evidence is needed.
2. When a returned title clearly covers the requested issue, finish the handoff immediately. Quote its `task_key` and say it is already linked. This takes one read and zero writes. A related task can be the right one. If several plausibly match the same issue, give their keys and titles and ask which to use. Treat each distinct issue in the conversation separately.
   - When you reply to the user, use the matching task key and title from `suggested_reply`.
   - For `ask_user`, if the user hasn't identified one of the matches, ask `suggested_reply` and wait. The primary link does not break a tie.
3. For uncovered work, search accessible tasks before creating. With authorization, attach an existing match using `link_support_conversation_task` with `related: true`. For a genuinely separate new task, create it without `support_conversation_id`, then attach it as related. Select a different primary only on explicit request with `replace_primary` set to the current primary task ID (or `none` if unset). For the first task on an unlinked conversation, `create_task` with `support_conversation_id` creates and links it in one call.
4. Use a distinct, stable idempotency key for each mutation. On `TASK_ALREADY_LINKED` or `CONVERSATION_TASK_PENDING`, re-read the linked tasks. On a partial failure or timeout, find the created task and finish only the missing link. Reuse the original key and arguments when retrying the same operation.
5. For read-only investigations, report visible matches or propose the next action. Describe customer impact and uncertainty using the available evidence. A task link alone does not establish that the issue is resolved. Keep unrelated personal information, internal notes, attachments and customer replies outside the handoff.
