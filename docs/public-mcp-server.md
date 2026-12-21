# Connect external clients to Helpin MCP

This guide is for developers connecting external clients to Helpin through the
Model Context Protocol (MCP). It covers authentication, workspace access, tools,
and deployment configuration. Beta availability and enablement are stated below.

**Status:** Implemented for controlled beta. Live enablement on any environment is an operational decision separate from source defaults.

**Helpin Cloud endpoint:** `https://mcp.helpin.ai/mcp`

**Self-hosted installations:** the MCP endpoint is the value of `MCP_PUBLIC_BASE_URL` followed by `/mcp`.

**Protocol transport:** Stateless MCP Streamable HTTP with JSON responses

**Authentication:** OAuth 2.1-style authorization code flow with PKCE, or a restricted Helpin service token

Related documents:

- [Public MCP Server PRD](prds/helpin-public-mcp-server.md)
- [Public MCP Server Implementation Plan](plans/2026-07-10-helpin-public-mcp-server-plan.md)
- [MCP UI PRD](prds/helpin-mcp-ui.md)
- [Public MCP engineering notes](public-mcp-engineering-notes.md)

## 1. What Helpin MCP is

Helpin MCP lets external AI clients work with Helpin through a public, workspace-bound Model Context Protocol server. A user can connect clients such as Codex, Claude, Cursor, VS Code, or another remote MCP client and let them safely read or perform bounded actions in Helpin.

The server exposes Helpin capabilities across:

- workspace context and search
- projects and tasks
- documents
- CRM contacts, deals, and CRM signals
- support conversations and public messages
- Helpin agents and durable agent runs

The MCP server is an authorization and product-execution boundary. It is not a public wrapper around the internal Agent Runtime bridge. Public clients receive their own workspace-scoped identity, scopes, toolsets, policy checks, audit history, and revocation controls.

PM and CRM toolsets require those modules to be enabled; Community enables every module by default.

## 2. What users can accomplish

Typical outcomes include:

- research existing tasks and documents before planning a feature
- create a task, add a comment, or move work through a workflow
- create a document or update a specific document block
- inspect CRM pipeline context and make bounded deal updates
- investigate a support issue without exposing internal notes or sending a reply
- discover Helpin agents such as system and custom agents
- delegate durable work to a Helpin agent and poll its status and artifacts
- review which AI clients have access and revoke them immediately
- create narrowly scoped service credentials for approved headless automation

