---
name: helpin-docs-maintenance
description: Create and maintain Helpin documentation through MCP and publish the selected draft on request. Use for stale-doc review, internal documentation maintenance, and preparing draft help content tied to product work.
---

# Docs Maintenance

1. Call `get_current_context`, then use `list_spaces`, `list_collections`, `search_workspace`, and `list_documents` to find the correct location and candidate documents.
2. Read the relevant document and blocks. Compare claims against linked Helpin tasks and current workspace evidence.
3. State what is stale, missing, duplicated, or unsupported before making changes.
4. Prefer the narrowest mutation: update a block for a focused change or create a document when no canonical document exists. Create a space or collection only when the user asked for a new documentation location and no suitable one exists.
5. Obtain user approval before a material rewrite. Use a stable idempotency key for every mutation and read back the saved draft.
6. When the user says “publish” or “publish it,” call `publish_document` with the ID of the draft in this conversation and a stable idempotency key. Ask which document only when the target is unclear.
7. Return document IDs, changed sections, unresolved facts, and Helpin links returned by the tools.

Keep unpublishing, deletion, and help-center configuration outside this workflow. If Docs writes are unavailable, return the proposed patch in Markdown.
