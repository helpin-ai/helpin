# Triage a customer issue

Read the conversation and the public messages needed to establish impact. Check `linked_task_id` before searching for related tasks. If a link points to different work or several tasks match, confirm the intended task. Search documentation when it could resolve an open question.

When the user requests product follow-up and the connection permits it, use `link_support_conversation_task` for an existing match or `create_task` with `support_conversation_id` for new work. Successful creation includes the link. If the task was created but linking failed, resolve its task key and finish linking that task. After a timeout, check for the task and link before retrying with the same idempotency key and arguments.

Summarize the evidence, uncertainties, and resulting task and link status. For a read-only investigation, give the proposed next action. Omit unrelated personal data and keep customer replies outside this workflow.
