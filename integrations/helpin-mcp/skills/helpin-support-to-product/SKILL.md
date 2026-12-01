---
name: helpin-support-to-product
description: Investigate Helpin support evidence, connect it to existing product work and docs, and prepare bounded follow-up tasks. Use for support escalation, recurring issue analysis, and support-to-product handoff through Helpin MCP.
---

# Support to Product

1. Confirm the workspace with `get_current_context`. Read the conversation with `get_support_conversation`. Use `list_conversation_messages` for customer evidence, paging only as far as the investigation requires. Keep unrelated personal information, internal notes, and attachment URLs out of the handoff.
2. Check `linked_task_id` first. If present, inspect that task and reuse it when it covers the issue. If it covers different work, ask before replacing the link. For an unlinked conversation, search accessible tasks by symptom and affected feature. Search Docs when the investigation calls for documentation. Ask the user to choose if several tasks plausibly match.
3. For an authorized handoff, link a matching task with `link_support_conversation_task`. If a new task is needed, call `create_task` with `support_conversation_id`. A successful call creates and links the task. Use a distinct, stable idempotency key for each mutation. With read-only access or an investigation-only request, return the matching task or proposed task and the next action.
4. On `TASK_ALREADY_LINKED`, inspect the existing task and report it if it covers the issue. On `CONVERSATION_TASK_PENDING`, recheck the conversation. On `TASK_CREATED_LINK_FAILED`, resolve the created task key with `get_task` and finish the link if it is still empty. After an ambiguous timeout, check the conversation and search for the task before retrying. Reuse the original key and arguments for a retry of the same operation.
5. Report customer impact, observed evidence, and any uncertainty about cause. Include the conversation and task references and say whether the task was already linked, newly linked, or still needs linking.

Keep customer replies, status and assignment changes, and conversation merges outside this workflow.
