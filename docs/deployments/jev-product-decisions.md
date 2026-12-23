# Jev product decisions

Operators can use this guide to configure and test seven independent, operator-funded Jev classifiers before deploying the API and worker. CRM signal classification is excluded. A configured `JEV_API_KEY` enables these classifiers by default. Explicit feature modes and the workspace allowlist still take precedence.

## Controls and rollout

Apply the database migrations through `20261223170100000000_support_screening_indexes` before enabling the code. The support screening migrations register the classifier and add concurrent indexes for repeated submissions and delayed delivery checks. The API and Temporal worker need the same settings.

All seven modes default to **primary**, thresholds to **0.95**, and daily limits to **1000 attempted calls per workspace per feature**.

| Environment prefix | Purpose |
| --- | --- |
| `JEV_MEETING_ROUTING` | Internal/customer meeting follow-ups |
| `JEV_COVERAGE_CLASSIFICATION` | Conversation and knowledge-gap categories |
| `JEV_COVERAGE_TOPIC_MATCHING` | Same-need versus related/distinct topic candidates |
| `JEV_AUTOMATION_CONDITION` | Optional semantic filters on event-triggered Flows |
| `JEV_ANSWER_EVIDENCE` | Support of a question by each returned knowledge excerpt |
| `JEV_ICON_SELECTION` | Icon suggestions for new collections and inboxes |
| `JEV_SUPPORT_SCREENING` | Distinguish routine product questions from ambiguous requests for restricted information |

Each prefix accepts `_MODE=off|shadow|primary`, `_THRESHOLD`, `_DAILY_LIMIT`, and `_CONTEXT_TOKENS`. `JEV_API_KEY` and `JEV_WORKSPACE_IDS` are shared with the existing support integration. Without a key, no provider is constructed. Use a limited workspace allowlist for an initial pilot. Thresholds are provider probabilities, not locally calibrated accuracy estimates.

Translation and language detection use the configured translation provider. They
have no Jev dependency. Retired `JEV_TRANSLATION_REVIEW_*` and
`JEV_LANGUAGE_DETECTION_*` settings are ignored.

For an evaluation-only rollout, explicitly set the relevant `_MODE=shadow` with reviewed, representative multilingual examples. Compare routing/category/matching outputs against human decisions and review false positives, abstention, fallbacks, latency, and usage. Promote one feature at a time after acceptable results. Synthetic tests verify mechanics and guards; they do not establish classifier quality on real customer traffic.

Returning a mode to `off` stops new calls and restores existing behavior for meetings and Coverage, and removes advisory answer labels. It does not reverse existing assignments. Existing topic membership history supports human correction; canonical topics are never automatically merged or deleted.

**Flow exception:** a configured semantic condition is an explicit gate. Off, shadow, missing key, budget limits, provider/audit failures, oversized input, uncertainty, and stale evidence all skip the action. Turning the classifier off must never bypass that gate. To remove it, clear the condition in the Flow editor. The editor shows configuration availability and disables adding or editing conditions without active Jev. Saved conditions remain visible and can be explicitly removed; unrelated edits remain possible. The API also rejects new or changed conditions while unavailable. Availability describes configuration, not provider health or remaining budget. Conditions are supported on event-triggered Flows; schedule/CRM-playbook conditions are rejected. Existing Flows without conditions keep their behavior.

## Evidence and behavior

- Meetings: keep generated draft text. Assess complete bounded draft/transcript input and select an exact supplied quote supporting the scope. Incomplete/oversized input or ambiguous output keeps the previous routing path. Existing revision, linked-work and pending-draft guards still apply.
- Coverage: constrain the existing narrative generator to accepted classifications. Reject contradictory generated categories before persisting a finding. Jev does not generate recommendations or set business priority.
- Topic matching: compare up to 12 open, workspace-owned candidates selected from the existing top-500 topic list using Unicode token overlap. This candidate set is explicitly non-exhaustive; it is not semantic vector retrieval. Multiple confident matches or unresolved candidate uncertainty go to review. Manual assignments, dismissed/reviewed signals, superseded findings and edited/closed candidate topics are checked again inside the assignment transaction. New topic identity preserves Unicode and word order.
- Flow conditions: use supplied event metadata and the current task title/description when available. No extra document, PR-body, code or run-output fetching is implied. Existing entitlement, trigger, scope, loop, action and target guards remain. Re-read the Flow and task after classification before allowing an action. This revision check narrows the external-call race; it is not a distributed atomic transaction with the downstream action. Activity distinguishes a matching condition from an executed action and shows skipped/unavailable/uncertain/stale outcomes.
- Answer evidence: assess the actual question and the exact returned excerpts with source IDs, including preview searches. `answer_support` is advisory (`supported`, `partial`, `unsupported`, `uncertain`) and explicitly scoped to `returned_excerpt_only`. It does not filter/rerank retrieval, raise grounded confidence, or bypass citation, reply, handoff or publication guards. Full authorized evidence remains available to existing citation validation.

