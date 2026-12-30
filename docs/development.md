# Local development

Run commands from the repository root unless a step says otherwise. Read the
[architecture overview](../ARCHITECTURE.md) for service ownership and code entry points.
For the complete Community stack, including Agent Runtime, use the
[Compose source-build guide](community/development.md#source-builds-and-acceptance).
The steps below are for editing the API and frontend as host processes.

## Prerequisites

- Go 1.26.7, pinned in [`.go-version`](../.go-version).
- Node.js 24.21.0, pinned in [`.node-version`](../.node-version).
- pnpm 10.32.1, pinned in the root `package.json`.
- Docker Engine with Compose V2 for local infrastructure.
- Optional: `just` for task shortcuts and Air for backend hot reload.

Native apps and the Rust event pipeline have additional requirements documented
in their component guides.

## Install and configure

```bash
pnpm install --frozen-lockfile
cp server/.env.example server/.env
```

Configure `server/.env` using the comments in the example file. At minimum, set the
database connection and authentication secrets, and configure the infrastructure
URLs for the services you run. Keep real credentials out of version control.

Generate independent values for `JWT_SECRET`, `WIDGET_SECRET_ENCRYPTION_KEY`,
`WIDGET_OTP_SECRET`, `WEBHOOK_ENCRYPTION_KEY` and `TOTP_ENCRYPTION_KEY`.
Use a fresh `openssl rand -hex 32` for each one. The event pipeline additionally
needs `EVENTS_INTERNAL_API_SECRET` on capture and the API. Keep the encryption
keys stable across restarts. See [upgrading an existing database](community/development.md#upgrading-an-existing-database).

Start the local infrastructure:

```bash
docker compose up -d postgres redis nats temporal
```

See the [infrastructure guide](../docker/README.md) for database and Redis
connection values. Temporal listens on port `7233`. AI execution also requires
[Agent Runtime configuration](agent-runtime-local-setup.md) and
[AI connections and profiles](ai-connections.md).

## Run the application

Start the API:

```bash
cd server
go run ./cmd/api
```

In another terminal, from the repository root, build the shared widget dependency
and start the frontend:

```bash
pnpm --filter @helpin-ai/widget-core build
pnpm --dir frontend dev
```

The frontend normally runs at `http://localhost:5173` and uses the API at
`http://localhost:8080/api`. For a remote browser, set `VITE_API_URL` to an API
address reachable from that browser and configure backend CORS accordingly.

For Temporal-backed features, start the worker in a separate terminal:

```bash
cd server
go run ./cmd/temporal-worker
```

The [justfile](../justfile) provides shortcuts, including `just dev-full` for the
API, frontend, and worker. Its backend shortcut requires Air. These commands
use the default Community build; use `just backend-ee`, `just worker-ee`, and
`just frontend-ee` when intentionally developing the Enterprise edition.

For an Enterprise build, initialize credential protection once per database,
including a fresh install. Stop all writers and older services, back up the
database and its matching keys, then apply and validate schema migrations.
From `server/`, run these commands with the API configuration:

```bash
go run -tags ee ./cmd/api check-credentials
go run -tags ee ./cmd/api protect-credentials
go run -tags ee ./cmd/api check-credentials
```

Stop on any error. The first check runs the conversion under table locks and
rolls it back. The second command commits it. The last check validates the
protected rows. Enterprise startup refuses to serve an uninitialized database.
Use a restored copy for rehearsals. Earlier binaries require the earlier
database and its matching keys.

## Validate changes

Run checks appropriate to the components you changed:

```bash
# Backend (from server/)
go vet ./...
go test ./...
go build ./cmd/api ./cmd/temporal-worker

# Frontend (from the repository root)
pnpm --dir frontend test
pnpm --dir frontend build
```

Some integration tests need configured services. Component test instructions and
[CI](../.github/workflows/ci.yml) describe additional checks, including Enterprise (`-tags ee`) builds.
For documentation-only changes, run:

```bash
python3 scripts/docs/check_names.py
python3 scripts/docs/check_links.py
python3 -m unittest discover -s scripts/docs -p '*_test.py'
git diff --check
```

See the [documentation check guide](../scripts/docs/README.md) for coverage
and the operator packaging check when changing bundled guides.

## Further guides

- [Database migrations](ops/database-migrations.md)
- [Widget architecture and builds](widget-architecture.md)
- [Event pipeline](../events-pipeline/README.md)
- [Mobile support app](../apps/support-mobile/README.md)