The server requires separate scopes for customer replies and Help Center publishing. See [Deliberately excluded capabilities](#16-deliberately-excluded-capabilities).

## 3. Architecture

The hosted MCP transport runs in the Helpin API service, while execution continues to use Helpin's existing domain services, repositories, authorization engine, and durable agent-run system.

```mermaid
flowchart LR
    Client[External AI client] -->|Streamable HTTP + bearer token| Ingress[mcp.helpin.ai ingress]
    Ingress --> MCP[MCP protocol handler]
    Client -->|OAuth + PKCE| OAuth[Helpin OAuth endpoints]
    OAuth --> Consent[Helpin consent UI]

    MCP --> Boundary[MCP service boundary]
    Boundary --> Policy[Platform flags + workspace policy]
    Boundary --> Authz[Membership + RBAC + module access]
    Boundary --> Catalog[Scopes + toolsets + tool catalog]

    Boundary --> Commands[Internal command layer]
    Boundary --> Domains[PM / Docs / CRM / Support services]
    Boundary --> Agents[Helpin Agent Service]

    Commands --> DB[(Helpin PostgreSQL)]
    Domains --> DB
    Agents --> DB
    Agents --> Runtime[Agent Runtime service]

    Boundary --> Audit[(MCP audit and replay state)]
```

### 3.1 Responsibility split

| Component | Responsibility |
| --- | --- |
| Public MCP handler | MCP transport, bearer authentication, Origin checks, request size limits, protocol adaptation, and transport rate limits |
| MCP service boundary | Principal resolution, scopes, toolsets, platform flags, workspace policy, RBAC, module checks, argument validation, idempotency, audit, and bounded outputs |
| Existing command/domain services | Canonical Helpin business behavior and validation |
| Helpin Agent Service | Agent discovery, normal durable run creation, polling, cancellation, artifacts, and MCP attribution |
| Agent Runtime | Executes a run according to the selected agent's configured runtime; it does not authorize the public MCP client |
| MCP settings UI | Setup, policy, connection management, service accounts, activity, and emergency workspace revocation |

## 4. Identity and authorization model

Every MCP credential is bound to exactly one Helpin workspace. A tool call cannot provide or switch `workspace_id`.

Effective authority is the intersection of all of the following:

```mermaid
flowchart TD
    Platform[Platform MCP and domain feature flags]
    Workspace[Workspace MCP policy]
    Credential[Credential scopes and toolsets]
    Membership[Current workspace membership]
    RBAC[Current Helpin RBAC permissions]
    Module[Current module access]
    ReadOnly[Credential or workspace read-only mode]

    Platform --> Effective[Effective MCP authority]
    Workspace --> Effective
    Credential --> Effective
    Membership --> Effective
    RBAC --> Effective
    Module --> Effective
    ReadOnly --> Effective

    Effective --> Discovery[Visible tools in tools/list]
    Effective --> Call[Allowed tools/call execution]
```

Authorization is checked when tools are discovered and again immediately before every tool call. Changing a user's role, module access, workspace policy, or connection status affects the next call even if the access token has not expired.

### 4.1 User connections

User connections use OAuth and retain the current Helpin user as the actor. Helpin activity, notifications, validations, and domain permissions therefore behave like other user-driven product actions.

### 4.2 Service accounts

Workspace managers can create a named service principal for approved headless workflows. A service principal has:

- one workspace
- a named owner/actor user
- explicit scopes and toolsets
- read-only or read & write access within the approved scopes
- optional expiration
- one or more independently revocable tokens

The raw service token is shown once. Helpin stores only its hash and a safe prefix.

Service principals do not bypass RBAC. The actor user's current workspace membership, permissions, module access, and the current workspace MCP policy are still checked on every call.

## 5. OAuth connection flow

The implementation supports dynamic public-client registration, exact redirect URI matching, authorization code exchange, PKCE S256, rotating refresh tokens, token revocation, and OAuth discovery metadata.

```mermaid
sequenceDiagram
    participant C as MCP client
    participant M as Helpin MCP/OAuth
    participant U as Helpin consent UI
    participant H as Helpin authorization
    participant D as MCP credential store

    C->>M: Discover protected resource and authorization server
    C->>M: Register client with exact redirect URIs
    M-->>C: client_id
    C->>M: Authorize request + scopes + PKCE challenge
    M->>U: Redirect authenticated user to consent
    U->>H: Load eligible workspaces and current policy
    H-->>U: Requested scopes/toolsets and eligible workspaces
    U->>H: Select one workspace and narrow authority
    H->>D: Create workspace-bound connection + hashed one-time code
    H-->>C: Redirect to exact client URI with code + state
    C->>M: Exchange code + PKCE verifier
    M->>D: Atomically consume code
    M-->>C: 15-minute access token + rotating refresh token
```

### 5.1 Consent behavior

- The client requests scopes.
- Helpin derives proposed toolsets from those scopes.
- The user selects exactly one eligible workspace.
- The user may remove scopes or toolsets, but cannot add authority that the client did not request.
- Consent retains requested writes when workspace policy allows them. Users can choose read-only or remove individual permissions before approving.
- Workspace policy may narrow the grant further or force read-only mode.
- Expanding an existing connection requires a new authorization flow.

### 5.2 Token behavior

| Credential | Lifetime/behavior |
| --- | --- |
| Authorization code | Five minutes, stored hashed, single use, bound to client, exact redirect URI, and PKCE challenge |
| Access token | Signed Helpin JWT, 15 minutes, issuer- and audience-bound, connection and token-version bound |
| Refresh token | Opaque, stored hashed, 30 days, rotated on every use |
| Service token | Opaque `hmp_` credential, stored hashed, optionally expires, independently revocable |

Refresh-token reuse revokes the token family and records a denied security event. Revoking a connection increments its token version, so already-issued access tokens stop working immediately on the next validation.

## 6. Toolsets and scopes

Toolsets control which product-area tools are visible. Scopes control the authority available inside those toolsets.

| Toolset | Read scope | Write/run scope |
| --- | --- | --- |
| `context` | `helpin.context.read` | — |
| `pm` | `helpin.pm.read` | `helpin.pm.write` |
| `docs` | `helpin.docs.read` | `helpin.docs.write`; `helpin.docs.publish` for Help Center publishing |
| `crm` | `helpin.crm.read` | `helpin.crm.write` |
| `support` | `helpin.support.read` | `helpin.support.write` organizes conversations and adds internal notes; `helpin.support.reply` sends replies and starts conversations |
| `agents` | `helpin.agents.read` | `helpin.agents.run` |

The default workspace policy allows clients to request:

- toolsets: `context`, `pm`, `docs`, `crm`, `support`, and `agents`
- read scopes for all six areas, subject to module availability and the user's role
- read-only mode

Existing saved policies and connection grants are preserved. Clients must request
the relevant scopes and users must approve them during consent.

`helpin.docs.publish` is a separate write scope. The generic Docs-write switch does
not add it. The full-setup preset includes it for customer-support and help-center
goals; read-only connections never receive it, and publishing also requires the
member's `docs.publish` permission.

## 7. Complete v1 tool catalog

The [catalog](../server/internal/service/mcp_catalog.go) defines the available tools; the [catalog regression tests](../server/internal/service/mcp_oauth_test.go) verify required operations and their access classifications. The tables below list the primary tools by toolset. `tools/list` returns only the subset currently allowed for the principal.

### MCP release notes

**1.4.0** expands the Support toolset with 12 new tools for human-in-the-loop drafting, attachment inspection, internal notes, AI control, batch triage, safe duplicate merges, analytics, coverage gaps, link cleanup, and idempotent tagging: `save_support_reply_draft`, `list_support_attachments`, `read_support_attachment`, `list_support_conversation_notes`, `set_support_conversation_ai_paused`, `batch_update_support_conversations`, `merge_support_conversations`, `get_support_report`, `list_support_coverage_gaps`, `unlink_support_conversation_task`, `unlink_support_conversation_contact`, and `ensure_support_tag`. Saved reply drafts appear as private teammate notes with a one-click **Use suggested reply** action in the web inbox and never send messages to customers. Cross-customer merges remain blocked through MCP.

**1.3.0** adds update detection to `get_current_context`. When calling it,
an AI assistant can pass the `known_catalog_revision` from its cached tool
description. If the deployed catalog differs, the response sets `refresh_tools`
to `true` and asks the assistant to refresh its Helpin tool list. Calls without
a revision still return the current `server_version` and `catalog_revision`.
Assistants with an older tool description can refresh once to get the revision.

The revision tracks registered tool definitions. Each connection still sees the
tools its current grant and workspace permissions allow. Refreshing reuses the
connection. Approving additional scopes requires a new Helpin authorization.

### 7.1 Workspace context and search

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `get_current_context` | Read | Returns the connected principal, workspace, role, scopes, toolsets, accessible modules, read-only state, and canonical Helpin URL | `PermWorkspaceRead` |
| `get_workspace_setup` | Read | Inspects workspace essentials and selected goals with current checks and UI handoffs | `PermWorkspaceRead` + Context read; module evidence also needs module read access |
| `search_workspace` | Read | Searches tasks and documents using a bounded query | `PermSearchRead` |
| `list_workspace_teams` | Read | Lists teams available in the connected workspace | `PermWorkspaceRead` |
| `list_repositories` | Read | Lists connected repository metadata without credentials | `PermIntegrationsEnumerate` |

### 7.2 Projects and tasks

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `list_tasks` | Read | Lists bounded task records | `PermPMRead` + PM module |
| `get_task` | Read | Loads one visible task by ID or key, including its uploaded attachments | `PermPMRead` + PM module |
| `get_task_context` | Read | Returns task descriptions and an `attachments` array for each task. Linked Docs/content also require Docs read, and Git links require context/integration read | `PermPMRead` + PM module |
| `list_task_attachments` | Read | Pages through task uploads, files embedded by the task editor, and comment uploads. It returns the same files as `get_task` and `get_task_context`. Each entry includes attachment and task IDs, filename, content type, byte size, uploader ID, creation time, and the owning task or comment | `PermPMRead` + PM module |
| `read_task_attachment` | Read | Returns Markdown, logs, and other UTF-8 text in 24 KiB chunks. PDFs and DOCX files up to 8 MiB return extracted text (up to 500 pages for PDFs). Follow `next_offset` for more text, use `raw: true` for original bytes, or fetch the signed `download_url`. Scans and unreadable documents include a notice. | `PermPMRead` + PM module |
| `analyze_task_attachment` | Read | Takes a task ID or key, attachment ID, and question. Sends one supported image, video, or PDF up to 20 MiB to the workspace’s configured vision provider and returns its answer. An interrupted or empty answer returns `INCOMPLETE_OUTPUT`. This uses workspace AI usage only when called. | `PermPMRead` + PM module |
| `list_task_checklist` | Read | Lists checklist items for an accessible task | `PermPMRead` + PM module |
| `create_task` | Write | Creates a task. Pass `support_conversation_id` to create and link a task when the conversation has no linked tasks. An existing primary or related link returns `TASK_ALREADY_LINKED` before creation. | `PermPMEdit` + PM module. Linking also requires access to `link_support_conversation_task`, including `helpin.support.write` and Support edit permission. |
| `create_task_batch` | Write | Creates up to 50 implementation-ready tasks in one accessible epic | `PermPMEdit` + PM module |
| `update_task` | Write | Updates bounded editable task fields without deleting or archiving the task | `PermPMEdit` + PM module |
| `add_task_comment` | Write | Adds a task comment with normal Helpin activity behavior | `PermPMEdit` + PM module |
| `update_task_state` | Write | Moves a task through an allowed workflow transition | `PermPMEdit` + PM module |
| `set_task_dependencies` | Write | Creates validated, cycle-free dependency links between accessible tasks | `PermPMEdit` + PM module |
| `create_task_checklist_item` | Write | Adds a checklist item to an accessible task | `PermPMEdit` + PM module |
| `update_task_checklist_item` | Write | Updates checklist text, completion, or position without deleting the item | `PermPMEdit` + PM module |

Use `list_support_conversation_tasks` for a handoff. It requires both `helpin.support.read` and `helpin.pm.read` and returns the subject and visible linked tasks, each with a key, title (`name`), and `is_primary`. Pass `query` to filter visible titles by a case-insensitive literal phrase. The first filtered page reports `title_match` as `none`, `single`, or `multiple`. On that page, `next_action` tells the client how to continue.

| `next_action` | How to handle the result |
| --- | --- |
| `report_already_linked` | If the single title covers the issue, return `suggested_reply`. It names the task already linked. |
| `ask_user` | When several titles fit and the request does not distinguish them, present `suggested_reply` and wait. It lists up to five choices or asks for a more specific title or key. |
| `read_next_page` | The match list is incomplete. Follow `next_offset` or narrow the title query. |
| `read_unfiltered_links` | No visible title matched the phrase. Review the unfiltered links before searching for other work. |

Continuation pages and unfiltered reads return the task list without handoff guidance. A conversation may have related tasks with no primary. If `create_task` returns `TASK_ALREADY_LINKED`, use the lookup to review existing work. For an authorized addition, create a separate task if needed and call `link_support_conversation_task` with `related: true`. For a deliberate replacement, create the new task separately and pass `replace_primary` set to the current primary task ID (or `none` if unset) to `link_support_conversation_task`. With neither flag, the first link becomes primary, subsequent tasks become related, and repeated links retain their role.

If two clients try to create a task for the same conversation, `CONVERSATION_TASK_PENDING` means another creation is in progress. Read the conversation again before retrying. Reuse the original idempotency key and arguments on retries. Within the 24-hour replay window, `TASK_CREATION_PENDING` means the request was claimed and its final outcome has not been recorded. Inspect the conversation and matching tasks. If task creation succeeded but linking failed, retries return `TASK_CREATED_LINK_FAILED` with the original task key. Recheck the primary link before repairing it. If someone selected a different primary task in the meantime, confirm the intended link first.

### 7.3 Documents

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `list_spaces` | Read | Lists Docs spaces visible to the connected actor | `PermDocsRead` + Docs module |
| `list_collections` | Read | Lists visible Docs collections, optionally within one space | `PermDocsRead` + Docs module |
| `search_documents` | Read | Searches documents using the existing Helpin document search | `PermDocsRead` + Docs module |
| `list_documents` | Read | Lists bounded document metadata | `PermDocsRead` + Docs module |
| `read_document` | Read | Reads document content through the canonical command contract | `PermDocsRead` + Docs module |
| `get_document_blocks` | Read | Returns addressable document blocks for precise updates | `PermDocsRead` + Docs module |
| `get_document` | Read | Loads one document record and verifies workspace ownership | `PermDocsRead` + Docs module |
| `read_documents` | Read | Summarizes up to 50 documents in one call: status, word count, empty body, Help Center live state, and unpublished changes; inaccessible IDs are returned in `not_found` | `PermDocsRead` + Docs module |
| `create_space` | Write | Creates an internal or external-capable Docs space without publishing content | `PermDocsEdit` + Docs module |
| `create_collection` | Write | Creates a top-level or nested collection in an accessible space | `PermDocsEdit` + Docs module |
| `update_space` | Write | Updates bounded metadata for an accessible Docs space | `PermDocsEdit` + Docs module |
| `update_collection` | Write | Updates or reparents an accessible Docs collection | `PermDocsEdit` + Docs module |
| `create_document` | Write | Creates a document through the existing Helpin domain behavior | `PermDocsEdit` + Docs module |
| `move_document` | Write | Moves an accessible document to a validated space or collection | `PermDocsEdit` + Docs module |
| `link_document_to_object` | Write | Links an accessible document to an accessible Helpin object | `PermDocsEdit` + Docs module |
| `update_document_block` | Write | Updates a specific block using the addressable block contract | `PermDocsEdit` + Docs module |
| `edit_document` | Write | Atomically applies up to 20 edits (replace text, replace or delete a block range, insert before/after) against the version from a read; nothing is applied on conflict | `PermDocsEdit` + Docs module |
| `update_document` | Write | Renames a document or updates its excerpt and tags | `PermDocsEdit` + Docs module |
| `prepare_document_image_upload` | Write | Returns a presigned PUT URL for a PNG, JPEG, WebP, or GIF image (up to 20 MB) attached privately to a document | `PermDocsEdit` + Docs module |
| `complete_document_image_upload` | Write | Confirms the upload only after storage reports an object of the declared size, then returns markdown to insert | `PermDocsEdit` + Docs module |
| `upload_document_image_from_url` | Write | Copies a public HTTPS image (up to 10 MB) into Helpin through the SSRF-safe media client and returns markdown to insert | `PermDocsEdit` + Docs module |

Uploaded images stay private while the document is a draft. Publishing to the Help Center copies referenced images into the public snapshot. Image URLs must be HTTPS. Private, loopback, link-local, and metadata addresses are refused when the address is resolved, and again on each redirect (at most three). File contents must match the declared image type. Upload errors use `UPLOAD_NOT_FOUND`, `UPLOAD_SIZE_MISMATCH`, `UNSUPPORTED_CONTENT_TYPE`, `URL_NOT_PUBLIC`, and `URL_FETCH_FAILED`.
| `archive_document` | Write, destructive | Archives a document; refuses a live Help Center article with `DOC_IS_PUBLISHED` | `PermDocsEdit` + Docs module |
| `restore_document` | Write | Restores an archived document to draft | `PermDocsEdit` + Docs module |
| `publish_document` | Publish | Publishes a document; in an external-capable space it also becomes a live Help Center article using the existing snapshot, slug, and redirect behavior | `helpin.docs.publish` + `PermDocsPublish` + Docs module |
| `unpublish_document` | Publish, destructive | Removes a live Help Center article and returns the document to draft | `helpin.docs.publish` + `PermDocsPublish` + Docs module |
| `publish_documents` | Publish | Publishes up to 50 documents with the same behavior as `publish_document`; `only_if_changed` skips documents whose live article has no unpublished changes. Returns one result per document (`published`, `skipped`, or `error` with a `code`, plus `live_slug`) and continues past failures. Documents not reached within the 30-second deadline are returned in `remaining_document_ids` | `helpin.docs.publish` + `PermDocsPublish` + Docs module |
| `propose_document_change` | Write | Submits a change for human review in Docs: replace the whole document (`document`), replace one block (`block`), add blocks after one block (`insert_after`), or remove one block (`delete_block`). The document is unchanged until a reviewer applies it | `helpin.docs.write` + `PermDocsEdit` + Docs module |
| `list_document_change_proposals` | Read | Lists pending proposals for a document with proposed and current markdown | `PermDocsRead` + Docs module |
| `apply_document_change_proposal` | Write | Applies a pending proposal as the reviewer; refuses with `PROPOSAL_CONFLICT` when the replaced or removed content changed after the proposal, unless `force` is set for a document proposal. An `insert_after` proposal still applies when its anchor block was edited | `helpin.docs.write` + `PermDocsEdit` + Docs module |
| `discard_document_change_proposal` | Write, destructive | Discards a pending proposal without changing the document | `helpin.docs.write` + `PermDocsEdit` + Docs module |

Every document tool that takes a `document_id` also enforces Docs space access, so documents in team-only spaces the member cannot open are reported as not found.

When a user says “publish” after creating or selecting a draft, call `publish_document` using the ID already in the conversation. The tool also accepts a Helpin document link. Ask which document to publish when more than one fits.

Document lifecycle tools return typed error codes that clients can act on: `DOCUMENT_LOCKED`, `DOCUMENT_ARCHIVED`, `DOCUMENT_NOT_ARCHIVED`, `DOCUMENT_NOT_PUBLISHED`, and `DOC_IS_PUBLISHED`. Proposal tools add `PROPOSAL_NOT_FOUND` (unknown, or already applied or discarded) and `PROPOSAL_CONFLICT` (the document or block changed after the proposal). Errors are returned as `CODE: message`; `publish_documents` reports the same codes per document, plus `NOT_FOUND`, `NO_UNPUBLISHED_CHANGES` for skips, and `PUBLISH_FAILED`.

A proposal made through MCP is recorded with the connected user as its author, the same way an agent run records one. Applying a proposal needs the same `docs.edit` permission as editing the document directly, so it grants no extra access.

### 7.4 CRM

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `list_contacts` | Read | Lists a bounded, minimized set of CRM contacts, optionally with a structured `filter` | `PermCRMRead` + CRM module |
| `describe_crm_fields` | Read | Describes the fields contact or company filters accept, and the custom property keys and values in use | `PermCRMRead` + CRM module |
| `get_crm_company` | Read | Loads one CRM company with its custom properties; `include` adds its activities, contacts, and deals | `PermCRMRead` + CRM module |
| `get_crm_contact` | Read | Loads one CRM contact and verifies workspace ownership; `include` adds its activities | `PermCRMRead` + CRM module |
| `list_deals` | Read | Lists a bounded set of deals with core pipeline context | `PermCRMRead` + CRM module |
| `get_crm_deal` | Read | Loads one CRM deal and verifies workspace ownership; `include` adds its activities | `PermCRMRead` + CRM module |
| `list_crm_signals` | Read | Lists CRM signals with their existing Helpin provenance | `PermCRMRead` + CRM module |
| `upsert_crm_records` | Write | Creates or updates up to 100 companies or contacts matched on a stable key, with a result per record | `PermCRMEdit` + CRM module |
| `add_deal_note` | Write | Adds a note to a deal through the canonical CRM command | `PermCRMEdit` + CRM module |
| `update_deal_stage` | Write | Updates a deal stage using existing pipeline validation | `PermCRMEdit` + CRM module |

`include` returns up to 25 of each related record, newest first. Activity
bodies longer than 4,000 characters are truncated and marked `body_truncated`.

#### Importing and updating records with `upsert_crm_records`

One call handles one object type and one match key:

| Object | `match_on` values | Default |
| --- | --- | --- |
| `company` | `domain`, `external_id`, `id` | `domain` |
| `contact` | `email`, `id` | `email` |

- Domains are normalized before matching, so `https://www.Acme.com/pricing`
  matches a company stored as `acme.com`, `www.acme.com`, or
  `https://acme.com/`. Emails match case-insensitively.
- `mode` is `upsert` (default), `create_only`, or `update_only`. Records that
  the mode does not allow are returned as `skipped` with reason `exists` or
  `not_found`.
- `fill_only: true` writes only empty native fields and missing custom
  properties. Values that were kept are listed in the record's `kept` result.
- `fields` holds native fields. Omit a field to leave it unchanged; `null` is
  rejected. `custom_properties` keys must be snake_case and values must be a
  string, number, boolean, or list of strings. They are merged into existing
  properties, and `null` removes a key. `agent_enrichment` is reserved.
  Reuse keys `describe_crm_fields` reports; the response lists keys the batch
  introduced to the workspace in `new_custom_property_keys`.
- `note` logs evidence as a note activity. A note with the same subject and
  body that this tool already logged on the record is not repeated, so rerunning
  a batch does not duplicate notes.
- Each record returns `created`, `updated`, `unchanged`, `skipped`, or `error`,
  with the fields it changed. A record error does not stop the rest of the
  batch. Problems with the request as a whole, such as an unsupported
  `match_on`, fail the call with `INVALID_INPUT`.

Use a stable `external_id` such as `leads:<source id>` when importing from
another system, so reruns update the same companies. Matching does not take a
database lock: two different batches upserting the same new key at the same
moment can still create two records.

#### Filtering CRM lists

`list_crm_companies` and `list_contacts` accept a `filter` object with `logic`
(`and` or `or`) and up to 20 `rules`, each with a `field`, an `operator`, and a
`value` or `values`. Native fields are listed in each tool's schema, and
`custom_properties.<key>` filters any custom property as case-insensitive text.

Call `describe_crm_fields` with `object_type` `contact` or `company` before
filtering. It lists each native field's type, operators, and allowed values,
and each custom property key in use with its value type, record count, most
common values, numeric range, and the operators that can match it. Pass `key`
(and optionally `value_query`) to list one property's values. The scan covers
the 20,000 most recently updated records; `truncated` says when more exist. An
unknown key matches nothing rather than failing, so check it first.

`first_seen_at`, `last_seen_at`, and `sessions_30d` come from tracked product
events, synced hourly onto contacts and companies (see
[behavior profiles](crm-overview.md#behavior-profiles)). Records with no
matching events are empty for these fields. `describe_crm_fields` reports how
many records have behavior data in `behavior`.

- `is_any_of` and `is_none_of` take a `values` list. On a custom property holding
  a list, such as `support_tools`, they also match list elements. `is_none_of`
  includes records without a value.
- `gt`, `gte`, `lt`, `lte`, and `between` compare a custom property as a number.
  JSON numbers and strings holding only a number (such as `"40"`) are compared;
  other values (such as `"11-50"` or `"unknown"`) never match, and do not count
  as empty.

```json
{"filter": {"rules": [
  {"field": "custom_properties.fit", "operator": "is", "value": "yes"},
  {"field": "custom_properties.country", "operator": "is", "value": "DE"},
  {"field": "custom_properties.support_tools", "operator": "is_any_of", "values": ["zendesk", "intercom"]},
  {"field": "custom_properties.employees_est", "operator": "gt", "value": "50"}
]}}
```

`list_crm_companies` also accepts `offset` and returns `total`, `has_more`,
and `next_offset` for paging. Through the REST API, pass `filter` as one
URL-encoded JSON value.

### 7.5 Support

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `get_support_setup` | Read | Inspects current support setup, browser handoffs, and verification instructions without changing settings | `PermSupportAdmin` + Support module + `helpin.support.read` |
| `list_support_conversations` | Read | Filters accessible conversations by queue (`filter`), `assigned_to` (`me`, `unassigned`, or a `user_id` from `list_workspace_members`), `status`, text, `priority` (low, medium, high, urgent), any of the `tag_ids` from `list_support_tags`, `needs_human_reply` (true or false), and optional `inbox_id` from `list_support_inboxes` (use `shared` for the shared inbox). Set `view=summary` for compact triage rows. The default is `full`. | `PermSupportRead` + Support module |
| `get_support_conversation` | Read | Loads one conversation inside the connected workspace | `PermSupportRead` + Support module |
| `list_conversation_messages` | Read | Lists public conversation messages; internal notes are excluded | `PermSupportRead` + Support module |
| `list_support_conversation_notes` | Read (`helpin.support.write`) | Lists internal teammate notes on an accessible conversation; requires `helpin.support.write` so default `helpin.support.read` connections never see private notes | `PermSupportRead` + Support module + `helpin.support.write` |
| `list_support_attachments` | Read | Lists uploaded attachments on an accessible conversation without exposing storage keys or URLs; internal-note attachments require `helpin.support.write` | `PermSupportRead` + Support module |
| `read_support_attachment` | Read | Reads chunked UTF-8/base64 attachment content or extracted text from PDF/DOCX files up to 8 MiB; internal-note attachments require `helpin.support.write` | `PermSupportRead` + Support module |
| `save_support_reply_draft` | Write | Saves a private reply draft as an internal note with `reply_draft` metadata so teammates can load it into the reply composer with one click; never sends to customers | `PermSupportEdit` + Support module + `helpin.support.write` |
| `set_support_conversation_ai_paused` | Write | Pauses Helpin AI auto-responses on a conversation or returns human-handled ownership to AI | `PermSupportEdit` + Support module + `helpin.support.write` |
| `batch_update_support_conversations` | Write | Applies bounded triage updates (status, priority, inbox, assignee, tags) to up to 50 conversations per call; weighted in rate limits and never sends customer replies | `PermSupportEdit` + Support module + `helpin.support.write` |
| `merge_support_conversations` | Write | Merges duplicate same-customer conversations into a primary target conversation; cross-customer merges are blocked through MCP | `PermSupportMerge` + Support module + `helpin.support.write` |
| `get_support_report` | Read | Returns support volume, response time, resolution, AI deflection, SLA, CSAT, and topic analytics for a date range (up to 366 days) across accessible inboxes | `PermSupportRead` + Support module |
| `list_support_coverage_gaps` | Read | Lists detected support knowledge and documentation coverage gaps with status, category, type, conversation, and search filters | `PermSupportRead` + Support module |
| `unlink_support_conversation_task` | Write | Unlinks a specific task (by UUID or key like `HEL-12`) or clears the primary linked task on a conversation | `PermSupportEdit` + Support module + `helpin.support.write` |
| `unlink_support_conversation_contact` | Write | Clears the linked CRM contact on a conversation | `PermSupportEdit` + Support module + `helpin.support.write` |
| `ensure_support_tag` | Write | Returns an existing workspace support tag (case-insensitive) or creates it idempotently | `PermSupportEdit` + Support module + `helpin.support.write` |

#### List a Support queue

In `list_support_conversations`, use `filter=inbox` for open conversations in the human queue, `filter=waiting` for both waiting reasons, or `filter=snoozed` for conversations that have been snoozed. Omit `filter` for all accessible unsnoozed conversations. Add `inbox_id` to limit any queue to a mailbox.

For example, to find snoozed conversations waiting on the team, pass these arguments.

```json
{"filter":"snoozed","status":"waiting_on_team","view":"summary"}
```

Summary rows include `waiting_since` and `snoozed_until` as timestamps or `null`. Both can be set on the same conversation. Waiting lists customer waits first, then team waits, with the longest waits first within each group. The legacy `status=waiting` still means `waiting_on_customer`.

With write access, use `set_support_conversation_status` or `batch_update_support_conversations` to set `waiting_on_customer` or `waiting_on_team`. Set `open` to stop waiting on a conversation. Use `unsnooze_support_conversation` to wake it.

#### Workspace onboarding with browser handoffs

After creating a workspace, people with setup permissions can choose **Set up in
Helpin** or **Use my AI assistant**. The choice precedes the conditional Connect
AI/GitHub steps. The assistant path does not need a Helpin model connection; users
can resume the existing wizard, including company context, teams, invitations
and sample data. Existing workspaces use **Set up with AI** in the Setup guide.

`get_workspace_setup` requires Context read access and workspace read permission.
It returns `workspace_id`, ordered `goals`, server-maintained `instructions`, and
`sections` containing current checks and permission-aware UI links. Workspace
essentials distinguish company context, teams, invitation creation and joined
members. Selected goals cover support, help centers, internal docs, projects,
CRM and automation. Module evidence additionally requires the relevant module's
MCP toolset/read scope and platform availability. Blocked checks expose no result
or action link. Inspection does not create goals or record achievements.

The authenticated UI reads `/workspaces/{id}/setup/workspace`; scripts use
`GET /public/v1/setup` through the same authorized tool. Public requests accept
no workspace override. The `setup_workspace` MCP prompt is discoverable only
when its tool is available. The copied UI prompt binds the workspace and includes
selected goals, the current snapshot, exact links and verification limits.
Instructions require a fresh inspection before acting and after saved changes.

An admin can choose **Enable setup access** in this handoff to allow the read and
write scopes needed by the selected goals, including their knowledge and agent
dependencies. The preset and copied prompt use the same scope definition. It
adds permissions to workspace policy, preserves other grants and service-account
settings, and does not upgrade existing connections. Connect or reconnect the
assistant to approve access. When the client requests writes and the workspace
allows them, consent starts with those writes selected; the user can narrow the
grant or choose read-only. Workspace restrictions still apply.

The instructions prioritize a useful working result, one approved setup plan,
execution without repeated confirmations, and practical verification of chosen
workflows. They distinguish supported MCP writes from settings that need the
client's browser, and continue independent work while waiting for user input.

The compact handoff keeps manual links when MCP is unavailable. Team creation and
invitations use existing settings controls, preserving team defaults and role
validation. Confirm recipients, roles and team/module access before invitations;
exclude expired/revoked invitations from readiness. Invitation creation, delivery
and membership are separate states. The wizard reloads existing teams on return.

#### Support-specific compatibility

`get_support_setup` is read-only and works even before the support goal is selected.
It returns `workspace_id`, `instructions`, and `steps` with `key`, `title`, `status`,
`path`, `verification`, and optional `blocked_reason`. MCP paths are absolute app
URLs; the authenticated UI endpoint returns paths relative to the workspace.
The same operation is available to scripts through `GET /public/v1/support/setup`
with the normal public API bearer token. It accepts no workspace override.
Inspection uses current product evidence, not a second completion checklist.

The operation does not configure channels itself. An external assistant uses its
own browser tools and the existing UI for configuration, or hands the links to the
user. Browser identity and permission are separate from MCP grants; a read-only
connection is not authorization for browser writes. Users complete credentials,
OAuth consent, and external approvals themselves. Publishing, test sends, and
live AI activation need explicit user authorization. Existing UI validation,
permissions, and usage checks remain in force.

Configured channels do not prove delivery, routing, answer quality, or human
handoff. The final conversation test remains `unable_to_verify` in the snapshot;
the assistant must report actual observations separately. Choose email, chat, or
both; AI is optional. Docs readiness is hidden if the actor cannot configure Docs,
and MCP additionally requires the Docs toolset and read scope for that evidence.
No browser runtime or new CLI binary is included in this workflow.

The portable [support onboarding skill](../integrations/helpin-mcp/skills/helpin-support-onboarding/SKILL.md)
starts with the server-maintained instructions rather than assuming a page layout.
Clients supporting MCP prompts can select `setup_customer_support`; it is listed
only when the connected principal can use `get_support_setup`.

### 7.6 Agents and durable work

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `list_agents` | Read | Lists system and custom agents the actor may use, without provider credentials or private runtime configuration | `PermPMRead` |
| `start_agent_run` | Async write | Starts one normal durable Helpin agent run for an explicit target. Task targets accept a task ID or key such as `HEL-12`. Agents with repository tools, such as Forge and Sub-agent, need a task repository: pass `repository_id` from `list_repositories`, and optionally `base_branch`, to set the task's delivery repository first, as the app's repository picker does. It never attaches to another user's private dock chat run; if one would be reused it returns `RUN_NOT_OWNED` | `PermPMEdit`; `repository_id` also needs the PM toolset and `helpin.pm.write` scope |
| `get_agent_run` | Read | Polls status, output summary, artifacts, and run information. Other users' dock chat runs are reported as not found | `PermPMRead` |
| `cancel_agent_run` | Destructive write | Requests cancellation of an active run | `PermPMEdit` |

Allowed run targets are:

- `workspace`
- `task`
- `epic`
- `document`
- `crm_deal`
- `crm_contact`
- `support_conversation`

`start_agent_run` returns typed error codes, as `CODE: message`, when a launch precondition fails:

| Code | Meaning | What to do |
| --- | --- | --- |
| `TARGET_NOT_FOUND` | The task, epic, or other target does not exist in the connected workspace | Use an ID from `list_tasks`, `list_epics`, or `search_workspace` |
| `AGENT_TARGET_NOT_ALLOWED` | The agent's allowed targets or team restriction exclude this target | Choose an agent from `list_agents` whose `allowed_targets` include the target type and team |
| `REPOSITORY_REQUIRED` | The agent needs a repository and the task has none, or its repository is not connected or enabled | Call `list_repositories` and retry with `repository_id` |
| `REPOSITORY_NOT_APPLICABLE` | `repository_id` or `base_branch` was sent for a target other than a task | Remove them and retry |
| `TARGET_BUSY` | Another agent already has an active or paused run on the target | Wait for it to finish or cancel it, then retry |
| `AGENT_RUN_LIMIT` | An hourly or concurrent agent-run safety limit was reached; the message names the limit | Retry later or wait for an active run to finish |
| `RUN_NOT_OWNED` | The run that would be reused is another user's private dock chat run | Wait for it to finish or choose another target |

### 7.7 Parity tools (Linear and Plane)

These tools expose existing Helpin commands that in-app agents already use, with the same toolset, scope, RBAC, and module checks as every other public tool.

| Area | Read tools | Write tools |
| --- | --- | --- |
| Tasks | `list_task_comments` (authors by ID and name only) | `archive_task`, `restore_task` |
| Epics | `list_epics`, `get_epic` | `update_epic` |
| Sprints | `list_sprints`, `get_sprint`, `list_sprint_tasks` | `create_sprint`, `update_sprint` |
| Objectives | `list_objectives`, `get_objective` | `create_objective`, `update_objective`, `update_key_result` |
| Labels and workflows | `list_pm_labels`, `list_team_workflows_with_stages` | `ensure_task_label` |
| Members | `list_workspace_members` (`workspace.members.read`) | — |
| CRM | `list_crm_companies`, `describe_crm_fields`, `list_crm_pipelines`, `list_crm_associations` | `add_crm_activity`, `update_crm_contact`, `update_crm_company`, `update_crm_deal`, `link_crm_objects`, `unlink_crm_association`, `set_primary_contact_company` |
| Support | `list_support_inboxes`, `list_support_tags`, `list_support_assignees`, `list_support_sla_tiers`, `list_support_request_types` | `assign_support_conversation`, `move_support_conversation`, `add_support_conversation_tag`, `remove_support_conversation_tag`, `link_support_conversation_task`, `link_support_conversation_contact`, `update_support_conversation_subject`, `set_support_conversation_status`, `set_support_conversation_priority`, `set_support_conversation_fields`, `snooze_support_conversation`, `unsnooze_support_conversation`, `add_support_conversation_note` (`helpin.support.write` + `support.edit`); `set_company_sla_tier` (`helpin.support.write` + `support.admin`); `reply_to_support_conversation`, `create_support_conversation` (`helpin.support.reply` + `support.edit`) |

To check an existing grant, open **Settings → API & MCP access → Connections** (or **Service accounts** for a token). Grants with the Support toolset show whether customer replies are currently allowed. In the connected client, use `tools/list` to verify that `reply_to_support_conversation` is available on the endpoint you are using.

Sending a reply or starting a conversation requires the separate `helpin.support.reply` scope and the acting teammate's `support.edit` permission. A workspace manager allows the scope under **Permissions**. The user approves it during OAuth, or a manager enables **Reply to conversations** when creating a service account. Replies reach the customer. Notes added with `helpin.support.write` stay internal.

Not exposed: CRM enrichment and deleting records.

### 7.8 Help Center operations

| Tool | Mode | What it does | Helpin check |
| --- | --- | --- | --- |
| `get_help_center_article` | Read | Live state, live slug, unpublished changes, social preview metadata, and reader feedback (helpful, not helpful, views) | `PermDocsRead` + Docs module |
| `update_help_center_article_metadata` | Publish | Sets social preview title, description, HTTPS image, and alt text; omitted fields are kept and `null` clears | `helpin.docs.publish` + `PermDocsEdit` |
| `list_help_center_redirects` | Read | Lists redirects with old path search, creation source filtering, and pagination | `PermDocsAdmin` |
| `create_help_center_redirect` | Publish | Redirects an old public path to a collection or article after merges or archives | `helpin.docs.publish` + `PermDocsAdmin` |
| `update_help_center_redirect` | Publish | Changes an old path or destination by `redirect_id` | `helpin.docs.publish` + `PermDocsAdmin` |
| `list_help_center_redirect_targets` | Read | Finds public articles and collections by title, space, path or public ID | `PermDocsAdmin` |
| `preview_help_center_redirect_import` | Read | Checks a CSV and returns a review token, candidate pages and row errors | `PermDocsAdmin` |
| `apply_help_center_redirect_import` | Publish | Backs up and applies the reviewed rows in one transaction | `helpin.docs.publish` + `PermDocsAdmin` |
| `list_help_center_redirect_imports` | Read | Lists workspace imports and restore dates | `PermDocsAdmin` |
| `get_help_center_redirect_backup` | Read | Shows the before and after rules and restore conflicts for an `import_id` | `PermDocsAdmin` |
| `restore_help_center_redirect_import` | Publish | Restores updated rules and removes new rules from an import | `helpin.docs.publish` + `PermDocsAdmin` |
| `update_help_center_collection_slug` | Publish | Changes a collection's public slug, including slugs that carry section numbers. Redirects the old collection path and each published article path, refreshes the default-locale slug, and clears the public cache | `helpin.docs.publish` + `PermDocsAdmin` + Docs space access |

Use `target_article_public_id`, `target_collection_public_id` or `target_path` to select one published destination. The path may include the locale. The older `target_collection_slug` with optional `target_article_slug` must resolve to one published page. Use `status` with `published` or `missing` to check existing rules.

Preview a UTF-8 `csv` string with header `source_path,target_path`. Inspect the row numbers, live pages, existing rules and ambiguous matches. Preview, history and backup accept `page` and `per_page`. Apply takes the identical `csv`, the preview `token`, an optional `filename` and optional `selected_rows` using one-based data row numbers. Omitting `selected_rows` includes the full file. Resolve or exclude blocked rows first. Rejecting a stale preview or a conflicting restore leaves every rule untouched. See the [CLI examples](community/cli.md#review-a-csv-and-restore-an-import).

Use `source` to filter redirects before pagination. New CSV rules have type `imported` and source `csv`. Use `imported` for all imports, or a provider such as `helpscout` for imports from that provider. Automatic redirects use `auto_article_move`, `auto_collection_rename`, or `slug_change`.

Explicit redirects keep the `manual` rule type. Their `source_system` records the creation channel as `manual`, `mcp`, `cli`, or `api`. Use `source: "legacy"` for older manual rules with no recorded channel. Editing a destination preserves the original source. Helpin recognizes CLI requests by their client identifier, so treat the label as context for troubleshooting. Check the audit log for the acting account.

## 8. Tool-call execution flow

Every call repeats the full authorization decision. Tool annotations such as read-only, destructive, or idempotent are client hints and are never treated as authorization.

```mermaid
sequenceDiagram
    participant C as MCP client
    participant P as MCP protocol handler
    participant S as MCP service boundary
    participant A as Helpin Authz
    participant D as Helpin domain service
    participant R as MCP audit/replay store

    C->>P: tools/call(name, arguments)
    P->>S: Authenticate bearer credential
    S->>R: Load active connection/service principal
    S->>A: Resolve current actor and workspace policy
    A-->>S: Membership, role, permissions, modules
    S->>S: Intersect flags, scopes, toolsets, and read-only mode
    S->>S: Validate strict JSON schema
    alt Mutation
        S->>R: Check principal + idempotency key
    end
    S->>D: Execute existing command/domain behavior
    D-->>S: Domain result
    S->>S: Enforce 256 KiB result limit
    S->>R: Store replay result and sanitized audit hashes
    S-->>P: Structured result + text summary + links
    P-->>C: MCP CallToolResult
```

### 8.1 Strict inputs

Any tool that takes `task_id` also accepts the human task key shown in Helpin, such as `HEL-120` (current workspace key or a retired alias). Keys that do not resolve in the connected workspace are reported as not found.

- Every tool publishes a JSON Schema.
- Unknown properties are rejected for the new public facades.
- The client cannot pass a workspace override.
- String lengths and list limits are bounded where applicable.
- Tool execution has a 30-second synchronous deadline.

### 8.2 Structured outputs

Every successful result uses a stable envelope:

```json
{
  "summary": "Human-readable result",
  "data": {},
  "links": {
    "workspace": "https://app.helpin.ai/..."
  }
}
```

The MCP response provides both structured content and a text summary for clients with different rendering capabilities.

### 8.3 Idempotent mutations

Every public tool mutation requires an `idempotency_key` between 8 and 128 characters. The key is scoped to the connection or service principal.

Helpin stores:

- the principal key
- the idempotency key
- the tool name
- a request hash
- the bounded result
- a 24-hour expiration

Retrying the same mutation with the same key and request returns the stored result. Reusing the key with a different tool or request returns a conflict instead of performing another write.

### 8.4 Tool errors

Tool failures are returned as `CODE: message` when the cause is something the client can act on. Messages never include database errors, internal identifiers, or records from another workspace.

| Code | Meaning | What to do |
| --- | --- | --- |
| `NOT_FOUND` | The task, document, epic, sprint, or other record does not exist in the connected workspace, or the member cannot open it | Check the ID or task key, or search again |
| `INVALID_INPUT` | The arguments match the schema but Helpin rejected them, for example a blank comment, a state from another workflow, a self-dependency, or an edit that references an unknown block | Fix the named argument and retry |
| `VERSION_CONFLICT` | The document or block changed after it was read (`edit_document` `expected_version`, `update_document_block` `revision`) | Read the document again and retry with the new version |
| `FORBIDDEN` | The member cannot act on this specific record | Ask a workspace admin for access |
| `DOCUMENT_LOCKED` | The document is locked | Unlock it in Helpin first |

Document lifecycle, upload, and agent-run tools add the codes listed with those tools. Scope, role, policy, idempotency, rate-limit, schema, and deadline failures keep their fixed explanations. Any other failure returns a generic message; retrying with corrected arguments is safe because mutations are idempotent.

## 9. Agent Runtime delegation

MCP does not create a parallel agent system. `start_agent_run` creates a normal Helpin `agent_run`. The selected agent's saved configuration is applied; the run is executed by Agent Runtime.

```mermaid
sequenceDiagram
    participant C as External MCP client
    participant M as Helpin MCP
    participant A as Helpin Agent Service
    participant DB as Helpin run store
    participant AR as Agent Runtime
    participant UI as Helpin UI

    C->>M: list_agents
    M->>A: List agents available to current actor
    A-->>C: Safe agent summaries
    C->>M: start_agent_run(agent, target, idempotency_key)
    M->>A: Verify actor can use agent and target
    A->>DB: Create normal durable agent_run
    M->>DB: Record MCP client/run attribution
    A->>AR: Launch through Agent Runtime
    M-->>C: run_id + queued/running status
    loop Until terminal or awaiting input
        C->>M: get_agent_run(run_id)
        M->>DB: Read run and artifacts
        M-->>C: Status, output, artifacts
    end
    DB-->>UI: Normal run plus MCP client attribution
```

MCP-started runs appear in the existing Agent Runs UI with an `MCP · <client>` badge. They retain normal Helpin run state, artifacts, approvals, interactions, billing checks, and runtime behavior.

V1 completion is polling-based. External completion webhooks and persistent MCP notifications are not required or implemented. Clients poll `get_agent_run` and receive normal Helpin run links for inspection.

## 10. MCP resources

Resources provide addressable read access using the same tool authorization and execution boundary.

| Resource | Backing behavior |
| --- | --- |
| `helpin://workspace/current-context` | Current connected Helpin context |
| `helpin://tasks/{task_id}` | `get_task` |
| `helpin://documents/{document_id}` | `get_document` |
| `helpin://crm/deals/{deal_id}` | `get_crm_deal` |
| `helpin://support/conversations/{conversation_id}` | `get_support_conversation` |
| `helpin://agent-runs/{run_id}` | `get_agent_run` |

A resource or resource template is registered only when its backing tool is visible to the current principal.

## 11. MCP prompts and client Skills

The server exposes six workflow prompts:

| Prompt | Outcome |
| --- | --- |
| `plan_feature` | Research related Helpin work, draft a feature plan, and create approved documents/tasks |
| `prepare_release` | Review release evidence, blockers, docs gaps, and durable agent work without deploying |
| `delegate_to_helpin_agent` | Select an agent, start one durable run, poll it, and report artifacts |
| `triage_customer_issue` | Investigate a support issue and prepare product follow-up without sending a reply |
| `docs_maintenance` | Find stale documentation and make narrow, safe block-level updates; publish or archive only on explicit request |
| `review_pipeline` | Review CRM pipeline evidence and make only the specific changes the user confirms |

Prompts are registered only when the required underlying tool is visible.

The repository also includes a portable client package at `integrations/helpin-mcp/`:

- six Markdown workflow prompt sources
- six Codex-compatible Skills
- per-Skill `agents/openai.yaml` metadata declaring the Helpin MCP dependency
- a manifest describing transport, authentication, prompts, Skills, and excluded actions
- no embedded credentials

The bundled Skills are:

- `helpin-feature-to-delivery`
- `helpin-release-readiness`
- `helpin-delegate-agent`
- `helpin-support-to-product`
- `helpin-docs-maintenance`
- `helpin-crm-pipeline-review`

## 12. Helpin UI

Workspace members with `workspace.read` can open **Settings → API & MCP access**.

### 12.1 Setup

- shows the hosted MCP URL
- provides copyable JSON client configuration
- explains the OAuth connection steps and provides a prompt for the connected client to read its workspace identity
- shows effective workspace status, default mode, and allowed toolsets
- distinguishes workspace enablement from the platform rollout switch

### 12.2 Connections

- lists the user's connections, or all workspace connections for managers
- shows client name, connected time, toolsets, read-only/write mode, last use, and status
- shows the latest successful `get_current_context` call recorded for each connection in the retained audit history. After running the setup prompt, choose **Refresh** to see its timestamp.
- allows immediate revocation
- provides a manager-only **Revoke all** action

The workspace-wide action revokes:

- all active user connections
- all refresh-token families
- all active service principals
- all service tokens

### 12.3 Service accounts

Managers can:

- create a named, scoped service principal
- choose scopes, toolsets, and read-only mode
- set an optional expiration
- rotate tokens
- revoke a token or the complete service principal
- copy a new secret from a one-time display

### 12.4 Activity

Authorized settings readers can review recent sanitized activity, including:

- connection authorization and revocation
- token issuance, refresh, reuse denial, and revocation
- successful, denied, and failed tool calls
- rate-limit denials
- policy changes
- service-principal creation
- workspace-wide revocation

### 12.5 Workspace policy

Managers can configure:

- whether MCP is enabled for the workspace
- whether all connections are forced read-only
- whether service accounts are allowed
- allowed toolsets
- allowed scopes

## 13. Security and privacy controls

### 13.1 Workspace isolation

- Workspace identity is established at consent or service-principal creation.
- Tool inputs do not accept `workspace_id`.
- Direct entity reads verify workspace ownership.
- Existing repositories and domain services continue to apply their normal isolation and validation.
- Authorization is re-evaluated for both tool discovery and execution.

### 13.2 Credential security

- OAuth codes, refresh tokens, and service tokens are stored hashed.
- Access tokens are issuer- and resource-audience-bound.
- Redirect URIs must match a registered URI exactly.
- HTTPS is required except for OAuth loopback clients.
- PKCE S256 and state are required.
- Refresh tokens rotate and reuse revokes the family.
- Connection revocation invalidates current access tokens through token-version checks.
- Raw credentials are never returned by list APIs or written to audit events.

### 13.3 Data minimization

- Public support message reads (`list_conversation_messages`) exclude internal notes; reading internal notes or internal-note attachments requires `helpin.support.write`.
- Agent discovery omits provider credentials and private runtime configuration.
- Repository discovery returns metadata, not repository credentials.
- Audit events store request/result hashes rather than raw tool inputs and outputs.
- Results are capped at 256 KiB and list endpoints are bounded.

### 13.4 Request protection

- Request bodies are capped at 1 MiB.
- Browser Origin values must match the Helpin app, issuer, or MCP resource origin.
- Tools use strict schemas.
- Tool calls have a 30-second synchronous timeout.
- Mutations require replay protection.
- Tool annotations never grant access.

## 14. Rate and concurrency limits

The beta implementation applies the following starting limits:

| Limit | Default |
| --- | --- |
| General requests per connection/service principal | 60 per minute |
| General requests per workspace | 180 per minute |
| Workspace searches per connection/service principal | 20 per minute |
| Mutating calls per connection/service principal | 20 per minute |
| Agent-run starts per user | 10 per hour |
| Concurrent MCP-started runs per user | 3 |
| Concurrent MCP-started runs per workspace | 10 |
| Synchronous tool deadline | 30 seconds |
| Maximum structured result | 256 KiB |
| Maximum HTTP request body | 1 MiB |

General and tool-class limits are enforced at the MCP transport. Hourly and active agent-run safety limits are also checked against persisted Helpin audit/run data so they apply across connections and instances.

## 15. Audit, retention, and deletion

MCP audit records contain security metadata rather than raw business payloads:

- workspace and principal references
- client name
- event and tool name
- outcome and reason code
- request and result hashes
- duration
- timestamp

Retention defaults are:

- successful audit events: 90 days
- denied and error events: 365 days
- idempotency results: 24 hours
- expired authorization-code records: cleaned after expiration plus a short operational window
- expired refresh-token records: cleaned after the retention window

Workspace policies, connections, service principals, audit events, and run attribution use workspace foreign keys with deletion behavior defined in the migration. Authorization codes and refresh tokens cascade through their connection, and service tokens cascade through their service principal. Idempotency records are deliberately short-lived string-keyed replay records rather than workspace business data; they expire after 24 hours and are removed by cleanup.

## 16. Deliberately excluded capabilities

The public v1 server does not expose:

- deleting Helpin records
- sending customer support replies without the explicit `helpin.support.reply` scope
- creating a public support reply draft through the run-scoped internal draft contract
- deleting documentation (archive and restore are available)
- publishing without the explicit `helpin.docs.publish` scope and `docs.publish` permission
- broad document-content replacement through `write_document_content` (use version-checked `edit_document` instead)
- applying document change proposals without a reviewer who holds `docs.edit`
- sending CRM email
- CRM enrichment, merge, or bulk deletion (bounded batch create and update is available through `upsert_crm_records`)
- member, role, workspace-security, or billing administration
- integration installation or credential management
- raw Git, GitHub, storage, OAuth, or provider credentials
- local shell, filesystem, or unrestricted repository tools
- deployment actions
- external completion webhooks

These exclusions are server-enforced by the curated catalog. They are not prompt-only instructions.

## 17. Client setup

Use the hosted URL in a remote MCP client:

```json
{
  "mcpServers": {
    "helpin": {
      "url": "https://mcp.helpin.ai/mcp"
    }
  }
}
```

For an individual user:

1. Add the Helpin MCP URL to the client.
2. Start the client's OAuth connection flow.
3. Sign in to Helpin.
4. Select one workspace.
5. Remove scopes/toolsets the client does not need.
6. Keep read-only mode unless the workflow needs to change records or run agents.
7. Approve the connection.

For headless automation:

1. A workspace manager enables service accounts in MCP policy.
2. Create a named service principal in **Settings → API & MCP access → Service accounts**.
3. Select the smallest required scopes and toolsets.
4. Set an expiration when practical.
5. Copy the token from the one-time secret dialog.
6. Store it in the automation's secret manager.
7. Revoke or rotate it from Helpin when ownership or use changes.

## 18. Public endpoints

| Endpoint | Purpose |
| --- | --- |
| `GET /.well-known/oauth-authorization-server` | OAuth authorization-server metadata |
| `GET /.well-known/oauth-protected-resource` | MCP protected-resource metadata |
| `/mcp` | Authenticated Streamable HTTP MCP endpoint |
| `/mcp/readonly` | Same endpoint with read-only mode forced: only read tools are listed and callable, whatever the connection's grant allows |
| `POST /api/mcp/oauth/register` | Dynamic public-client registration |
| `GET /api/mcp/oauth/authorize` | Redirect into the authenticated Helpin consent UI |
| `POST /api/mcp/oauth/token` | Authorization-code and refresh-token grants |
| `POST /api/mcp/oauth/revoke` | OAuth token revocation |

The normal authenticated Helpin API also provides consent-model and workspace-management routes for the UI. Those routes use Helpin session authentication, workspace middleware, and settings permissions rather than MCP bearer credentials.

## 19. Platform configuration and rollout gates

| Environment variable | Purpose |
| --- | --- |
| `MCP_PUBLIC_BASE_URL` | Public origin used for MCP and OAuth metadata |
| `MCP_SERVER_ENABLED` | Global emergency and rollout switch |
| `MCP_OAUTH_ENABLED` | Enables OAuth registration, consent, code exchange, and refresh |
| `MCP_SERVICE_TOKENS_ENABLED` | Enables restricted service-principal credentials |
| `MCP_PM_WRITE_ENABLED` | Enables public PM mutations |
| `MCP_DOCS_WRITE_ENABLED` | Enables public Docs mutations |
| `MCP_AGENT_RUN_ENABLED` | Enables starting and cancelling agent runs |
| `MCP_CRM_ENABLED` | Enables CRM discovery and execution |
| `MCP_SUPPORT_ENABLED` | Enables Support discovery and execution |

Deployment manifests for Helpin Cloud set `MCP_SERVER_ENABLED` explicitly. The public MCP flags also default to true when unset in [configuration](../server/internal/config/config.go). Explicit Kubernetes environment values take precedence over `envFrom`/Doppler values. These are source defaults and desired configuration, not evidence of live deployment state.

The global switch stops OAuth issuance and MCP execution while leaving authenticated Helpin settings and revocation controls available.

## 20. Deployment flow

The following is a controlled-rollout procedure for a new environment, not a
record of the current staging or production rollout.

```mermaid
flowchart TD
    Build[Build server and frontend images] --> Migrate[Apply/verify public MCP migration]
    Migrate --> Deploy[Deploy API, UI, and dedicated ingress]
    Deploy --> Disabled[MCP_SERVER_ENABLED=false]
    Disabled --> Verify[Verify DNS, TLS, metadata, OAuth, audit, and revocation]
    Verify --> Workspace[Enable selected pilot workspace policies]
    Workspace --> Flag[Set environment rollout flag true]
    Flag --> Clients[Test supported clients and workflow matrix]
    Clients --> Expand[Expand rollout]

    Incident[Security or reliability incident] --> Off[Set global switch false]
    Off --> Revoke[Revoke affected workspace/client credentials]
    Revoke --> Investigate[Investigate sanitized audit and run attribution]
```

Before enabling an environment:

- apply and validate `202607100003_public_mcp.sql`
- verify `mcp.<environment>` DNS and TLS
- verify OAuth metadata uses the public MCP origin
- confirm the global and domain feature flags
- exercise cross-workspace and IDOR tests
- verify revoke latency with already-issued access and refresh tokens
- test tools, resources, prompts, and polling in supported clients
- confirm audit cleanup and incident procedures
- enable only approved pilot workspaces

## 21. Implementation map

| Area | Primary implementation |
| --- | --- |
| Protocol server, resources, prompts, and transport limits | `server/internal/mcpserver/server.go` |
| Public catalog, scopes, toolsets, and annotations | `server/internal/service/mcp_catalog.go` |
| OAuth, PKCE, refresh rotation, discovery, and revocation | `server/internal/service/mcp_oauth.go` |
| Principal, policy, service-account, and authorization boundary | `server/internal/service/mcp_service.go` |
| Tool execution, schemas, idempotency, results, and agent delegation | `server/internal/service/mcp_tools.go` |
| Persistent policy, tokens, audit, replay, limits, and attribution | `server/internal/repository/mcp.go` |
| HTTP OAuth and management adapters | `server/internal/handler/mcp.go` |
| Routes and dependency wiring | `server/internal/router/router.go`, `server/cmd/api/main.go` |
| Database schema | `server/internal/dbmigrate/sql/202607100003_public_mcp.sql` |
| Settings UI | `frontend/src/pages/settings/MCPSettingsPage.tsx` |
| OAuth consent UI | `frontend/src/pages/oauth/MCPAuthorizePage.tsx` |
| Client workflow package | `integrations/helpin-mcp/` |

## 22. Validation coverage

The implementation includes automated checks for:

- issuer- and audience-bound MCP access tokens
- single-use authorization codes
- atomic refresh-token rotation
- PKCE S256 verification
- strict tool schemas and rejection of workspace-override properties
- workspace-policy scope/toolset narrowing and forced read-only behavior
- platform domain flags
- the 111-tool catalog
- the `/mcp/readonly` endpoint forcing read-only mode, including parity tools for epics, sprints, objectives, labels, workflows, members, CRM, and support organization
- document image uploads: presigned upload with storage verification, and SSRF-safe copy from a public URL
- document lifecycle tools: publish, unpublish, archive, restore, and rename, including typed error codes
- typed `NOT_FOUND`, `INVALID_INPUT`, `VERSION_CONFLICT`, and `FORBIDDEN` errors for command-backed tools, including `add_task_comment` calls with no agent-run target
- exclusion of deferred destructive, support-draft, and customer-send actions
- agent-run privacy: runs started outside a dock chat never reuse a chat's run, and `get_agent_run` / `cancel_agent_run` hide other users' dock chat runs
- persisted agent-start and active-run safety counts
- MCP tool annotations and structured output schemas
- general and tool-class rate limits
- settings navigation visibility and permissions
- Go API and migration builds
- TypeScript and production frontend builds
- client Skill package validation

Client interoperability, OAuth conformance, penetration testing, DNS/TLS validation, and failure drills remain environment release checks rather than claims made by unit tests.

## 23. Current beta constraints

- General/search/write transport rate counters are process-local; persisted hourly and concurrent checks protect agent starts across instances. A distributed limiter is a future scale hardening step.
- V1 uses polling for durable run completion and does not provide external webhooks, persistent MCP notifications, or native MCP Tasks.
- Some reused command-backed list tools provide bounded projections rather than a uniform cursor contract across every product area.
- The MCP service shares the Helpin API process, although its dedicated hostname and ingress provide a separate public routing and operational boundary.
- Marketplace submission, one-click client installation, percentage rollouts, client denylists, and dedicated operational dashboards remain rollout/GA work.

## 24. Current completion boundary

The repository contains the complete controlled-beta implementation:

- protocol transport and discovery
- user OAuth and service credentials
- workspace-bound authorization
- 49-tool curated catalog
- resources and prompts
- six client Skills
- safe mutation replay
- rate and concurrency controls
- audit and retention
- Agent Runtime delegation through normal Helpin runs
- setup, consent, policy, activity, credential, and revocation UI
- migration and dedicated ingress configuration

The service is not live merely because the code is deployed. Environment enablement, DNS/TLS verification, migration application, client compatibility testing, security review, and workspace rollout approval remain operational release gates.