## Screen incoming support messages

Local rules apply across workspaces, including installations without Jev. A
held request stays available to staff. The only automatic response to a
direct restricted request is a short, chat-only decline in an eligible
AI-first widget. The same conversation can get at most one such decline
in two minutes. Reports, quoted requests, machine notices and suspicious
mail receive no automatic response from screening.

Jev only assesses uncertain wording when the workspace and channel permit AI.
Helpin sends the subject and message after masking common headers, email
addresses, links and credential patterns. Other personal details may remain
in free text. The classifier receives no conversation history, attachments
or tools. An input over 4,096 bytes stays in review. Only a high-confidence
routine classification in primary mode can clear an ambiguous request.
An outage, an invalid response, a budget limit, or a shadow or disabled
classifier leaves it in review. Switching this classifier off does not
disable the local rules or alter recipient restrictions.

The inbox API accepts `screening=review`, `screening=suppress` or
`screening=reviewed` alongside existing mailbox filters. Support editors
can post `message_ids` and a `resolution` of `legitimate` or `unwanted` to
`/api/support/inbox/conversations/{id}/screening/review`. Select up to
100 messages from the same conversation. A correction records who reviewed
each message and when. A teammate can write a fresh reply. Earlier replies
remain blocked. The review action never contacts the customer.

Use `GET /api/support/inbox/screening/counts` for the last seven days of
decisions in accessible mailboxes. Counts group messages by channel, action,
reason and review outcome. These are screening counts. Use provider delivery
records to investigate actual bounces.

## Operational details

The [context budgets](jev-production.md#context-budgets) allow 24,000 estimated evidence tokens for meetings and both Coverage classifiers, and 8,000 for the other product classifiers. Helpin checks the complete questions and request before reserving an attempt. Oversized evidence follows the feature's fallback. Answer evidence uses the excerpts returned by the support knowledge tool.

The direct provider deadline is at most two seconds. Failed or abandoned calls consume admission budget. Repeated pending or failed inputs have a one-minute cooldown. Identical ready results are cached by feature, version, model, evidence, questions and policy.

`jev_decision_attempts` stores evidence hashes, identity and structured outcomes, not raw evidence. Usage is recorded in `ai_execution_usage` with `jev_<feature>` and attempt-specific idempotency keys, without customer credit debits. Topic memberships, new meeting projections, Flow condition Activity and answer-tool labels carry assessment provenance. Provider/usage/audit errors cannot yield an actionable primary decision.

The API and Temporal worker expose `/metrics` when `METRICS_ADDR` is configured
for that process. Use separate addresses when running both on the same host and
scrape both processes. `helpin_ai_decisions_total` and
`helpin_ai_duration_seconds` label the six features by their lowercase
names above; PM assessments use `pm_triage`. Outcomes include `ready`, `shadow`,
`cached`, `pending`, `failed`, `daily_limit`, `input_limit` and `error` as applicable.
Duration measures decision service time, including admission, persistence and
cache hits. Counters distinguish cached results from new decisions. Labels contain no
source IDs or evidence. These metrics measure execution, not classifier quality.

## Verification

- Race-tested decision, configuration, meeting, Coverage, topic, answer-tool and Flow success/failure/fallback paths, with existing regression suites.
- Disposable PostgreSQL: both migrations applied twice; simultaneous admission deduplication and cap enforcement; nullable-agent condition history; concurrent human topic membership versus semantic assignment.
- Flow component tests: create/edit/remove round trip, scheduled-condition rejection, disabled/error states, Activity outcomes. Chromium harness tests exercise keyboard saving, narrow layout, light/dark themes and condition removal.
- Both API/worker editions and both frontend editions, backend vet, module tidy and clean-diff checks. Full service/repository/handler/model suites pass with `TZ=UTC`; two pre-existing SQLite expiry tests fail under local Europe/Berlin time and reproduce on the earlier PM branch.

Browser harness: `pnpm --dir frontend exec playwright test --config playwright.automation.config.ts`.
PostgreSQL tests: set `PM_TRIAGE_TEST_DATABASE_URL` to a disposable database, then run `go test -race -tags integration ./internal/repository -run TestJevProductPostgres` from `server/`.
