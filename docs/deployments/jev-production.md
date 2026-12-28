# Jev support integration

This guide is for operators configuring Jev support decisions and contributors
tracing their behavior. The checked-in API enables routing, tagging, handoff, and
follow-up decisions by default when a valid `JEV_API_KEY` configuration is supplied.
Source presence and manifests do not establish that the deployed secret contains
the key or that production is running this code.

The original implementation used `feat/semantic-decision-engine` and a
`release/jev-production` branch based on `b746ff2d9`; those are historical release
records, not instructions to switch to or deploy those branches.

## Behavior

- **Routing:** existing human ownership, channel/settings, entitlement, explicit
  rules and daily triage budget checks retain precedence. The dynamic mailbox
  descriptions go to Jev. An accepted result uses the normal triage suggestion/
  auto-move path, so existing `TriageAutoMoveEnabled` still controls actual moves.
  Shared/unknown keeps the existing shared behavior. Low probability, malformed
  response, version mismatch, timeout, provider failure, admission cap or usage
  persistence failure falls through to the existing LLM. If Jev routing is enabled,
  the optional local-model path is skipped to avoid a three-stage cascade.
- **Tags:** a durable API worker evaluates existing workspace tags independently
  after eligible customer replies, including human-owned conversations. Routing
  and AI reply startup do not call or wait for the tagging classifier. The input is up to 12 recent
  public reply turns ending at the triggering message. Helpin includes only whole
  turns that fit the tag budget. It excludes internal notes and sender identity
  fields. An oversized latest turn skips both tagging and priority.
  At most 50 tag questions share a request; larger taxonomies use additional
  batches and the same combined daily cap. Routing uses its own request so its
  input/decision contract remains unchanged.
- **Tag writes:** add matching existing tags only; no taxonomy creation, no
  removal of human tags. Manual removals carry `tag_id` metadata and suppress
  re-application on later replies; legacy name-only removal messages are also
  recognized. The worker rechecks evidence, source eligibility, current tag names
  and manual removals after classification. Tag writes, audit notes and job
  completion commit together under a fenced lease and conversation lock. Manual
  tag edits share that lock. AI additions have a Jev system message and
  publish the normal conversation-update event. Uncertain tags remain unchanged.
  This reduces routine tagging; it does not eliminate every need for review.
- **Handoff detection:** eligible customer replies are assessed before the support
  agent starts or resumes. Accepted human requests, repeated failed troubleshooting,
  and outstanding human actions use the existing handoff flow, briefing, assignment,
  notifications and analytics. Explicit human-request phrases and turn caps retain
  precedence. Ownership, latest public message and AI control version are rechecked
  after the provider call and fenced again when committing the handoff.
- **Follow-up classification:** due, eligible inactivity episodes are assessed before
  launching Runtime. `team_owes_work` and `needs_human` hand off with the existing
  internal briefing; `confirmed_resolved` and `no_follow_up` skip reminders without
  closing the conversation. `waiting_customer` launches the restricted Runtime
  writer for the contextual question and separate closure notice. Runtime still
  reviews evidence and may choose a safer handoff or skip. Its persisted run input
  contains the accepted classification. Existing sequence timing, delivery checks,
  reply/edit cancellation, citations, ownership and final outcome guards remain.
- **Lifecycle context:** complete public reply text, message IDs and sender roles,
  within the handoff or follow-up budget. Identity metadata, internal notes and deleted
  messages are excluded. Missing source, a newer public reply, empty-text turns or
  oversized history fall back to Runtime instead of truncating away obligations.
  Uncertain decisions, provider/audit/usage failures, admission limits and duplicate
  evaluations also preserve the original Runtime path. No key means no Jev calls.
- **Independent controls:** routing, tags, priority, handoff and follow-up each support `primary`, `shadow`,
  and `off`. Shadow calls record results without applying Jev decisions. Routing,
  handoff and follow-up calls remain synchronous with bounded provider deadlines;
  tagging runs in the background in both primary and shadow modes. More than 50
  eligible tags require multiple bounded requests in the tagging job.
- **No key:** no Jev client is constructed; existing product behavior remains.

The widget and inbound-email triage paths call `EvaluateAndRoute` for routing.
Tagging jobs are recorded by the message insert trigger, independently of routing
ownership, settings and rules. Newer public customer replies supersede older
queued tagging work; only the latest eligible message is classified.

The same job asks Jev for the conversation's priority, in the same request as the
first batch of tags. It only raises priority (low, medium, high, urgent), never
lowers it, and stops once anyone other than Helpin AI has changed the priority. It
skips resolved and spam conversations and workspaces that turned off "Let Helpin AI
raise priority" (`ai_priority_enabled`, on by default) on the SLA policies settings
page. The change is recorded as a Helpin AI timeline event, and matching SLA
policies apply to the new priority.

