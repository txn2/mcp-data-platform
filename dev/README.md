# ACME Corporation Local Dev Environment

Local development environment for the portal UI, pre-configured with ACME Corporation retail data (national retailer, 1,000 stores, 12 users, 6 personas).

## Quick Start: Full-Stack with Hot-Reload

One command starts everything: Docker services, Go server with hot-reload, and Vite UI dev server.

### Prerequisites

- Docker (for PostgreSQL + SeaweedFS)
- Go 1.23+
- [air](https://github.com/air-verse/air): `go install github.com/air-verse/air@latest`
- psql (optional, for auto-seeding dev data)

### Start

```bash
make dev
```

This starts:

| Service | URL / Port | Notes |
|---------|-----------|-------|
| PostgreSQL | `:5432` | Auto-migrated on startup |
| SeaweedFS (S3) | `:9000` | Portal asset storage |
| Go API server (replica A) | `http://localhost:8080` | Hot-reloads on `.go` file changes via air; the portal's Vite proxy targets it |
| Go API server (replica B) | `http://localhost:8081` | The same configuration and database, its own air process and build output (`build/air-b`), metrics on `:9465` |
| Replica proxy | `http://localhost:8082` | nginx round-robins A and B with no affinity; `make acceptance` connects here |
| Vite UI | `http://localhost:5173/portal/` | Hot module replacement |
| dev-mcp-mock | `:9180` (OAuth) / `:9181` (MCP) | In-process mock — exercises the MCP gateway + OAuth grants |
| mcp-test fixture | `http://localhost:9281/` | `ghcr.io/plexara/mcp-test` — 12-tool deterministic MCP upstream + portal at `/portal/` |
| GraphQL fixture | `http://localhost:9286/graphql` | `graphile/postgraphile` over the `gql_fixture` database (`dev/seed-graphql.sql`) — introspection, Relay connections, mutations |
| CalDAV server | `http://localhost:5232/` | Radicale (`dev/radicale`), account `dana` / `calendar-pw`; the acceptance criterion for REPORT on an api connection makes and removes its own calendar |
| File scanner | `localhost:3310` | clamd (`dev/clamav`) with one signature, the EICAR test file's; `DEV_CLAMD_PORT` moves it |
| IMAP server | `imaps://localhost:9993` | Dovecot (`dev/dovecot`), account `platform` / `app-password`, IMAPS only, certificate in `dev/.tls/dovecot`; the mail source's acceptance criteria make their own folders and append their own mail |
| api-test fixture | `http://localhost:9282` | `ghcr.io/plexara/api-test` — 12 deterministic `/v1/*` paths (17 operations — `/echo` accepts all 6 HTTP methods) + OpenAPI at `/openapi.yaml` + portal at `/portal/` |
| OpenTelemetry Collector | `:4317` (OTLP/gRPC) | Receives every trace both replicas export (tracing on at sampler 1.0), their metrics (`OTEL_METRICS_EXPORTER=both`, every two seconds) and their log records (`OTEL_LOGS_EXPORTER=otlp`), and writes each to `dev/.otel/{traces,metrics,logs}.jsonl` (`dev/otel-collector.yml`); the acceptance suite reads them back from there (#1892, #1893, #1894). The stack names its deployment `acme-dev` in environment `dev`, and records each replica's stderr path (`DEV_AIR_LOG`, `DEV_AIR_B_LOG`) in `dev/.dev-ports.env` |

On first run, seed data (~5K audit events, 8 knowledge insights) is automatically loaded.

**API Key**: `acme-dev-key-2024` (`admin@example.com`, the `admin` persona)

Six more keys authenticate as somebody other than an administrator, which is
what an owner-authority check has to be executed by. Each is a person's own key,
made by `dev/seed.sql`; a key of `dev/platform.yaml` always acts as itself:

| Key | Address | Persona |
|---|---|---|
| `acme-analyst-key` | `rachel.thompson@example.com` | `inventory-analyst` |
| `acme-engineer-key` | `marcus.johnson@example.com` | `data-engineer` |
| `acme-director-key` | `david.park@example.com` | `regional-director` |
| `acme-reporter-key` | `priya.nair@example.com` | `report-viewer` |
| `acme-owner-key` | `asset.owner@example.com` | `collaborator` |
| `acme-peer-key` | `asset.peer@example.com` | `collaborator` |

The last two are a pair of ordinary people who reach the whole tool surface and
hold no administrator role: one owns their own scripts, assets and resources,
and the other is somebody else. The acceptance suite uses them wherever a
criterion is about who may reach what.

### Managed scripts

The seed creates three scripts so the Scripts pages have something to be about,
and it puts two of them under `analyst@example.com` — who is not an
administrator — because that is the caller the owner-side controls are for:

| Script | Owner | State |
|---|---|---|
| `daily-sales-report` | analyst@example.com | Global, running weekday mornings with a `${fire_date}` binding, four runs of history |
| `dormant-accounts` | analyst@example.com | Personal, on demand — no schedule set |
| `warehouse-freshness` | admin@example.com | Global, cadence paused with two missed fires |

Sign in as `analyst@example.com` / `analyst-password` to set, re-time, pause,
and resume a cadence as the owner rather than as an administrator; the same
account sees `warehouse-freshness` as a script it may read but not change.

### MCP gateway dev fixture

`make dev` automatically launches `cmd/dev-mcp-mock` and registers a
gateway connection named **`dev-mock`** through the admin API. This is
how the MCP gateway feature ships ready-to-explore in dev:

- The mock serves a tiny MCP at `http://localhost:9181/mcp` with three
  tools: `echo`, `add`, `now`.
- It also serves an OAuth 2.1 provider at `http://localhost:9180`
  (authorization_code + PKCE, refresh_token, and client_credentials
  grants). The default access-token TTL is 1 hour; set
  `ACCESS_TTL_SECONDS=10` in your `.env` to exercise refresh quickly.
- The pre-registered `dev-mock` connection appears in the admin portal's
  Connections page under kind `mcp` and surfaces three proxied tools:
  `dev-mock__echo`, `dev-mock__add`, `dev-mock__now`.

Switching the `dev-mock` connection to OAuth in the portal lets you
walk the full PKCE flow against the in-process mock — no external
provider needed. See [Gateway Toolkit](../docs/server/gateway.md) for
the connection-config reference and OAuth grant types.

### mcp-test and api-test fixtures

In addition to the in-process `dev-mcp-mock`, `make dev` brings up two
prebuilt fixture containers and registers them as platform connections:

- **`mcp-test-fixture`** (kind `mcp`) — `ghcr.io/plexara/mcp-test` on
  `http://localhost:9281/`. A 12-tool deterministic MCP server across
  four groups (`identity`, `data`, `failure`, `streaming`) for
  exercising the MCP gateway against a realistic upstream. Its own
  portal at `http://localhost:9281/portal/` shows every call the
  platform made (full request/response payloads + headers).
- **`api-test-fixture`** (kind `api`) — `ghcr.io/plexara/api-test` on
  `http://localhost:9282`. Nine deterministic HTTP paths under `/v1`
  (`/whoami`, `/headers`, `/fixed/{key}`, `/sized?bytes=N`, `/lorem`,
  `/status/{code}`, `/slow?ms=N`, `/flaky`, `/echo`, `/pagination/*`) — 17 operations
  total because `/v1/echo` accepts all six HTTP methods (GET, POST,
  PUT, PATCH, DELETE, HEAD). Exercises the apigateway tools
  (`api_invoke_endpoint`, `api_discover`, `api_export`). The
  fixture publishes an OpenAPI 3.1 spec at `/openapi.yaml`;
  `dev/start.sh` fetches it at registration time and inlines it into
  the connection config, so `api_discover` returns the full
  catalog. Portal at `http://localhost:9282/portal/`.

Both fixtures use the shared `acme-dev-postgres` instance (databases
`mcp_test` and `apitest`, created on first volume init via
`dev/fixtures/postgres-init.sql`). Fixture configs live under
`dev/fixtures/`.

Both fixtures run in anonymous mode at the HTTP level; the platform
authenticates outbound with `X-API-Key`. Their own portals therefore
require no login — open them directly.

Press **Ctrl-C** to stop all services.

### The api-test fixture behind TLS

`acme-dev-api-test-tls` (nginx, host port 9284) terminates TLS in front of the
api-test fixture with a self-signed certificate `dev/start.sh` generates into
`dev/.tls` (gitignored). The `api-test-fixture-tls` connection reaches the
fixture at `https://localhost:9284` and trusts that certificate through
`tls_ca_bundle_pem`, while the fixture itself sees plain HTTP and writes
`http://` into its `Link` and `@odata.nextLink` values. That is the shape a
deployment behind a TLS-terminating proxy has, and the acceptance suite walks
it (#1543); nothing else in the stack uses this connection.

### The GraphQL fixture

`acme-dev-graphql` (PostGraphile, host port 9286) publishes the `gqlfixture`
schema of the `gql_fixture` database as GraphQL at
`http://localhost:9286/graphql`. `dev/start.sh` creates the database and
applies `dev/seed-graphql.sql` before the service starts, and the seed drops
and rebuilds the schema, so the fixture is the same on every `make dev`. It
holds what the graphql connection kind's acceptance criteria need from a real
server: a namespace (`appConfig`, three levels deep), a lookup whose resolver
refuses a malformed code inside an HTTP 200 (`findDataset`), a Relay
connection over 250 rows (`allDatasets`) and the default mutations. The
criteria register their own connections against it; set
`GRAPHQL_FIXTURE_URL` to point them elsewhere.

### Two replicas behind a proxy

`make dev` runs two platform processes over one database, and
`acme-dev-platform-lb` (nginx, `dev/lb/platform-lb.conf.template`)
round-robins them with no session affinity, so a request and the next one are
served by different processes. A defect that exists only between replicas,
such as state one process keeps in memory and the other never sees, shows up
here before a deployment running two pods finds it (#1708). Sessions are kept
in the database (`sessions.store: database` in `dev/platform.yaml`) so an MCP
session continues across the alternation.

Every response names the process that served it in `X-Platform-Instance`
(hostname and listen port):

```bash
for i in 1 2 3 4; do curl -s -o /dev/null -D - http://localhost:8082/healthz | grep -i x-platform-instance; done
```

The proxy also replaces the body of an origin 502 or 504 with
`error code: <status>`, as the CDN in front of a deployment does. `make
acceptance` connects to the proxy; set `MCP_BASE_URL` to target one process.

The second replica's ports move with the API port when `dev/start.sh`
relocates the stack, and the resolved values are written to
`dev/.dev-ports.env` (`DEV_API_PORT_B`, `DEV_PROXY_PORT`). `DEV_REPLICAS=1 make
dev` runs one process and no proxy, for a machine that cannot afford two;
criteria about two replicas then fail rather than pass against one.

### Trino and registered tables

The stack runs a Trino (`acme-dev-trino`, host port 9283) with two catalogs
from `dev/trino/catalog`: `memory`, for ad hoc queries, and `scratch`, a Hive
catalog over the dev SeaweedFS whose file metastore lives in the `dev-scratch`
bucket. `dev/start.sh` waits for it and then sets every `TRINO_*` value
`dev/platform.yaml` reads (`TRINO_ENABLED=true`, `TRINO_HOST=localhost`,
`TRINO_PORT=9283`, `TRINO_USER=dev`, an empty password, `TRINO_SSL=false`), so
the `acme-scratch` connection carries a working scratch target and
`manage_table` / Scratch Tables register tables over uploaded files against
this stack. The `acme` and `acme-staging` connections point at the same Trino
but name catalogs it does not have (`warehouse`, `staging`), so a query on
them fails. The stack's Trino is the default even when `.env` or the shell
sets `TRINO_HOST`; `DEV_TRINO=external make dev` keeps your own `TRINO_*`
values instead, and the start-up says which it did. The acceptance suite's
registered-table tests (`make acceptance`) need the stack's Trino.

The stack's Trino runs file-based access control (`dev/trino/rules.json`), the
rules [Scratch Catalog](../docs/server/scratch-catalog.md#access-control)
publishes for a deployment, so the published file runs on a real coordinator.
`dev` (the stack's own user), `trino` and `admin` are unrestricted. `mcp-scratch`
and `mcp-server` are the documented scratch and read identities, and
`mcp-scratch-no-procedures` holds the scratch catalogs without the procedures
rule, which is what the connection test and the webhook source pre-check name
(#1888). Rules are re-read every 30 seconds; a catalog change needs the
container restarted.

### Stop and Clean Up

```bash
make dev-stop    # Stop services, KEEP the data (use this to free the ports)
make dev-down    # Stop services and DELETE the volumes (wipes DB, blobs, thumbnails)
```

`dev-down` removes the Postgres / SeaweedFS volumes AND kills the host
processes `dev/start.sh` spawned (air, the platform binary, vite,
esbuild, dev-mcp-mock). Use this if a previous `make dev` left ports
held by orphaned children.

## MSW Mode (No Backend)

The fastest way to see the portal UI with realistic data. No Docker, no database, no Go server.

```bash
make frontend-mock
```

Open <http://localhost:5173/portal/> — you'll see the portal with:

- 12 ACME users across 6 personas
- tools across 4 connections (2 Trino, 2 S3)
- 200 audit events with business-hours weighting and realistic parameters
- Deterministic data (seeded PRNG) — same screenshots every time

## Advanced: Individual Services

For running components individually (e.g., only Docker, only Vite):

```bash
# Docker services only
make dev-up

# Go server only (requires Docker services running)
go run ./cmd/mcp-data-platform --config dev/platform.yaml

# Vite UI only (requires Go server running)
make frontend-dev

# Seed data manually
psql -h localhost -U platform -d mcp_platform -f dev/seed.sql

# Seed the catalog manually
psql -h localhost -U platform -d mcp_platform -f dev/seed-catalog.sql
```

## The Catalog Seed

The platform's own catalog is the semantic layer, in the same PostgreSQL as
everything else, so `make dev` needs nothing beyond its Docker services to
curate, search and enrich against it.

The seeded knowledge pages cite catalog datasets by reference
(`mcp:dataset:(trino,acme,iceberg.retail.daily_sales)` and eight others). The
dev Trino does not hold those tables, so a catalog scan would never find them;
`dev/seed-catalog.sql` writes them into the catalog, with their columns,
descriptions, tags, owners and properties, during `make dev`. Without it the
catalog half of every page, and every catalog node in the knowledge graph,
points at an entity the catalog does not have. A scan of `acme` marks the
seeded datasets removed, since the connection does not see them; their
curation stays readable.

The two files are kept in step by `TestDevSeedCatalogCitationsAreSeeded`: adding
a dataset citation to `dev/seed.sql` without a matching row in
`dev/seed-catalog.sql` fails the build.

Trino's `TRINO_READ_ONLY` defaults to `true`, since a write there is a change to
warehouse data rather than to metadata. Set it to `false` to exercise the write
paths.

## Mock Conformance

Verify that MSW mock data matches the Go API Swagger spec:

```bash
make mock-check
```

This generates TypeScript types from the Swagger spec and runs conformance tests against the mock data.

## ACME Data Model

### Users

| User | Role | Persona |
|------|------|---------|
| sarah.chen@example.com | VP Data Analytics | admin |
| marcus.johnson@example.com | Senior Data Engineer | data-engineer |
| rachel.thompson@example.com | Inventory Analyst | inventory-analyst |
| david.park@example.com | Regional Director (West) | regional-director |
| jennifer.martinez@example.com | Finance Executive | finance-executive |
| kevin.wilson@example.com | Store Operations Mgr | store-manager |
| amanda.lee@example.com | Data Engineer | data-engineer |
| carlos.rodriguez@example.com | Regional Director (SE) | regional-director |
| emily.watson@example.com | Sales Analyst | inventory-analyst |
| brian.taylor@example.com | CFO | finance-executive |
| lisa.chang@example.com | ML Engineer | data-engineer |
| mike.davis@example.com | Flagship Store Mgr | store-manager |

### Connections

| Connection | Type | Description |
|-----------|------|-------------|
| acme-warehouse | Trino | Production data warehouse |
| acme-staging | Trino | Staging environment |
| acme-data-lake | S3 | Raw data lake |
| acme-reports | S3 | Generated reports |

### Personas

| Persona | Access Level |
|---------|-------------|
| admin | Full access to all tools |
| data-engineer | All Trino, catalog and S3 tools (no deletes) |
| inventory-analyst | Query + describe + search + list |
| regional-director | Query + describe + search + reports |
| finance-executive | Catalog search + reports only |
| store-manager | Query + describe + search + reports |
