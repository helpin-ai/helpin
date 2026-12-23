# Install and manage Helpin with the CLI

Use the CLI to read an existing workspace from a terminal or a shell-capable AI assistant. Operators can also use it to download a verified Community release bundle, configure a server, and manage its Docker Compose services. It does not require host Go or Node.js.
The download flow requires a published Community release containing CLI assets;
source availability alone does not make the public installer usable.

## Read an existing workspace

Download a CLI release with the Support commands using the [downloader](#download-and-install). The CLI reads an existing workspace over HTTPS. Docker and Compose are needed only when running your own Helpin server.

Set `HELPIN_API_TOKEN` in your environment to a workspace token with the Support toolset and `helpin.support.read`. If you need a token, a workspace manager can issue one under **Settings → API & MCP access → Service accounts**. For a self-hosted workspace, also set `HELPIN_API_BASE_URL` to that instance’s `/public/v1` endpoint before running the command.

```sh
helpin support conversations list --limit 5
```

This lists up to five conversations you can access. For an AI assistant or script, supply the token through its execution environment and run `helpin support conversations list --limit 5 --json`. A successful response contains the conversation summaries in `data.items`, which can be empty. Authentication and request failures exit with a nonzero status.

If the executable is outside your `PATH`, use the command printed by the downloader.

### List a Support queue

Use a CLI build that lists `--filter` in `helpin support conversations list --help` and an API build that supports the [conversation filter](../api/openapi.json).

```sh
helpin support conversations list --filter inbox
helpin support conversations list --filter waiting
helpin support conversations list --filter waiting --status waiting_on_team
helpin support conversations list --filter snoozed --status waiting_on_customer --json
```

`inbox` lists open conversations in the human queue. `waiting` groups conversations by who needs to respond, with the longest waits first in each group. Snoozed conversations appear only under `snoozed`, even when they are waiting on a customer or teammate. Omit `--filter` to list all accessible conversations outside Snoozed.

Use `--inbox` with a mailbox name or `--inbox-id shared` for the shared mailbox. The older `--status waiting` matches only `waiting_on_customer`. Use `--filter waiting` for both reasons.

Summary JSON includes `waiting_since` and `snoozed_until`. Each is a timestamp or `null` when it does not apply. The table shows each timing column only when a row on the page has a value.

### Check for a newer CLI

Run `helpin version --check` to compare your installed binary with the latest
published standalone CLI release. AI assistants can run
`helpin version --check --json` and look for `"status":"update_available"`.
Use the returned `release_url` to download the binary and verify its checksum.
Ordinary `helpin version` works offline. Source builds and Community bundle
builds report `unknown` when checked against standalone CLI releases.

## Look up tasks linked to a support conversation

For linked tasks, your token also needs PM read access. Use a conversation ID from the list.

```sh
helpin support conversations tasks <conversation-id>
helpin support conversations tasks <conversation-id> --query "archived invoice" --reply
helpin support conversations tasks <conversation-id> --limit 25 --offset 0 --json
```

The table shows each visible task's key, title, and primary or related link. Add `--reply` to a first-page title query for a one-read handoff. A single match prints its key and title. Several matches prompt the operator to choose or narrow the query. An empty or incomplete page prints the next lookup step. JSON includes the conversation subject and `next_offset` for pagination.

## Edit and publish a Help Center article

Use a CLI build with `helpin docs` and an API build that lists `editDocument` in its [OpenAPI spec](../api/openapi.json). Set `HELPIN_API_TOKEN` to a token for the intended workspace with the Docs toolset. Read the article to get its version and block IDs. If the response includes `next_cursor`, pass it to the next read with `--cursor`.

```sh
helpin docs read "$document_id"
```

Save the edits in `edits.json`, using the actual version, block ID and wording from that read.

```json
{
  "expected_version": "<version from read>",
  "operations": [
    {"type": "replace_text", "block_id": "<block ID>", "old_text": "five days", "new_text": "three days"}
  ]
}
```

```sh
helpin docs edit "$document_id" --file edits.json
```

Body edits update the draft. A version conflict returns HTTP 409 and applies none of the edits. Read the latest version and review the change before retrying. To retry an identical write after a lost response, pass the same `--idempotency-key` on both attempts.

| Task | CLI | Required scope and teammate permission |
|---|---|---|
| Read body, document metadata or social preview | `docs read`, `docs metadata`, `docs social-preview` | `helpin.docs.read` and `docs.read` |
| Edit draft body, title, excerpt or tags | `docs edit` or `docs metadata` with `--file` | `helpin.docs.write` and `docs.edit` |
| Change public social preview metadata | `docs social-preview` with `--file` | `helpin.docs.publish` and `docs.edit` |
| Make the current draft live | `docs publish` | `helpin.docs.publish` and `docs.publish` |
| List redirects, targets and import history, preview a CSV or read a backup | `docs redirects list`, `targets`, `history`, `preview`, `backup` | `helpin.docs.read` and `docs.admin` |
| Change redirects, apply a CSV or restore a backup | `docs redirects create`, `update`, `apply`, `restore` | `helpin.docs.publish` and `docs.admin` |

For document metadata, send only the fields you want to change. Use `"excerpt": null` to clear the excerpt or `"tags": []` to clear all tags. Social previews support `og_title`, `og_description`, `og_image_url` (HTTPS), and `og_image_alt`. Use `null` to clear a preview field. Preview changes affect public output immediately.

```sh
echo '{"excerpt":"Updated return window"}' | helpin docs metadata "$document_id" --file -
helpin docs publish "$document_id"
```

### Review and create Help Center redirects

Redirects belong to the connected workspace. Search matches the old path. The API filters before pagination.

Use `--source` to filter by how a redirect was created.

- For explicit redirects, use `manual`, `cli`, `mcp`, or `api`. Use `legacy` for older manual rules with no recorded channel.
- For imports, use `imported` for all imports, `csv` for CSV uploads, or a provider name such as `helpscout`.
- For automatic redirects, use `auto_article_move`, `auto_collection_rename`, or `slug_change`.

```sh
helpin docs redirects list --source helpscout --search /article/ --page 1 --per-page 50
helpin docs redirects list --source cli
```

Find a published page in the right space before creating or editing a redirect. Pass one of `target_article_public_id`, `target_collection_public_id` or `target_path`. A path can include a locale. Legacy `target_collection_slug` and optional `target_article_slug` also work if they match exactly one published page. Helpin rejects ambiguous or missing destinations and redirect loops.

```sh
helpin docs redirects targets --search "getting started"
helpin docs redirects list --status missing
echo '{"source_path":"/old-guide","target_article_public_id":"a1b2c3d4"}' |
  helpin docs redirects create --file - --idempotency-key move-old-guide-1
echo '{"target_collection_public_id":"1234abcd"}' |
  helpin docs redirects update --id "$REDIRECT_ID" --file - --idempotency-key move-old-guide-2
```

Writes affect public routing immediately. Use the actual public IDs from `targets` and reuse an idempotency key only to retry the same request.

### Review a CSV and restore an import

Use a UTF-8 CSV with a header and up to 2,000 data rows. Keep the encoded API request within 1 MiB. Use local paths or URLs on the configured Help Center. Exclude query strings and fragments.

```csv
source_path,target_path
/article/123-old-guide,/articles/getting-started-a1b2c3d4
/old-category,/c/guides-1234abcd
```

```sh
helpin docs redirects preview --file redirects.csv --page 1 --per-page 50
```

Review every page of results. Check `current_page` for a live page that the rule would override and `before` for an existing rule that would change. Copy the returned `token` into `TOKEN`. If a target is ambiguous, replace its path with a candidate’s exact path and preview again.

```sh
helpin docs redirects apply --file redirects.csv --token "$TOKEN" --rows 1,2 --idempotency-key import-guides-1
helpin docs redirects history
helpin docs redirects backup --id "$IMPORT_ID"
```

`--rows` uses the preview’s one-based data row numbers. Omit it to include the full CSV. Blocked rows must be fixed or excluded. Unchanged rows are skipped. The server verifies the preview again and saves a backup in the same transaction as the changes. Use the import ID from the result or history to inspect the backup. Preview, history and backup accept `--page` and `--per-page`.

To undo the import, review the backup and then run the following command.

```sh
helpin docs redirects restore --id "$IMPORT_ID" --idempotency-key undo-guides-1
```

Restore removes rules created by this import and reinstates the previous destinations of updated rules. If a rule was changed or removed afterward, the restore stops without writing.

## Requirements

To run a Community server, use Linux or macOS on amd64 or arm64, with Docker Engine or Docker Desktop,
Docker Compose v2, Bash, OpenSSL, and curl. The bootstrap also needs `sha256sum`
or `shasum`. Allow at least 8 GB of RAM available to Docker and 20 GiB free
on the installation filesystem. An 8 GB server reports about 7.7 GiB usable;
`helpin doctor` and `install` accept 7.5 GiB or more, warn from 6 GiB, and fail
below that. Ensure Docker's own data disk also has room for
images and volumes. These are evaluation starting points, not capacity promises.
Native Windows is not supported by this installer. Use a Linux environment with
a reachable Docker engine. The CLI does not install Docker or change group
membership, firewalls, DNS, or system proxy services.

## Download and install

After the website installer and a Community release are published:

```sh
curl -fsSL https://helpin.ai/install.sh | bash
```

The downloader installs a platform-specific executable at `~/.local/bin/helpin`.
If that directory is already on `PATH`, use `helpin` directly. Otherwise follow
the printed shell-profile instruction, or continue using the absolute path.
The downloader verifies the executable's SHA-256 before replacing it and never
starts application services. To provision a new Community server, run `"$HOME/.local/bin/helpin" install`. For an explicit download version or destination:

```sh
curl -fsSL https://helpin.ai/install.sh | \
  HELPIN_VERSION=community-v0.2.0-rc.2 HELPIN_BIN_DIR="$HOME/.local/bin" bash
```

Use a tag listed on the releases page; the example tag is not a promise of
availability. Automatic discovery selects the first published Community tag
from GitHub's newest-first release list, including beta prereleases. It ignores
hosted-service tags. A release CLI installs its matching bundle by default.

Run `helpin` without arguments for the action menu, or `helpin install` for the
setup wizard. Choose `local` for this computer or `server` for a public host.
The default installation directory is `~/helpin`. Set `--dir` to choose another.
New CLI installations receive a distinct, persistent Compose project name so
separate installation directories do not share data volumes. Keep that name
when restoring or moving an installation; `configure` preserves it.
Local setup uses ports 8085, 8086, and 9005; the installer checks for conflicts.
It downloads the bundle, verifies its checksum, generates independent secrets,
starts services, and checks the API's expected configuration before printing
success. First startup includes downloading container images and may take
several minutes.

The wizard then offers four optional integrations; enter `skip` to configure
any of them later:

- **Application email (SMTP)**: host, port, TLS mode (`starttls`, `tls`, or
  `none` for an unauthenticated trusted relay), username, password, and sender
  address. It sends invitations and password resets.
- **AI provider**: `openrouter`, `openai`, or `anthropic`, with its API key.
  Anthropic keys do not provide knowledge embeddings.
- **Meeting capture**: `recall` or `vexa`, its API key, and its webhook secret
  (required; Helpin rejects unsigned events). For Vexa it also asks for the API
  URL, which defaults to `https://api.cloud.vexa.ai`; enter your server's
  address for a self-hosted Vexa. The CLI prints the webhook address to
  register. See [Meetings](configuration.md#meetings).
- **Google (Gmail and Calendar)**: the OAuth client ID and client secret. The
  CLI prints the redirect URI to register with Google and leaves
  `GMAIL_OAUTH_REDIRECT_URL` empty so the server derives it from
  `APP_BASE_URL`. See [Google](configuration.md#google-gmail-and-calendar).

Passwords, API keys and secrets are read without echo and are written only to the
private `community/.env` (mode 600), next to the generated secrets, which are
preserved. `helpin configure` offers the same prompts; a blank secret keeps the
stored one.

Open the printed dashboard URL, create your account and workspace, then follow
the [first support conversation](../../community/README.md#start-your-first-conversation).
AI provider connections and application mail remain optional.

### Public server setup

Server mode asks for three distinct DNS hostnames: the dashboard, attachments,
and public help center. The widget shares the dashboard hostname. It then asks
how HTTPS is handled:

- **`builtin`** (default for new servers): the bundle runs Caddy
  (`compose.proxy.yaml`) on ports 80 and 443. Caddy obtains and renews
  certificates automatically once DNS points at the server. The CLI writes
  `community/Caddyfile`, and trusts only Caddy's fixed address on a private
  `edge` network, so there is no proxy address to look up. `--acme-email` sets
  an optional address for certificate expiry notices. Ports 80 and 443 must be
  free on the host.
- **`external`**: you run your own reverse proxy. The CLI asks for its exact
  source IP/CIDR as seen by the ingress container; a host proxy usually appears
  as the Docker bridge gateway, not loopback. Do not guess this value or trust
  all addresses. The CLI writes a host `community/Caddyfile` you can adapt, keeps
  the app's published ports on loopback, and does not install or reload your
  proxy. Installations that already used their own proxy keep `external`, and
  passing `--proxy-cidr` without `--proxy` also selects it.

Point the three DNS names at this server and permit 80/443 at the edge. See the
[public deployment guide](deployment.md) for the network and HTTPS requirements.
Configure the help-center custom domain in Helpin after creating your workspace.

If `172.30.255.0/28` collides with an existing network on the host, change
`EDGE_SUBNET`, `EDGE_IP_RANGE` and `EDGE_PROXY_IP` in `.env` (the proxy address
must be inside the subnet but outside the range), then rerun `helpin configure`
and `helpin restart`.

Run `helpin doctor` after configuring the proxy. A successful local startup is
reported separately from public HTTPS readiness. Doctor checks the public API
with normal certificate validation and verifies that its configuration matches
this installation. It does not replace the outside-origin widget and attachment
journey described in the deployment guide.

### Unattended setup

Use `--yes` with explicit options. Without it, piped or redirected input fails
instead of silently accepting setup choices. For a local installation:

```sh
helpin install --yes --mode local --dir "$HOME/helpin" \
  --port 8085 --help-port 8086 --storage-port 9005
```

For server mode, supply `--domain`, `--storage-domain` and `--help-domain`, plus
`--proxy builtin` (optionally `--acme-email`) or `--proxy external
--proxy-cidr`. Unattended runs change mail, AI, meeting capture and Google
settings only when their flags are given. Secrets are never accepted as command-line values; pass a file or an
environment variable instead:

```sh
HELPIN_SMTP_PASSWORD="$(cat /run/secrets/smtp)" helpin install --yes --mode local \
  --smtp-host smtp.example.com --smtp-username helpin --smtp-from help@example.com \
  --ai-provider openrouter --ai-key-file /run/secrets/openrouter
```

`--smtp-password-file` and `HELPIN_AI_API_KEY` are the other two sources; a
file's first line is used. `--smtp-port` defaults to 587 and `--smtp-tls` to
`starttls`.

Meeting capture and Google use these options:

| Option | Secret source | Behavior |
| --- | --- | --- |
| `--meeting-provider recall\|vexa\|skip` | | Selects the capture provider (`CRM_MEETING_CAPTURE_PROVIDER`) |
| `--meeting-key-file` | or `HELPIN_MEETING_API_KEY` | Provider API key (`RECALL_API_KEY` or `VEXA_API_KEY`) |
| `--meeting-webhook-secret-file` | or `HELPIN_MEETING_WEBHOOK_SECRET` | Webhook signing secret: Recall's `whsec_` secret, or the secret (16+ characters) you register with Vexa |
| `--vexa-url` | | Vexa API URL (`VEXA_BASE_URL`); defaults to `https://api.cloud.vexa.ai` |
| `--google-client-id` | | Google OAuth client ID (`GMAIL_CLIENT_ID`) |
| `--google-client-secret-file` | or `HELPIN_GOOGLE_CLIENT_SECRET` | Google OAuth client secret (`GMAIL_CLIENT_SECRET`) |

A stored key or secret is kept when no new one is supplied. For example:

```sh
HELPIN_MEETING_API_KEY="$(cat /run/secrets/recall-key)" \
HELPIN_MEETING_WEBHOOK_SECRET="$(cat /run/secrets/recall-webhook)" \
helpin configure --yes --meeting-provider recall \
  --google-client-id 1234-abc.apps.googleusercontent.com \
  --google-client-secret-file /run/secrets/google-client-secret
```

Use `--no-start` to download and prepare the configuration before
starting services with `helpin start`. Use `--version` to select another
published Community bundle for a **new** installation.

A previously downloaded bundle is supported:

```sh
helpin install --yes --mode local \
  --bundle /path/to/helpin-community-v0.2.0-rc.2.tar.gz \
  --checksum /path/to/helpin-community-v0.2.0-rc.2.tar.gz.sha256
```

Container images must still be available locally or downloadable. A checksum
verifies bytes against the downloaded checksum file; use official HTTPS release
assets or artifacts from a trusted source.

## Manage the installation

| Command | Behavior |
| --- | --- |
| `helpin` | Interactive action menu; prints help when input is not a terminal |
| `helpin start` | Starts services and waits for readiness |
| `helpin stop` | Removes service containers and networks; preserves named data volumes |
| `helpin restart` | Recreates services to apply configuration, preserving data volumes |
| `helpin status` | Shows containers, image identities, and migration information |
| `helpin logs [service...]` | Follows logs, initially showing the last 150 lines |
| `helpin configure` | Updates local/server URL and port settings, and optionally application mail, the AI provider key, meeting capture, and Google; preserves secrets |
| `helpin doctor` | Checks Docker, Compose configuration, required services, API readiness, HTTPS, secret file permissions, and capabilities |
| `helpin backup` | Stops services, snapshots the bundle and all named volumes, then resumes previously running services |
| `helpin restore` | Verifies a backup and restores the original release/data/keys into a new directory and new volumes |
| `helpin upgrade` | Verifies a compatible target release, creates a recovery backup, applies migrations, and checks readiness |
| `helpin version` | Prints the CLI version |

Every installation command accepts `--dir`. Put options before service names:
`helpin logs --dir /srv/helpin helpin-api agent-runtime-worker`.
Use `helpin install --help` for setup flags. Other optional settings are managed
in `community/.env`; see [configuration](configuration.md). After changing
configuration, run `helpin restart`.

### Capability checks

`helpin doctor` ends with a **Capabilities** section read from the local API
(`GET /api/instance/capabilities`, authenticated with the installation's
`INTERNAL_API_SECRET` over the loopback dashboard port). Each line shows a
status and, when something is missing, the next step:

| Status | Meaning |
| --- | --- |
| `ready` | Configured and confirmed by evidence, such as a successful test or indexed knowledge |
| `needs setup` | Missing configuration, or the last check failed |
| `unable to verify` | Configured, but not yet confirmed; for example no test email has been sent |
| `unavailable` | Not offered by this edition or the enabled modules |

Meeting capture and Google (Gmail and Calendar) appear here too; they report
`ready` only after a provider webhook has arrived or someone has connected a
Google account. Only object storage and background workers are required: doctor fails when one
of them needs setup. Optional integrations never fail doctor. Older releases
without the endpoint are reported as skipped. For workspace members,
`GET /api/workspaces/{id}/capabilities` reports the same checks per workspace.

Repeating `install` on an existing installation preserves it and prints the
management commands. It does not rotate keys, replace the bundle, or upgrade
data. Failed startup leaves configuration available for inspection and retry.
Concurrent modifying commands are excluded by a sibling `.NAME.helpin.lock`
file containing the process ID. After a killed command, verify that process is
no longer running before removing a stale lock. Never delete a live lock.

Back up the data and encryption keys as described in [backups](backups.md).
Never run `docker compose down -v` on data you intend to keep. Replacing the CLI
executable does not upgrade the stack.

## Upgrade an installation

Use an explicit published release tag (replace the example with a real tag):

```sh
helpin upgrade --dir /srv/helpin --version community-v0.2.0 --backup /srv/pre-upgrade-backup
```

Without `--version`, upgrade discovers the newest published Community release,
including prereleases, independently of the CLI's own version. It never skips
an incompatible newest release silently: select a compatible tag explicitly.
Previously downloaded bundles use `--bundle` and `--checksum`, as for install.
The command asks before downtime; use `--yes` for unattended operation.

The target's `release.json` must list the installed tag in `upgrade_from` and
include an HTTPS `upgrade_evidence` record. Releases without this declaration
remain installable but cannot be upgrade targets. Maintainers must verify each
full-stack upgrade/recovery path before declaring it; fixture tests alone do not
establish production compatibility.

Upgrade requires a healthy current stack, a clean Helpin migration ledger, an
unchanged release checksum inventory, and the same volume layout and infrastructure
images. Local edits to managed bundle files or additional files must be reconciled
first. Keep operator settings in `.env`, `apps.json`, and `Caddyfile`; upgrade
preserves those files and merges newly introduced environment defaults without
rotating existing keys. Changes to PostgreSQL, Redis, NATS, Garage, or Temporal
images require a separate migration procedure.

The CLI fetches target images before downtime, creates a consistent backup, then
replaces the bundle and starts the target services. It checks migrations, service
health, and API readiness. A failure stops the target services and prints recovery
instructions using the pre-upgrade backup. Follow [backup and recovery](backups.md)
to restore into a new installation. Recovery is explicit and preserves the failed
installation for inspection; there is no automatic schema downgrade.

## Build and release the CLI

Contributors can build the standard-library-only Go module:

```sh
cd community/cli
go test -race ./...
go build -o /tmp/helpin .
```

The Community CLI workflow tests Linux amd64, Linux arm64, and macOS ARM runners.
Linux jobs also exercise the compiled CLI against an isolated real Compose
fixture, including configuration, restart, stop/start, backup/restore, compatible
upgrade, and recovery after a migration mutates data and fails.
Run that check with `python3 community/cli/acceptance.py` from the repository
root after making `alpine:3.20` available locally. Set `TMPDIR` to a filesystem
with at least 20 GiB free if your default temporary filesystem is smaller.
The fixture exercises the installer; it is not full-application acceptance.
The candidate workflow tests the CLI, cross-compiles Linux/macOS amd64/arm64,
and attaches binaries, individual checksums, and the bootstrap to the candidate.
Packaging records their hashes in `release.json`; promotion re-verifies them
and publishes those exact assets without rebuilding. It refuses a repository
that is not anonymously readable and verifies anonymous asset downloads after
publication. A post-publication access failure fails the workflow without deleting
the release; repair access before announcing it. Container acceptance
continues through the existing native Community release gates.

The canonical bootstrap is `community/install.sh`; its identical website copy
is `website/public/install.sh`, served as `/install.sh` by the existing website
build. Tests reject drift. Publishing a candidate, promoting it, and deploying
the website are separate operations and remain subject to the existing
publication gate. Candidate inputs `upgrade_from` and `upgrade_evidence` record
reviewed full-stack upgrade/recovery paths; leave them empty for install-only
releases. The public repository and container images must be downloadable without
maintainer credentials. No `get.helpin.ai` DNS record is required for this route.