## Background tagging setup

Apply migration `202610030001_support_tag_jobs.sql` through the migration CLI
before starting this API version. AutoMigrate alone does not install its trigger.
The migration adds `support_tag_jobs` and triggers for atomic enqueue and privacy
cleanup. It does not backfill existing messages. Queue rows contain identifiers
and delivery state, never message text.

Each API process runs a cancellable tagging worker, polling once per second and
draining batches of up to eight jobs. PostgreSQL leases prevent duplicate claims
across replicas. No Temporal, Redis, new environment setting or UI action is
required. Tags arrive through the existing realtime conversation updates; queue
load and provider latency determine when they appear.

Each attempt has a 30-second deadline and a two-minute fenced lease. Provider,
audit or database failures retry at one, two, four and eight minutes, with at most
five attempts. Expired leases recover after restarts. Jev's existing cache and
shared daily cap still apply. Off, missing-key, excluded-workspace or denied
entitlement jobs are acknowledged without a provider call. Deleted, anonymized,
superseded or changed evidence cannot receive a stale tag result. Failed jobs
remain visible in the queue with a safe result code for operator inspection.

## Configuration

All values are server-side; credentials are never exposed to the browser.

| Variable | Default | Meaning |
|---|---|---|
| `JEV_API_KEY` | empty | Enables Jev client construction when supplied |
| `JEV_ROUTING_MODE` | primary | off / shadow / primary |
| `JEV_TAGS_MODE` | primary | off / shadow / primary |
| `JEV_PRIORITY_MODE` | primary | off / shadow / primary |
| `JEV_HANDOFF_MODE` | primary | off / shadow / primary |
| `JEV_FOLLOW_UP_MODE` | primary | off / shadow / primary |
| `JEV_TIMEOUT_MS` | 1000 | Per-request deadline, at most 2000; no immediate retries |
| `JEV_WORKSPACE_IDS` | empty | All workspaces; specify IDs to restrict |
| `JEV_ROUTING_THRESHOLD` | 0.90 | Minimum selected mailbox probability |
| `JEV_TAG_THRESHOLD` | 0.95 | Minimum yes probability for a tag |
| `JEV_PRIORITY_THRESHOLD` | 0.95 | Minimum probability for the selected priority |
| `JEV_HANDOFF_THRESHOLD` | 0.95 | Minimum selected handoff probability |
| `JEV_FOLLOW_UP_THRESHOLD` | 0.95 | Minimum selected follow-up state probability |
| `JEV_DAILY_LIMIT` | 1000 | Combined API attempts per workspace, per UTC day |

When a key is present, invalid modes, out-of-range thresholds, or a timeout above
2000 ms fail service/client construction and stop API startup. The timeout is
rejected, not clamped. The request-failure fallbacks described above apply after
successful initialization. See [API wiring](../../server/cmd/api/main.go) and
[configuration validation](../../server/internal/service/support_jev.go).

Thresholds are provisional operational settings, **not** measured 90%/95%
correctness guarantees. The provider confidence (distribution concentration) is
stored separately and never substituted for a probability. The API and Temporal
worker pin `jev-1.16.0` for Helpin decisions, including coverage classification.
Both reject responses for a different version. Deploy both from the same
revision. The existing `JEV_API_KEY` continues to authenticate requests directly
to `https://api.typesafe.ai/v1/systemone`. When enabled, requests can include
customer data such as conversation text and tag names.
The previous frozen Helpin export benchmark remains a separate pending action;
this implementation/test run does not send those records.

## Context budgets

The API and Temporal worker use the same [local token estimate](../../server/internal/decision/context.go).
These optional limits apply to the shared evidence in each request. Set the
same overrides in both processes. Empty values use the defaults. Values outside
the integer range 1–32,000 fail configuration loading.

| Decisions | Default estimated tokens | Environment variables |
| --- | ---: | --- |
| Routing, tags and priority | 8,000 | `JEV_ROUTING_CONTEXT_TOKENS`, `JEV_TAGS_CONTEXT_TOKENS` |
| Incoming support message screening | 8,000 | `JEV_SUPPORT_SCREENING_CONTEXT_TOKENS` |
| Flow conditions, answer evidence, icons | 8,000 | `JEV_AUTOMATION_CONDITION_CONTEXT_TOKENS`, `JEV_ANSWER_EVIDENCE_CONTEXT_TOKENS`, `JEV_ICON_SELECTION_CONTEXT_TOKENS` |
| Handoff, follow-up, PM triage | 16,000 | `JEV_HANDOFF_CONTEXT_TOKENS`, `JEV_FOLLOW_UP_CONTEXT_TOKENS`, `JEV_PM_CONTEXT_TOKENS` |
| Support Improvements, meeting follow-up routing | 24,000 | `JEV_COVERAGE_CLASSIFICATION_CONTEXT_TOKENS`, `JEV_COVERAGE_TOPIC_MATCHING_CONTEXT_TOKENS`, `JEV_MEETING_ROUTING_CONTEXT_TOKENS` |

Helpin also checks the [standard Jev context limits](https://docs.typesafe.ai/models#context-length).
Shared evidence plus any one question, including instructions, choices and
framing, must fit 32,000 estimated tokens. A request counts the shared evidence
once and all questions together against 64,000. These checks occur before
reserving a daily attempt. PM triage keeps the complete source and skips
candidates that do not fit, trying later candidates until ten fit or the list runs out.

The estimate can differ from the provider's tokenizer. Raising a limit allows
larger inputs through and can increase usage. Helpin records the token counts
returned by TypeSafe. A provider rejection still counts as an attempted call.

## Usage, audit and failure behavior

A workspace row lock serializes admission. An event is reserved before each call,
so simultaneous duplicate requests cannot both execute and failed calls consume
the cap. The fingerprint includes model/question contract, input, dynamic
choices and the operation's mode and threshold. Identical successful decisions
are validated and reused without another provider call or usage record. Domain
ownership, evidence and action guards still apply. A model version, mode or
threshold change requires a fresh decision. Expect fewer cache hits initially.

Failed or pending attempts suppress repeated calls for one minute. A later
evaluation may retry within the remaining shared daily cap; this is not a
background retry job. An expired pending attempt is marked abandoned before a
replacement is admitted, and late completions cannot overwrite it. Unavailable,
invalid or unpersisted results keep the existing fallback behavior.

The existing `support_conversation_triage_events` table stores `jev_decision`
events containing probabilities, provider confidence, modes, thresholds, version,
usage and status. It does not store request text or the credential. Provider errors
never include response bodies. `ai_execution_usage` records token usage with a
unique call identity in both editions. **This initial Jev path is operator-funded
and does not debit customer AI credits.** The ordinary LLM fallback retains its
existing metering. This explicit pilot cost policy avoids inventing customer
pricing for a new provider; a per-workspace daily call cap bounds request volume.

`helpin_ai_decisions_total` and `helpin_ai_duration_seconds` use separate
`routing`, `tagging`, `handoff` and `follow_up` operation labels. Outcomes distinguish
`success`, `cached`, `cooldown`, `daily_limit`, `input_limit`, `skipped` and `error`.
`routing_selection` separately records `accepted` or `fallback`. Labels contain
no conversation IDs or customer text. These counters describe execution, not
classifier accuracy. Configure the API's `METRICS_ADDR` to expose `/metrics`.

Background tagging requires the migration above, with no new runtime dependencies. The shared
`internal/decision.Provider` / `DecideMany` contract now powers handoff and
follow-up classification. CRM and agent selection remain outside this integration.

## Validation commands

```sh
cd server
go test -race ./internal/decision ./internal/service ./internal/config \
  -run 'Test(SupportInboxTriage|SupportTag|SupportDecision|Jev)' -count=1
go vet ./...
go build ./...
```

Tests use fake HTTP transports and SQLite fixture conversations. Admission and
retry concurrency can also be checked with a disposable PostgreSQL database:

```sh
PM_TRIAGE_TEST_DATABASE_URL=postgres://... go test -race -tags integration \
  ./internal/repository -run 'Test(SupportJevPostgres|SupportTagJobPostgres)' -count=1
```

These checks do not use
production credentials or send customer text to Jev. Earlier synthetic API measurements are retained in the semantic-decision-engine research worktree.

## Recorded validation result (2026-09-17)

The following is the implementation author's historical report. This docs audit
compared source but did not rerun these full suites, access a production cluster,
or verify the referenced release branches. Use results from the exact revision
you intend to deploy.

Community and enterprise builds pass, as does `go vet ./...`. Targeted tests pass
with `-race`. Full service, repository, config and decision package tests pass
with `TZ=UTC`. Two existing SQLite expiry tests fail in the machine's local
Europe/Berlin timezone; the same failures were reproduced using pre-Jev merged
sources via a Go overlay. No unrelated expiry code was changed.

The isolated production release also passed targeted race tests, enterprise build,
and `go vet ./...` on 2026-09-17.

## Production activation and rollback

The existing main-branch production workflow builds the server family and updates
production GitOps manifests. Production loads environment values from Kubernetes
secret `helpin/helpin-secrets`. The local `server/.env` is not deployed.
Configure `JEV_API_KEY` in the production secret source; do not commit it.
All four decisions default to primary when the key exists. Check all four mode
overrides when enabling.

After secret synchronization, restart the API deployment through the normal
operations process and verify rollout readiness, `/api/health`, Jev audit-event
status, tag additions, routing outcomes and LLM fallback errors. A healthy HTTP
endpoint alone does not prove Jev is active.

Emergency feature rollback: set `JEV_ROUTING_MODE=off`, `JEV_TAGS_MODE=off`,
`JEV_PRIORITY_MODE=off`, `JEV_HANDOFF_MODE=off` and `JEV_FOLLOW_UP_MODE=off`, then restart
the API deployment. Existing LLM routing remains available. Already-added tags and raised
priorities are not automatically reverted.
For binary rollback, select the previously verified release from the current
GitOps history and deployment record. The original rollout named
`server-v0.95.403`; it is not a permanently valid rollback target. The GitOps
[production API manifest](https://github.com/helpin-ai/gitops/blob/main/helpin/prod/server.yaml) identifies the desired image
and secret reference, but does not prove cluster state. Jev uses existing schemas.

## Lifecycle integration verification

The lifecycle extension was originally developed on `feat/jev-support-lifecycle`. It reuses
existing schemas and public APIs; there is no new UI, migration or dependency.
Existing inbox handoff notes, follow-up status/reason and conversation events
expose the outcomes. Both new controls are independent of routing/tagging.

Capability parity: customer reply entry points, channel settings, explicit human
requests, hard turn caps, ownership, agent permissions, reply billing, episode
eligibility, timing, delivery verification, citation validation, human takeover,
reopening and two-stage reminders retain their existing paths. New decisions
only bypass Runtime when no generated reply is needed. Jev calls share the
operator-funded admission cap and audit/usage accounting; Runtime generation
retains its existing metering.

Test commands (from `server/`):

```sh
TZ=UTC go test -race ./internal/service ./internal/config ./internal/decision \
  -run 'Test(Jev|SupportFollowUp|SupportAIControl|SupportChat|ScheduledSupportFollowUp)' -count=1
# Use a disposable PostgreSQL database, never production.
TZ=UTC SUPPORT_FOLLOWUP_TEST_DSN='host=127.0.0.1 port=5432 user=postgres password=test dbname=test sslmode=disable' \
  go test -race -tags=integration ./internal/service \
  -run 'Test(JevFollowUpPostgres|SupportFollowUpPostgres|SupportAIControlPostgres)' -count=1
go vet ./...
go build ./...
go build -tags=enterprise ./...
```

Tests use synthetic conversations and fake provider/Runtime responses. They verify
wiring and guarded effects, not Jev classification accuracy on customer data.
Thresholds remain provisional; no live customer transcript evaluation or production
deployment is part of these local checks.

The original implementation report records lifecycle validation on 2026-09-17 as passing: full service, repository, config and
provider suites with `TZ=UTC` and `-race`; the targeted PostgreSQL lifecycle and
control integration suites with `-race`; `go vet ./...`; and community/enterprise
builds. PostgreSQL tests used a disposable local container, removed afterward.


## PM triage

The PM integration uses the same configured Jev provider and workspace allowlist,
with independent controls:

| Variable | Default | Meaning |
| --- | --- | --- |
| `JEV_PM_MODE` | primary with a key | off / shadow / primary |
| `JEV_PM_THRESHOLD` | 0.95 | Minimum selected-option probability |
| `JEV_PM_DAILY_LIMIT` | 1000 | Separate attempted calls per workspace per UTC day |

Apply `202609170002_pm_triage.sql` through the normal migration runner before
starting this API version. Its assessment and label-suppression tables are SQL-owned.
Provider usage is recorded as `pm_triage`, under the operator-funded pilot policy.
Failed calls consume admission budget; identical successful inputs reuse an
actor-scoped assessment. Internal support notes are excluded from Jev context.

Primary mode automatically adds qualifying existing task labels on creation and
content edits. Human removals suppress later automatic additions. Task type/team
changes, task relationships and support task creation require review. Priority is
not derived from classifier probability. Shadow mode records decisions without
applying labels or exposing suggestions. Set `JEV_PM_MODE=off` to disable PM
classification independently of support routing and lifecycle decisions.

## Implementation references

- [Provider contract](../../server/internal/decision/jev.go): endpoint, pinned model,
  timeout and response validation.
- [Decision service](../../server/internal/service/support_jev.go) and
  [admission repository](../../server/internal/repository/support_jev.go): modes,
  tag batching, usage records, fingerprints and daily cap.
- [Lifecycle context](../../server/internal/service/support_jev_lifecycle.go),
  [handoff](../../server/internal/service/support_chat_jev.go), and
  [follow-up](../../server/internal/service/support_ai_follow_up_jev.go): bounded
  complete history, guarded outcomes and Runtime fallback.
- [Production workflow](../../.github/workflows/deploy-prod.yml): server builds
  depend on detected server changes or an explicit forced release, not every
  documentation-only push to main.
