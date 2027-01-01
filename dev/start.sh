#!/usr/bin/env bash
set -euo pipefail

# Load .env file if present (credentials for remote backends).
if [ -f .env ]; then
  set -a
  source .env
  set +a
fi

# The key the platform encrypts stored secrets and a form's sensitive fields
# with. Without one the platform stores them in plain text and refuses a form
# with a sensitive field, so a checkout with no .env (every CI runner) ran a
# different stack from one that has it (#2336). A key from .env or the shell
# wins; this one is for the dev stack only.
export ENCRYPTION_KEY="${ENCRYPTION_KEY:-58ebbd3d1ca6c9b7a855e755fffb25ab3d2c0c644ec629e796a91283ea53e891}"

# Use the host's native platform for the local dev stack. A developer who
# exports DOCKER_DEFAULT_PLATFORM=linux/amd64 (to build cluster images) would
# otherwise force the amd64 variant of multi-arch images like
# pgvector/pgvector:pg16, which fails on an arm64 host whose cached image is
# arm64 ("platform does not match"). Clearing it lets Docker pick native, so
# this works on both arm64 and amd64 machines. Set after .env so neither the
# inherited shell value nor .env can re-force a platform.
export DOCKER_DEFAULT_PLATFORM=""

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m' # No Color

# PIDs to clean up on exit
PIDS=()
cleanup() {
  echo ""
  echo -e "${YELLOW}Shutting down...${NC}"
  for pid in "${PIDS[@]+"${PIDS[@]}"}"; do
    kill "$pid" 2>/dev/null || true
  done
  docker compose -f dev/docker-compose.yml stop 2>/dev/null || true
  wait 2>/dev/null || true
  echo -e "${GREEN}Done.${NC}"
}
trap cleanup EXIT INT TERM

fail() {
  echo -e "${RED}FAIL: $1${NC}" >&2
  # What the containers did during this start (#3134): a container that
  # stopped names itself, its signal and its exit code here.
  if [ -s "${DEV_EVENTS_LOG:-}" ]; then
    echo "The container events of this start ($DEV_EVENTS_LOG), last 40:" >&2
    tail -n 40 "$DEV_EVENTS_LOG" >&2
  fi
  exit 1
}

ok() {
  echo -e "  ${GREEN}✓${NC} $1"
}

info() {
  echo -e "  ${CYAN}…${NC} $1"
}

# port_conflict_msg prints a precise, actionable message identifying what holds
# $port. The old advice ("Run 'make dev-down'") is wrong and destructive when a
# NON-dev container (e.g. a leftover e2e stack) squats the port: dev-down wipes
# the dev volumes yet never frees a port it does not own. So name the actual
# holder and suggest the surgical command instead. Docker Desktop publishes
# container ports via com.docker.backend, so the host lsof PID is rarely useful;
# resolve the owning container first, then fall back to a genuine host process.
port_conflict_msg() {
  local port="$1"
  local container pid comm
  container=$(docker ps --filter "publish=$port" --format '{{.Names}}' 2>/dev/null | head -1)
  if [ -n "$container" ]; then
    case "$container" in
      acme-dev-*)
        echo "Port $port is held by dev container '$container'. Run 'make dev-stop' (keeps your data) or free just this port with: docker stop $container"
        ;;
      *)
        echo "Port $port is held by NON-dev container '$container' -- neither 'make dev-stop' nor 'make dev-down' will free it. Stop it with: docker stop $container"
        ;;
    esac
    return
  fi
  pid=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN -t 2>/dev/null | head -1)
  if [ -n "$pid" ]; then
    comm=$(ps -p "$pid" -o comm= 2>/dev/null | xargs)
    echo "Port $port is held by host process '${comm:-unknown}' (PID $pid). Stop it with: kill $pid"
    return
  fi
  echo "Port $port is already in use and lsof cannot name the holder: it reports only listeners owned by you, so this one is another user's (Docker Desktop binds its lo0 aliases, 127.1.27.x, as root). Find it with: netstat -an | grep -w $port"
}

# ─── Pre-flight checks ──────────────────────────────────────────────

echo -e "${BOLD}Pre-flight checks${NC}"

# Docker
docker info > /dev/null 2>&1 || fail "Docker is not running. Start Docker Desktop and try again."
ok "Docker is running"

# Required tools
which air > /dev/null 2>&1 || fail "air not found. Install: go install github.com/air-verse/air@latest"
ok "air installed"

# python3 is used to build connection-registration JSON bodies safely
# (no shell interpolation of model-supplied secrets / spec text).
which python3 > /dev/null 2>&1 || fail "python3 not found. Required for fixture connection registration."
ok "python3 available"

# Node modules
if [ ! -d ui/node_modules ]; then
  info "Installing UI dependencies..."
  (cd ui && npm ci --silent)
fi
ok "UI dependencies ready"

# ─── Auto-relocate the conflicting host ports ───────────────────────
#
# The four infrastructure ports below are the ones that commonly collide
# with OTHER stacks a developer runs alongside `make dev` — a leftover e2e
# Postgres/SeaweedFS on 5432/9000, another service on 8080, a native
# Ollama on 11434. Those neighbours bind 0.0.0.0, so a specific-IP bind on
# the same port number cannot dodge them: the only reliable fix is to move
# to different port NUMBERS. When any of the four is busy we shift all four
# together by a uniform offset to the first free window, and thread the
# resolved ports through docker-compose, platform.yaml, the fixtures, Vite,
# and every curl below via the exported DEV_*_PORT vars.
#
# Keycloak (9090), Vite (5173), Prometheus (9091), the metrics endpoint
# (9464), and the mock/fixtures (9180/9181/9281/9282) are deliberately NOT
# relocated: they are rarely contended, and their ports are baked into the
# Keycloak realm's OIDC redirect URIs and the Prometheus scrape target.
# Moving the API port stays invisible to OIDC because the browser always
# reaches the server through Vite's proxy on :5173.

# probe_bind reports whether ADDR:PORT can be bound right now. It is a real
# bind rather than an lsof lookup because lsof reports only listeners owned by
# the CURRENT USER: a root-owned one -- Docker Desktop binds services on the lo0
# aliases it adds, 127.1.27.x -- read as free, nothing relocated, and the stack
# discovered the truth sixty seconds later when the platform died with "address
# already in use". It sets SO_REUSEADDR because every listener the stack starts
# does (Go's net.Listen, Docker Desktop's port forwarder, Vite), and the probe
# must fail exactly where the real bind does: without it a port whose only
# sockets are in TIME_WAIT after `make dev-stop` reads as busy for about thirty
# seconds, and a specific-address holder reads as taking the wildcard (#1841).
# python3 is a hard prerequisite checked above.
probe_bind() {
  python3 - "$1" "$2" > /dev/null 2>&1 <<'PROBE'
import socket
import sys

sock = socket.socket()
sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
try:
    sock.bind((sys.argv[1], int(sys.argv[2])))
finally:
    sock.close()
PROBE
}

# port_free asks it for a port the stack takes on the loopback, which is all of
# them but one: docker-compose publishes every container port as
# 127.0.0.1:PORT, and Vite and the fixtures are reached there too.
port_free() { probe_bind 127.0.0.1 "$1"; }

# http_status prints the HTTP status a URL answers with, or 000 when nothing
# answers within five seconds. curl already writes 000 for a request that got
# no answer; a fallback after it (`|| echo "000"`) made that 000000, which a
# wait for "anything but 000" took as an answer (#2264).
http_status() {
  curl -s --max-time 5 -o /dev/null -w "%{http_code}" "$@" 2>/dev/null || true
}

# wait_ready, bounded and report_unready: one wait for every service, one
# bound (DEV_WAIT_TIMEOUT), and what a wait that gave up knows (#2857).
# shellcheck source=dev/lib/wait.sh
. dev/lib/wait.sh

# The probes the waits below run, one attempt each.
probe_postgres() { docker exec -e PGPASSWORD=platform_secret "$PG_CONTAINER" psql -h 127.0.0.1 -U platform -d mcp_platform -tAc 'SELECT 1'; }
probe_answers() { [ "$(http_status "$@")" != "000" ]; }
probe_trino() { curl -sf --max-time 5 http://localhost:9283/v1/info 2> /dev/null | grep -q '"starting":false'; }
probe_ok() { curl -sf --max-time 5 "$@"; }
probe_graphql() { curl -sf --max-time 5 -H 'Content-Type: application/json' -d '{"query":"{ __typename }"}' "http://localhost:9286/graphql"; }
probe_radicale() { [ "$(curl -s --max-time 5 -o /dev/null -w '%{http_code}' -X PROPFIND "http://localhost:${DEV_RADICALE_PORT:-5232}/")" = "401" ]; }
probe_dovecot() { printf 'a LOGOUT\r\n' | openssl s_client -quiet -connect "127.0.0.1:${DEV_IMAPS_PORT:-9993}" 2> /dev/null | grep -q 'Dovecot ready'; }
probe_clamd() {
  local answer=""
  {
    exec 3<> "/dev/tcp/127.0.0.1/${DEV_CLAMD_PORT:-3310}" || return 1
    printf 'zPING\0' >&3
    IFS= read -r -t 5 -n 4 answer <&3
    exec 3>&-
  } 2> /dev/null
  [ "$answer" = "PONG" ]
}
probe_target_pg() { docker exec acme-dev-postgres-target pg_isready -h 127.0.0.1 -U orders_app -d orders; }

# pull_images pulls the compose images a machine lacks, retrying a failed
# pull. A registry answering one request 503 used to stop the stack inside
# `docker compose up`,
# which failed a whole nightly group before any criterion ran (#2278). Five
# attempts, each waiting DEV_PULL_RETRY_DELAY seconds (default 10) longer than
# the last.
pull_images() {
  local attempt out status delay="${DEV_PULL_RETRY_DELAY:-10}"
  for attempt in 1 2 3 4 5; do
    # docker's own status, not the indenting sed's: a pipe would report sed's.
    status=0
    out=$(docker compose -f dev/docker-compose.yml pull --quiet --policy missing 2>&1) || status=$?
    [ -n "$out" ] && printf '%s\n' "$out" | sed 's/^/  /'
    [ "$status" = 0 ] && return 0
    [ "$attempt" = 5 ] && break
    echo "  pulling the images failed (attempt $attempt of 5); trying again in $((attempt * delay))s"
    sleep $((attempt * delay))
  done
  return 1
}

# store_key_readable lets the managed-resource store read its private key.
# openssl writes the key mode 600 for the user who ran it, and the SeaweedFS
# image drops to its own user (uid 1000) before starting weed, so on Linux
# the HTTPS listener cannot load a 600 key and never answers; macOS hides
# this, because Docker Desktop's file sharing does not enforce the mode
# (#2264). It is a self-signed key for a loopback-only dev store. Applied on
# every start, so a key an earlier run left at 600 is corrected too.
store_key_readable() {
  chmod 644 "$1"
}

# api_port_free asks it for the API port, which the Go server takes on the
# WILDCARD (dev/platform.yaml server.address ":${DEV_API_PORT}"). The two
# probes answer different questions: a holder on 0.0.0.0:8080 takes :8080 away
# from the platform while a SO_REUSEADDR bind of 127.0.0.1:8080 still succeeds,
# and a holder on 127.0.0.1:8080 is refused by the first probe alone. A holder
# on another loopback address (127.1.27.1:8080) takes neither, as the Go
# server's own bind agrees. Holding every port to the wildcard bar would
# relocate -- or hard-fail on a fixed port like Keycloak's 9090 -- over a
# holder that port's listener never collides with.
api_port_free() { probe_bind 127.0.0.1 "$1" && probe_bind "" "$1"; }

# DEV_REPLICAS is how many platform processes the stack runs: 2 by default, 1
# for a machine that cannot afford the second. Two replicas share one
# database, the second listens on the API port + 1, and nginx round-robins them
# on the API port + 2 (#1708), which is where `make acceptance` connects. A
# defect that exists only between two replicas -- state one process holds in
# memory -- has no other local lane that can see it.
DEV_REPLICAS="${DEV_REPLICAS:-2}"
case "$DEV_REPLICAS" in
  1|2) ;;
  *) fail "DEV_REPLICAS must be 1 or 2, not '$DEV_REPLICAS'" ;;
esac

# reloc_free routes one relocatable port at one offset to the right probe. The
# API port carries the second replica's port and the proxy's with it, so the
# three move as one block. The other relocatable ports are published by Docker
# on 127.0.0.1, and Docker refuses that publish while another container holds
# the port on the wildcard (`make e2e-up`'s Postgres and SeaweedFS take
# *:5432 and *:9000) although the kernel would grant the loopback bind, so a
# wildcard holder counts as busy for them too.
reloc_free() {
  if [ "$1" != 8080 ]; then
    port_free "$(( $1 + $2 ))" && probe_bind "" "$(( $1 + $2 ))"
    return
  fi
  api_port_free "$(( $1 + $2 ))" || return 1
  if [ "$DEV_REPLICAS" = 2 ]; then
    api_port_free "$(( $1 + $2 + 1 ))" && port_free "$(( $1 + $2 + 2 ))"
  fi
}

RELOC_BASE=(5432 8080 9000 11434 4317)   # pg, api, s3, ollama, otlp
DEV_OFFSET=0
NEED_SHIFT=0
for p in "${RELOC_BASE[@]}"; do reloc_free "$p" 0 || NEED_SHIFT=1; done
if [ "$NEED_SHIFT" = 1 ]; then
  for off in 20000 30000 40000 50000; do
    all_free=1
    for p in "${RELOC_BASE[@]}"; do reloc_free "$p" "$off" || { all_free=0; break; }; done
    if [ "$all_free" = 1 ]; then DEV_OFFSET=$off; break; fi
  done
  if [ "$DEV_OFFSET" = 0 ]; then
    fail "Could not find a free port window for the dev stack (tried offsets 20000-50000). Stop a conflicting stack or free ports 5432/8080/9000/11434/4317."
  fi
fi
export DEV_PG_PORT=$((5432 + DEV_OFFSET))
# The postgres connection kind's target database (#2400), beside the
# platform's own in the same window.
export DEV_PG_TARGET_PORT=$((5442 + DEV_OFFSET))
export DEV_API_PORT=$((8080 + DEV_OFFSET))
# The address both replicas advertise (portal.public_base_url in
# dev/platform.yaml). It stays replica A's port: the second replica is started
# with DEV_API_PORT set to its own listen port.
export DEV_PUBLIC_API_PORT=$DEV_API_PORT
DEV_API_PORT_B=""
DEV_PROXY_PORT=""
if [ "$DEV_REPLICAS" = 2 ]; then
  export DEV_API_PORT_B=$((DEV_API_PORT + 1))
  export DEV_PROXY_PORT=$((DEV_API_PORT + 2))
  # Every docker compose command below, the exit trap's included, then covers
  # the proxy service (dev/docker-compose.yml, profile `replicas`).
  export COMPOSE_PROFILES=replicas
fi
# DEV_EMBEDDING_PROVIDER is the embedder the platform runs with (#2637): noop
# by default, so the stack ranks lexically and starts no index queue; ollama
# starts the CPU-only Ollama container (profile `embeddings`), pulls the model
# and embeds. The `embeddings` acceptance environment sets it.
export DEV_EMBEDDING_PROVIDER="${DEV_EMBEDDING_PROVIDER:-noop}"
case "$DEV_EMBEDDING_PROVIDER" in
  noop) ;;
  ollama) export COMPOSE_PROFILES="${COMPOSE_PROFILES:+$COMPOSE_PROFILES,}embeddings" ;;
  *) fail "DEV_EMBEDDING_PROVIDER must be noop or ollama, not '$DEV_EMBEDDING_PROVIDER'" ;;
esac
export DEV_S3_PORT=$((9000 + DEV_OFFSET))
# The managed-resource store's TLS port moves with the S3 window rather than being relocated on its
# own, so the two object stores stay in one addressable block.
export DEV_S3_TLS_PORT=$((9443 + DEV_OFFSET))
export DEV_OLLAMA_PORT=$((11434 + DEV_OFFSET))
# SeaweedFS's master and its volume server, published so the platform reads the
# cluster's disks for the Storage page (#2148). The master lists the volume
# server at its container address, which the host cannot reach, so the dev
# settings name the published volume port directly.
export DEV_SEAWEEDFS_MASTER_PORT=$((9333 + DEV_OFFSET))
export DEV_SEAWEEDFS_VOLUME_PORT=$((9380 + DEV_OFFSET))
# The dev OpenTelemetry collector's OTLP/gRPC port (dev/otel-collector.yml),
# and the directory it writes what it received to, where the acceptance suite
# reads spans back (#1892). The directory is created writable by anyone
# because the collector image runs as its own user and the bind mount keeps
# the host's ownership on a Linux engine.
export DEV_OTLP_PORT=$((4317 + DEV_OFFSET))
export DEV_OTEL_DIR="$PWD/dev/.otel"
# The tile a query's rows are shown in (#3540), from the checkout.
export DEV_QUERY_TILE=true DEV_APPS_DIR="$PWD/apps"
mkdir -p "$DEV_OTEL_DIR" && chmod a+rwx "$DEV_OTEL_DIR"
# Where the platform's TMPDIR points, which is nowhere: dev/.air.toml starts
# the binary with this value so the dev stack runs under the published image's
# condition (FROM scratch, no /tmp). Recorded here so the acceptance suite can
# state the condition rather than assume it.
export DEV_PLATFORM_TMPDIR="/nonexistent/mcp-data-platform-has-no-temp-directory"
# Where each replica's stderr goes (air's output). Recorded so the acceptance
# suite can read a log line back and compare its trace_id with the exported
# span's (#1894).
export DEV_AIR_LOG="/tmp/mcp-dev-air.log"
export DEV_AIR_B_LOG="/tmp/mcp-dev-air-b.log"
# Persist the resolved ports so `make dev-info` (a separate process that does
# not inherit these exports) reprints the correct, possibly-relocated URLs.
# ENCRYPTION_KEY is recorded so the replicas the acceptance suite starts, and
# its criteria that read sealed values, use the key this stack was started
# with. Gitignored; overwritten each run.
cat > dev/.dev-ports.env <<EOF
DEV_OFFSET=$DEV_OFFSET
DEV_PG_PORT=$DEV_PG_PORT
DEV_PG_TARGET_PORT=$DEV_PG_TARGET_PORT
DEV_API_PORT=$DEV_API_PORT
DEV_S3_PORT=$DEV_S3_PORT
DEV_S3_TLS_PORT=$DEV_S3_TLS_PORT
DEV_OLLAMA_PORT=$DEV_OLLAMA_PORT
DEV_SEAWEEDFS_MASTER_PORT=$DEV_SEAWEEDFS_MASTER_PORT
DEV_SEAWEEDFS_VOLUME_PORT=$DEV_SEAWEEDFS_VOLUME_PORT
DEV_OTLP_PORT=$DEV_OTLP_PORT
DEV_OTEL_DIR=$DEV_OTEL_DIR
DEV_PLATFORM_TMPDIR=$DEV_PLATFORM_TMPDIR
DEV_REPLICAS=$DEV_REPLICAS
DEV_EMBEDDING_PROVIDER=$DEV_EMBEDDING_PROVIDER
DEV_API_PORT_B=$DEV_API_PORT_B
DEV_PROXY_PORT=$DEV_PROXY_PORT
DEV_AIR_LOG=$DEV_AIR_LOG
DEV_AIR_B_LOG=$DEV_AIR_B_LOG
ENCRYPTION_KEY=$ENCRYPTION_KEY
EOF
if [ "$DEV_OFFSET" != 0 ]; then
  info "Default ports busy — relocated the dev stack by +$DEV_OFFSET (pg:$DEV_PG_PORT api:$DEV_API_PORT s3:$DEV_S3_PORT ollama:$DEV_OLLAMA_PORT)"
fi

# Port checks. The four relocatable ports use their resolved values; the
# fixed ports (5173 vite, 9090 keycloak, 9091 prometheus, 9180/9181 mock,
# 9281/9282 fixtures, 9464 metrics) still fail loudly if contended. Two
# replicas add the second API port, the proxy port and the second replica's
# metrics port, 9465.
REPLICA_PORTS=()
if [ "$DEV_REPLICAS" = 2 ]; then
  REPLICA_PORTS=("$DEV_API_PORT_B" "$DEV_PROXY_PORT" 9465)
fi
for port in "$DEV_PG_PORT" "$DEV_PG_TARGET_PORT" "$DEV_API_PORT" 5173 "$DEV_S3_PORT" "$DEV_S3_TLS_PORT" "$DEV_SEAWEEDFS_MASTER_PORT" "$DEV_SEAWEEDFS_VOLUME_PORT" 9090 9091 9180 9181 9281 9282 9283 9284 9285 9286 9287 9464 "$DEV_OLLAMA_PORT" "${REPLICA_PORTS[@]+"${REPLICA_PORTS[@]}"}"; do
  if [ "$port" = "$DEV_API_PORT" ] || [ "$port" = "$DEV_API_PORT_B" ]; then
    api_port_free "$port" && continue
  else
    port_free "$port" && continue
  fi
  fail "$(port_conflict_msg "$port")"
done
ok "Dev ports free (pg:$DEV_PG_PORT api:$DEV_API_PORT vite:5173 s3:$DEV_S3_PORT ollama:$DEV_OLLAMA_PORT + keycloak/prometheus/fixtures)"

echo ""

# ─── TLS material for the api-test terminator ───────────────────────
# A self-signed certificate for localhost, generated once and kept under
# dev/.tls (gitignored). nginx serves it on :9284 in front of the api-test
# fixture, and the api-test-fixture-tls connection trusts it through
# tls_ca_bundle_pem, so the platform reaches the fixture over https:// while
# the fixture itself sees http:// and writes that into its links (#1543).
if [ ! -s dev/.tls/api-test.crt ] || [ ! -s dev/.tls/api-test.key ]; then
  mkdir -p dev/.tls
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=localhost" \
    -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" -addext "basicConstraints=critical,CA:TRUE" \
    -keyout dev/.tls/api-test.key -out dev/.tls/api-test.crt > /dev/null 2>&1 || fail "openssl could not generate the api-test TLS certificate"
  ok "api-test TLS certificate generated (dev/.tls)"
else
  ok "api-test TLS certificate present (dev/.tls)"
fi

# ─── Start Docker services ──────────────────────────────────────────

echo -e "${BOLD}Starting Docker services${NC}"
# Record every container event of the project from here until the stack is
# ready (#3134): SeaweedFS once stopped mid-start on a CI shard with nothing
# in its own log saying why, and an event names the container, the signal
# (kill) and the exit code (die). release-acceptance.sh points this into the
# uploaded artifact.
DEV_EVENTS_LOG="${DEV_EVENTS_LOG:-build/dev/docker-events.log}"
mkdir -p "$(dirname "$DEV_EVENTS_LOG")"
docker compose -f dev/docker-compose.yml events --json > "$DEV_EVENTS_LOG" 2>&1 &
EVENTS_PID=$!
PIDS+=("$EVENTS_PID")
pull_images || fail "pulling the dev stack's images failed five times; see the lines above"
# Bring up Postgres first so we can ensure auxiliary databases (keycloak)
# exist before dependent services boot. The fixture init script handles
# this on a fresh volume, but reused volumes from prior `make dev` runs
# pre-date the keycloak database — create it idempotently here.
docker compose -f dev/docker-compose.yml up -d postgres 2>&1 | grep -v "^$" | sed 's/^/  /'

# Wait for PostgreSQL. On a fresh volume the image first runs a
# temporary server for docker-entrypoint-initdb.d, then shuts it down and
# starts the final one. The temporary server listens on the unix socket
# and already has the `platform` role and database, so a socket
# connection succeeds against it and the next statement can land as it
# shuts down (#2253). It is started with listen_addresses='', so a TCP
# connection succeeds only against the final server.
PG_CONTAINER="acme-dev-postgres"
info "Waiting for PostgreSQL..."
wait_ready PostgreSQL "$PG_CONTAINER" probe_postgres || fail "PostgreSQL did not become ready"
ok "PostgreSQL ready on :$DEV_PG_PORT (${WAITED}s)"

# Idempotently ensure the auxiliary databases exist. The fixture init
# script creates these on first volume bring-up; this block handles
# upgrades where a pre-existing volume pre-dates a new database.
# The wait above has seen the final server, so these use the socket.
for db in mcp_test apitest keycloak; do
  exists=$(docker exec -u postgres "$PG_CONTAINER" psql -U platform -d mcp_platform -tAc \
    "SELECT 1 FROM pg_database WHERE datname='$db'" 2>/dev/null || true)
  if [ "$exists" != "1" ]; then
    info "Creating auxiliary database '$db'..."
    docker exec -u postgres "$PG_CONTAINER" psql -U platform -d mcp_platform \
      -c "CREATE DATABASE $db" > /dev/null
  fi
done
ok "Auxiliary databases present (mcp_test, apitest, keycloak)"

# The GraphQL fixture's database and schema (dev/seed-graphql.sql), applied
# before `docker compose up` starts the graphql service that publishes them.
# The seed drops and rebuilds its schema, so the fixture is the same on every
# run whatever an earlier run's criteria wrote to it.
exists=$(docker exec -u postgres "$PG_CONTAINER" psql -U platform -d mcp_platform -tAc \
  "SELECT 1 FROM pg_database WHERE datname='gql_fixture'" 2>/dev/null || true)
if [ "$exists" != "1" ]; then
  docker exec -u postgres "$PG_CONTAINER" psql -U platform -d mcp_platform \
    -c "CREATE DATABASE gql_fixture" > /dev/null
fi
docker cp dev/seed-graphql.sql "$PG_CONTAINER":/tmp/seed-graphql.sql
docker exec -u postgres "$PG_CONTAINER" psql -v ON_ERROR_STOP=1 -q -U platform -d gql_fixture \
  -f /tmp/seed-graphql.sql > /dev/null 2>&1 \
  || fail "dev/seed-graphql.sql did not apply to gql_fixture"
ok "GraphQL fixture schema seeded (gql_fixture.gqlfixture)"

# The managed-resource store's TLS certificate. It is generated rather than committed, because a
# private key does not belong in the repository, and it is regenerated only
# when it is missing so a running stack keeps the certificate the platform
# already trusts.
#
# 397 days: macOS refuses a server certificate valid for longer, reporting it
# as "not standards compliant" rather than as untrusted, which is a confusing
# way to learn that a dev certificate was minted for ten years.
if [ ! -f dev/.tls/seaweedfs/public.crt ] || [ ! -f dev/.tls/seaweedfs/private.key ]; then
  info "Generating the SeaweedFS dev certificate..."
  mkdir -p dev/.tls/seaweedfs
  openssl req -x509 -newkey rsa:2048 -sha256 -days 397 -nodes \
    -keyout dev/.tls/seaweedfs/private.key -out dev/.tls/seaweedfs/public.crt \
    -subj "/CN=localhost" \
    -addext "subjectAltName=IP:127.0.0.1,DNS:localhost,DNS:seaweedfs-resources" \
    -addext "basicConstraints=critical,CA:FALSE" \
    -addext "keyUsage=critical,digitalSignature,keyEncipherment" \
    -addext "extendedKeyUsage=serverAuth" > /dev/null 2>&1 \
    || fail "Could not generate the SeaweedFS TLS certificate (is openssl installed?)"
  ok "SeaweedFS dev certificate generated (dev/.tls/seaweedfs, 397 days)"
fi
store_key_readable dev/.tls/seaweedfs/private.key

# Dovecot's certificate (#2247), generated like the store's and for the same
# reasons. A webhook source's imap input trusts it through tls_ca_bundle_pem.
if [ ! -f dev/.tls/dovecot/tls.crt ] || [ ! -f dev/.tls/dovecot/tls.key ]; then
  info "Generating the Dovecot dev certificate..."
  mkdir -p dev/.tls/dovecot
  openssl req -x509 -newkey rsa:2048 -sha256 -days 397 -nodes \
    -keyout dev/.tls/dovecot/tls.key -out dev/.tls/dovecot/tls.crt \
    -subj "/CN=localhost" \
    -addext "subjectAltName=IP:127.0.0.1,DNS:localhost,DNS:dovecot" \
    -addext "basicConstraints=critical,CA:FALSE" \
    -addext "keyUsage=critical,digitalSignature,keyEncipherment" \
    -addext "extendedKeyUsage=serverAuth" > /dev/null 2>&1 \
    || fail "Could not generate the Dovecot TLS certificate (is openssl installed?)"
  chmod 644 dev/.tls/dovecot/tls.key
  ok "Dovecot dev certificate generated (dev/.tls/dovecot, 397 days)"
fi
# The AWS SDK reads this, and it is the only way the platform trusts the
# certificate above: Go on macOS ignores SSL_CERT_FILE, so a self-signed
# certificate is otherwise unusable without installing it in the keychain.
#
# Trino trusts the same certificate through a Java truststore its container
# builds at start (dev/docker-compose.yml), because it reads the resource
# objects a registration points it at, and those are on the TLS store. The
# certificate therefore names `seaweedfs-resources` as well as localhost: the
# platform reaches it from the host, Trino from inside the compose network.
export AWS_CA_BUNDLE="$PWD/dev/.tls/seaweedfs/public.crt"

# Now bring up the remaining services. Keycloak depends_on postgres
# (already healthy), so this is a no-op for postgres and pulls/starts
# everything else in parallel.
#
# DEV_JVM_LAST=1 starts the JVM services (Keycloak, Trino, Mattermost) only
# once the object stores answer, so the light services do not start beside
# three JVMs taking every core (#2857). It is a measurement switch: the start
# order is adopted only if runs on the CI runner say it shortens or steadies
# the start.
JVM_SERVICES="keycloak trino mattermost"
if [ "${DEV_JVM_LAST:-}" = 1 ]; then
  # shellcheck disable=SC2046 # one word per service
  docker compose -f dev/docker-compose.yml up -d $(docker compose -f dev/docker-compose.yml config --services \
    | grep -vxF -e keycloak -e trino -e mattermost) 2>&1 | grep -v "^$" | sed 's/^/  /'
else
  docker compose -f dev/docker-compose.yml up -d 2>&1 | grep -v "^$" | sed 's/^/  /'
fi

# Wait for SeaweedFS (S3 returns 403 on GET /, so check for any HTTP response)
info "Waiting for SeaweedFS..."
wait_ready SeaweedFS acme-dev-seaweedfs probe_answers "http://localhost:$DEV_S3_PORT/" \
  || fail "SeaweedFS did not become ready"
ok "SeaweedFS ready on :$DEV_S3_PORT (${WAITED}s)"

# Wait for the SeaweedFS that serves managed resources over TLS. Any HTTP
# answer is ready (S3 refuses an anonymous GET / with 403); --cacert is the
# dev certificate rather than -k, so a certificate the platform will not trust
# fails here rather than at the first upload.
info "Waiting for the managed-resource store (SeaweedFS, TLS)..."
wait_ready "The managed-resource store (SeaweedFS, TLS)" acme-dev-seaweedfs-resources \
  probe_answers --cacert dev/.tls/seaweedfs/public.crt "https://localhost:$DEV_S3_TLS_PORT/" \
  || fail "The managed-resource store did not become ready"
ok "Managed-resource store ready on :$DEV_S3_TLS_PORT (SeaweedFS, TLS, ${WAITED}s)"
if [ "${DEV_JVM_LAST:-}" = 1 ]; then
  info "Starting the JVM services ($JVM_SERVICES) now the object stores answer (DEV_JVM_LAST)..."
  # shellcheck disable=SC2086 # one word per service
  docker compose -f dev/docker-compose.yml up -d $JVM_SERVICES 2>&1 | grep -v "^$" | sed 's/^/  /'
fi

# Wait for Trino. It is the slowest service here (a JVM warming up a
# coordinator), and the platform's trino toolkit is enabled only once it
# answers, so a slow start does not become a platform that starts without it.
info "Waiting for Trino..."
wait_ready Trino acme-dev-trino probe_trino || fail "Trino did not become ready"
ok "Trino ready on :9283 (catalogs: scratch, scratch_resources, memory, unreachable; ${WAITED}s)"
# Point the trino toolkit at this Trino: every TRINO_* the platform config
# reads is set here, SSL and password included, because a value left to the
# shell or .env (a TRINO_SSL=true or TRINO_PASSWORD from a profile that
# points at a real cluster) would be read as this connection's. The stack's
# own Trino is the default, so `make acceptance` and a fresh checkout work
# with nothing outside this directory; DEV_TRINO=external keeps the TRINO_*
# values from .env or the shell instead, for a developer who wants the acme
# connections on a cluster of their own.
if [ "${DEV_TRINO:-}" = "external" ]; then
  echo -e "  ${YELLOW}⚠${NC} DEV_TRINO=external: TRINO_* left as set (host ${TRINO_HOST:-unset}); the stack's Trino on :9283 is not used and the registered-table acceptance tests will not pass"
else
  if [ -n "${TRINO_HOST:-}" ] && [ "${TRINO_HOST}" != "localhost" ]; then
    info "TRINO_HOST=${TRINO_HOST} from .env or the shell is set aside; the stack's Trino on :9283 is used (DEV_TRINO=external keeps yours)"
  fi
  export TRINO_ENABLED=true TRINO_HOST=localhost TRINO_PORT=9283 TRINO_USER=dev TRINO_PASSWORD="" TRINO_SSL=false TRINO_SSL_VERIFY=false
fi

# Wait for Prometheus (powers the admin Dashboard's API Gateway tab via
# the platform's PromQL proxy). Scrapes the platform's /metrics on the
# host; data appears in the portal once gateway traffic is generated.
info "Waiting for Prometheus..."
wait_ready Prometheus acme-dev-prometheus probe_ok http://localhost:9091/-/healthy || fail "Prometheus did not become ready"
ok "Prometheus ready on :9091 (${WAITED}s)"

# Wait for Keycloak. First boot performs realm import + DB schema
# creation, which is slow (90s on a fresh volume); steady-state
# restarts come up in <10s. Realm endpoint is checked rather than
# / because Keycloak's root returns a redirect even before the
# realm is ready.
info "Waiting for Keycloak (first boot imports the realm)..."
wait_ready Keycloak acme-dev-keycloak probe_ok http://localhost:9090/realms/mcp-platform/.well-known/openid-configuration \
  || fail "Keycloak did not become ready"
ok "Keycloak ready on :9090 (realm mcp-platform, ${WAITED}s)"

# The realm registers each client's callback at :8080 (dev/keycloak-realm.json),
# so a relocated stack's sign-in would be refused as an invalid redirect_uri.
# Add the address this stack advertises to the portal client and to the two that
# connections sign in with, through the admin API, since the realm file is
# imported only on a fresh volume.
if [ "$DEV_OFFSET" != 0 ]; then
  KC_ORIGIN="http://localhost:$DEV_PUBLIC_API_PORT"
  # The token response is captured first and parsed from the variable: a curl
  # piped straight into an interpreter reads as running a download (#2493).
  KC_TOKEN_RESPONSE=$(curl -sf -d client_id=admin-cli -d username=admin -d password=admin -d grant_type=password \
    http://localhost:9090/realms/master/protocol/openid-connect/token) \
    || fail "Could not sign in to Keycloak's admin API to register $KC_ORIGIN"
  KC_ADMIN_TOKEN=$(printf '%s' "$KC_TOKEN_RESPONSE" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])') \
    || fail "Keycloak's admin token response had no access_token"
  KC_CLIENTS="http://localhost:9090/admin/realms/mcp-platform/clients"
  for KC_NAME in mcp-data-platform-portal oauth-mcp-dev oauth-api-dev; do
    KC_CALLBACK=/api/v1/admin/oauth/callback
    [ "$KC_NAME" = mcp-data-platform-portal ] && KC_CALLBACK=/portal/auth/callback
    KC_CLIENT=$(curl -sf -H "Authorization: Bearer $KC_ADMIN_TOKEN" "$KC_CLIENTS?clientId=$KC_NAME") \
      || fail "Could not read the client $KC_NAME from Keycloak"
    KC_UPDATE=$(printf '%s' "$KC_CLIENT" | KC_ORIGIN="$KC_ORIGIN" KC_CALLBACK="$KC_CALLBACK" python3 -c '
import json, os, sys
c = json.load(sys.stdin)[0]
origin = os.environ["KC_ORIGIN"]
for key, value in (("redirectUris", origin + os.environ["KC_CALLBACK"]), ("webOrigins", origin)):
    if value not in c.setdefault(key, []):
        c[key].append(value)
if c["clientId"] == "mcp-data-platform-portal":
    logout = c.setdefault("attributes", {}).get("post.logout.redirect.uris", "").split("##")
    if origin + "/portal/" not in logout:
        c["attributes"]["post.logout.redirect.uris"] = "##".join([u for u in logout if u] + [origin + "/portal/"])
print(json.dumps(c))')
    curl -sf -X PUT -H "Authorization: Bearer $KC_ADMIN_TOKEN" -H "Content-Type: application/json" \
      -d "$KC_UPDATE" "$KC_CLIENTS/$(printf '%s' "$KC_UPDATE" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')" \
      || fail "Could not register $KC_ORIGIN with Keycloak's client $KC_NAME"
  done
  ok "Keycloak's clients accept $KC_ORIGIN (relocated stack)"
fi

# Wait for the postgres connection kind's target database (#2400).
info "Waiting for the target PostgreSQL..."
wait_ready "The target PostgreSQL" acme-dev-postgres-target probe_target_pg || fail "the target PostgreSQL did not become ready"
ok "Target PostgreSQL ready (orders on 127.0.0.1:$DEV_PG_TARGET_PORT, ${WAITED}s)"

info "Waiting for mcp-test fixture..."
wait_ready "The mcp-test fixture" acme-dev-mcp-test probe_ok http://localhost:9281/healthz || fail "mcp-test fixture did not become healthy"
ok "mcp-test fixture ready on :9281 (${WAITED}s)"

# Wait for the api-test fixture.
info "Waiting for api-test fixture..."
wait_ready "The api-test fixture" acme-dev-api-test probe_ok http://localhost:9282/healthz || fail "api-test fixture did not become healthy"
ok "api-test fixture ready on :9282 (${WAITED}s)"

info "Waiting for the GraphQL fixture..."
wait_ready "The GraphQL fixture" acme-dev-graphql probe_graphql || fail "GraphQL fixture did not answer on :9286"
ok "GraphQL fixture ready on :9286 (/graphql, ${WAITED}s)"

info "Waiting for the CalDAV server..."
wait_ready "The CalDAV server (Radicale)" acme-dev-radicale probe_radicale || fail "Radicale did not answer on :${DEV_RADICALE_PORT:-5232}"
ok "CalDAV server ready on :${DEV_RADICALE_PORT:-5232} (dana / calendar-pw, ${WAITED}s)"

info "Waiting for the IMAP server..."
wait_ready "The IMAP server (Dovecot)" acme-dev-dovecot probe_dovecot || fail "Dovecot did not answer on :${DEV_IMAPS_PORT:-9993}"
ok "IMAP server ready on :${DEV_IMAPS_PORT:-9993} (platform / app-password, IMAPS, ${WAITED}s)"

info "Waiting for the file scanner..."
wait_ready "The file scanner (clamd)" acme-dev-clamd probe_clamd || fail "clamd did not answer on :${DEV_CLAMD_PORT:-3310}"
ok "File scanner ready on :${DEV_CLAMD_PORT:-3310} (clamd, the EICAR test signature only, ${WAITED}s)"

# Wait for Ollama (the embedding provider for semantic indexing), when
# embeddings are on (DEV_EMBEDDING_PROVIDER=ollama, #2637). The platform
# degrades to lexical-only without it, so a failure here WARNS rather than aborts
# the run — but it must be visible, not silent (the embedder being absent was
# previously invisible until embed jobs started failing). DEV_REQUIRE_EMBEDDER=1
# (set by scripts/release-acceptance.sh) makes it fatal: every criterion that
# reads real vectors fails on a stack without the model, each naming its own
# symptom, and on two of the E2E Nightly's groups the registry download failed
# once and nine criteria failed after it (#2349).
if [ "$DEV_EMBEDDING_PROVIDER" = ollama ]; then
  info "Waiting for Ollama embedder..."
  OLLAMA_READY=""
  if wait_ready "The Ollama embedder" acme-dev-ollama probe_ok "http://localhost:$DEV_OLLAMA_PORT/api/tags"; then
    OLLAMA_READY=1
  fi
  if [ -n "$OLLAMA_READY" ]; then
    ok "Ollama ready on :$DEV_OLLAMA_PORT"
    # Pull the embedding model the platform is configured to use. Cached in the
    # acme_ollama_data volume after the first run, so this is a fast no-op on
    # subsequent `make dev` runs.
    # The download is from the Ollama registry and fails now and then on a CI
    # runner; a pull resumes what an earlier attempt fetched, so it is retried.
    info "Pulling embedding model nomic-embed-text (first run downloads ~270MB)..."
    EMBED_MODEL_READY=""
    for attempt in 1 2 3 4 5; do
      if pull_out=$(docker exec acme-dev-ollama ollama pull nomic-embed-text 2>&1); then
        EMBED_MODEL_READY=1
        break
      fi
      echo -e "  ${BOLD}WARN${NC}: pull attempt $attempt of 5 failed: $(printf '%s' "$pull_out" | tail -n 1)" >&2
      [ "$attempt" -lt 5 ] && sleep $((attempt * 5))
    done
    if [ -n "$EMBED_MODEL_READY" ]; then
      ok "Embedding model nomic-embed-text ready"
    elif [ "${DEV_REQUIRE_EMBEDDER:-}" = "1" ]; then
      fail "could not pull nomic-embed-text after 5 attempts; the acceptance criteria need the embedder (docker logs acme-dev-ollama)"
    else
      echo -e "  ${BOLD}WARN${NC}: failed to pull nomic-embed-text; semantic indexing will be disabled." >&2
      echo -e "        Retry with: docker exec acme-dev-ollama ollama pull nomic-embed-text" >&2
    fi
  elif [ "${DEV_REQUIRE_EMBEDDER:-}" = "1" ]; then
    fail "Ollama did not become ready on :$DEV_OLLAMA_PORT; the acceptance criteria need the embedder (docker logs acme-dev-ollama)"
  else
    echo -e "  ${BOLD}WARN${NC}: Ollama did not become ready on :11434; semantic indexing will be disabled" >&2
    echo -e "        (the platform falls back to lexical ranking). Check 'docker logs acme-dev-ollama'." >&2
  fi
else
  ok "Embeddings off: search ranks lexically (DEV_EMBEDDING_PROVIDER=ollama make dev turns them on)"
fi

# Create the portal-assets S3 bucket (requires aws CLI)
if which aws > /dev/null 2>&1; then
  info "Creating S3 bucket..."
  # The store answers before its filer takes a bucket, so this is a wait too.
  probe_portal_bucket() {
    AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
      aws --cli-connect-timeout 5 --cli-read-timeout 10 --endpoint-url "http://localhost:$DEV_S3_PORT" s3 ls s3://portal-assets \
      || AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
        aws --cli-connect-timeout 5 --cli-read-timeout 10 --endpoint-url "http://localhost:$DEV_S3_PORT" s3 mb s3://portal-assets
  }
  wait_ready "The portal-assets bucket" acme-dev-seaweedfs probe_portal_bucket || fail "Could not create the portal-assets S3 bucket"
  ok "S3 bucket portal-assets ready"
  # The scratch catalog's file metastore lives in its own bucket, which
  # nothing else writes to (docs/server/registered-tables.md).
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url http://localhost:$DEV_S3_PORT s3 ls s3://dev-scratch > /dev/null 2>&1 || \
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url http://localhost:$DEV_S3_PORT s3 mb s3://dev-scratch > /dev/null 2>&1 || \
    fail "Could not create the dev-scratch S3 bucket"
  ok "S3 bucket dev-scratch ready (Trino scratch metastore)"
  # A business bucket the S3 tools serve: the platform's own buckets
  # (portal-assets, managed-resources) are refused to every S3 tool (#2616).
  # Named inside the portal- prefix the dev-s3-prefixed connection is limited
  # to, so the bucket_prefix criteria (#2584) keep an inside bucket.
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url http://localhost:$DEV_S3_PORT s3 ls s3://portal-lake > /dev/null 2>&1 || \
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url http://localhost:$DEV_S3_PORT s3 mb s3://portal-lake > /dev/null 2>&1 || \
    fail "Could not create the portal-lake S3 bucket"
  ok "S3 bucket portal-lake ready (business data the S3 tools serve)"
  # Managed resources live on the SeaweedFS served over TLS, so the upload path
  # is exercised over HTTPS, the transport #1631's streaming write is for.
  # Retried like portal-assets above: the store answers before its filer is
  # ready to take a bucket. The last refusal is printed, since it is the only
  # word on why (#2264).
  MB_ERR_FILE="$(mktemp)"
  probe_resources_bucket() {
    AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
      aws --cli-connect-timeout 5 --cli-read-timeout 10 --endpoint-url "https://localhost:$DEV_S3_TLS_PORT" \
      s3 ls s3://managed-resources && return 0
    AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
      aws --cli-connect-timeout 5 --cli-read-timeout 10 --endpoint-url "https://localhost:$DEV_S3_TLS_PORT" \
      s3 mb s3://managed-resources 2> "$MB_ERR_FILE"
  }
  wait_ready "The managed-resources bucket" acme-dev-seaweedfs-resources probe_resources_bucket \
    || fail "Could not create the managed-resources S3 bucket on the TLS store: $(cat "$MB_ERR_FILE")"
  rm -f "$MB_ERR_FILE"
  ok "S3 bucket managed-resources ready (SeaweedFS, TLS)"
  # The scratch_resources catalog keeps its own file metastore, on the same
  # endpoint as the data it describes: a Hive catalog reads its metastore and
  # its tables through one S3 client, so a metastore on the plain store and
  # tables on the TLS one is not a catalog that can exist.
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url "https://localhost:$DEV_S3_TLS_PORT" s3 ls s3://dev-scratch-resources > /dev/null 2>&1 || \
  AWS_ACCESS_KEY_ID=dev-access-key AWS_SECRET_ACCESS_KEY=dev-secret-key \
    aws --endpoint-url "https://localhost:$DEV_S3_TLS_PORT" s3 mb s3://dev-scratch-resources > /dev/null 2>&1 || \
    fail "Could not create the dev-scratch-resources S3 bucket on the TLS store"
  ok "S3 bucket dev-scratch-resources ready (SeaweedFS TLS, scratch_resources metastore)"
else
  echo -e "  ${YELLOW}⚠${NC} aws CLI not found — S3 bucket not created. Install: brew install awscli"
fi

echo ""

# ─── Start dev-mcp-mock (mock upstream + OAuth provider) ────────────

echo -e "${BOLD}Starting dev-mcp-mock${NC}"
MOCK_LOG="/tmp/mcp-dev-mock.log"
# Built and started directly rather than through `go run`, so PIDS holds the
# mock ITSELF. `go run` execs the compiled binary as a child, and a SIGTERM to
# the go-run wrapper the trap records does not carry down to it: the mock
# survived every shutdown holding :9180 and :9181, and the next `make dev`
# failed its own pre-flight on a port the previous run was supposed to have
# released. The compile is the same one `go run` performs, from the same build
# cache.
go build -o build/dev-mcp-mock ./cmd/dev-mcp-mock || fail "could not build cmd/dev-mcp-mock"
./build/dev-mcp-mock > "$MOCK_LOG" 2>&1 &
PIDS+=($!)
info "Compiling and starting mock (first run takes a moment)..."
wait_ready dev-mcp-mock "$MOCK_LOG" probe_ok http://localhost:9181/.health || fail "dev-mcp-mock did not become healthy"
ok "dev-mcp-mock ready on :9180 (OAuth) and :9181 (MCP)"

echo ""

# ─── Start dev-soap-mock (SOAP upstream) ────────────────────────────

echo -e "${BOLD}Starting dev-soap-mock${NC}"
SOAP_MOCK_LOG="/tmp/mcp-dev-soap-mock.log"
# Built and started directly rather than through `go run`, for the same reason
# dev-mcp-mock is: PIDS must hold the server itself or the shutdown trap leaves
# the port held and the next `make dev` fails its own pre-flight.
go build -o build/dev-soap-mock ./cmd/dev-soap-mock || fail "could not build cmd/dev-soap-mock"
./build/dev-soap-mock > "$SOAP_MOCK_LOG" 2>&1 &
PIDS+=($!)
wait_ready dev-soap-mock "$SOAP_MOCK_LOG" probe_ok http://localhost:9285/.health || fail "dev-soap-mock did not become healthy"
ok "dev-soap-mock ready on :9285 (SOAP 1.1 /Orders.svc, SOAP 1.2 /Orders12.svc)"

echo ""

# ─── Start Go server with hot-reload ────────────────────────────────

echo -e "${BOLD}Starting Go server (air)${NC}"
AIR_LOG="$DEV_AIR_LOG"
# Pin the /metrics scrape endpoint to :9464. The default (:9090) collides
# with Keycloak in this stack; the dev Prometheus scrapes this port.
export OTEL_METRICS_ADDR=":9464"
# Export every trace to the dev collector (dev/otel-collector.yml), which
# writes them to dev/.otel/traces.jsonl for the acceptance suite. Sampler 1.0
# so a criterion sees the span of the call it made; a one-second batch delay
# so it sees it soon. Both replicas inherit these.
export OTEL_TRACES_ENABLED=true
# DEV_OTLP_ENDPOINT sends every signal to another collector instead, such as
# the ClickStack bundle's edge collector (deployments/observability/clickstack,
# #1900); the dev/.otel files stay empty while it is set.
export OTEL_EXPORTER_OTLP_ENDPOINT="${DEV_OTLP_ENDPOINT:-localhost:$DEV_OTLP_PORT}"
export OTEL_TRACES_SAMPLER_ARG=1.0
export OTEL_BSP_SCHEDULE_DELAY=1000
# Metrics go to the dev collector too, beside the /metrics scrape, every two
# seconds (dev/.otel/metrics.jsonl), and the platform's log records go to it
# over OTLP beside stderr (dev/.otel/logs.jsonl). The resource every signal
# carries names this deployment (#1893): the environment through the standard
# OTEL_RESOURCE_ATTRIBUTES, the deployment id through the platform's own
# variable.
export OTEL_METRICS_EXPORTER=both
export OTEL_METRIC_EXPORT_INTERVAL=2000
export OTEL_RESOURCE_ATTRIBUTES="deployment.environment.name=dev"
export MCP_PLATFORM_DEPLOYMENT_ID=acme-dev
export OTEL_LOGS_EXPORTER=otlp
# Capacity (#1899): sample the tables and list the buckets every 30 seconds,
# and count an object with no row as an orphan at once, so a criterion does not
# wait out the production defaults (15m, 6h, 15m). Not shorter: a listing
# removes the usage row of a bucket it does not find, and #1899's upload
# criterion needs an upload with no listing inside it (#2232).
export MCP_PLATFORM_CAPACITY_INTERVAL="${DEV_CAPACITY_INTERVAL:-30s}"
export MCP_PLATFORM_STORAGE_SCAN_INTERVAL="${DEV_STORAGE_SCAN_INTERVAL:-30s}"
export MCP_PLATFORM_STORAGE_ORPHAN_GRACE="${DEV_STORAGE_ORPHAN_GRACE:-0s}"
# Reclaim an orphan once it is three minutes old rather than a day (#2470), so
# its criterion sees a delete. Not shorter: #1899 counts an orphan it seeds
# across up to two listings before its cleanup removes it.
export MCP_PLATFORM_STORAGE_RECLAIM_AGE="${DEV_STORAGE_RECLAIM_AGE:-3m}"
# The review queue is checked every five seconds rather than hourly, so the
# review-queue alert's criterion (#1724) runs on this stack (#2219).
export MCP_PLATFORM_REVIEW_ALERT_INTERVAL="${MCP_PLATFORM_REVIEW_ALERT_INTERVAL:-5s}"
# An open connection revocation is checked for escalation every two seconds
# rather than every minute (#1694), and due schedules are looked for every two
# seconds rather than every thirty, so those criteria wait seconds (#2232).
export MCP_PLATFORM_CONNECTION_ALERT_INTERVAL="${MCP_PLATFORM_CONNECTION_ALERT_INTERVAL:-2s}"
export MCP_PLATFORM_SCRIPT_SCHEDULER_INTERVAL="${MCP_PLATFORM_SCRIPT_SCHEDULER_INTERVAL:-2s}"
# A script test's leftover throwaway database is looked for every two seconds
# rather than every ten minutes (#2407).
export MCP_PLATFORM_APPDB_TEST_SWEEP_INTERVAL="${MCP_PLATFORM_APPDB_TEST_SWEEP_INTERVAL:-2s}"
# The notification retention pass runs every five seconds rather than hourly,
# so the criterion that an Inbox row outlives its unsent email's seven days
# (#2906) waits seconds. The pass deletes only rows past their retention.
export MCP_PLATFORM_NOTIFY_PURGE_INTERVAL="${MCP_PLATFORM_NOTIFY_PURGE_INTERVAL:-5s}"
# The server is compiled here, before air starts, so the 60-second health
# wait below measures startup alone: air's first build of the same output is
# then up to date. On a loaded CI runner the cold build took most of the
# window and the nightly failed with a server still starting.
# make verify's embed-clean empties the portal and tile page the server embeds;
# a server compiled from an empty embed draws no tile (#2548). This builds them
# when they are missing or older than the portal's sources, and does nothing
# otherwise; air runs it before each rebuild too (dev/.air.toml), where only a
# missing one is built.
DEV_EMBED_FRESH=1 bash scripts/dev-embed.sh || fail "The portal the server embeds did not build (make frontend-build)"
info "Compiling the server..."
# Every dev build goes through scripts/dev-build.sh, which stamps the commit
# both replicas name as their build (#2727).
if ! bash scripts/dev-build.sh ./build/air/mcp-data-platform > "$AIR_LOG" 2>&1; then
  tail -20 "$AIR_LOG" 2>/dev/null | sed 's/^/    /'
  fail "The server did not compile"
fi
air -c dev/.air.toml > "$AIR_LOG" 2>&1 &
PIDS+=($!)

# Wait for server health
info "Building and starting server (this may take a moment on first run)..."
wait_ready "The Go server" "$AIR_LOG" probe_ok "http://localhost:$DEV_API_PORT/healthz" || fail "Go server did not become healthy"
ok "Go server ready on :$DEV_API_PORT (${WAITED}s)"

if [ "$DEV_REPLICAS" = 2 ]; then
  # The second replica: the same configuration and database, its own listen
  # port and metrics port, and its own build output so the two air processes
  # never replace each other's binary. It starts after the first is healthy,
  # so the migrations the first ran are in place.
  AIR_B_LOG="$DEV_AIR_B_LOG"
  # DEV_DEPLOYMENT_ID_B names the second replica as a deployment of its own,
  # for the fleet criterion of #1900; unset, both replicas are acme-dev.
  MCP_PLATFORM_DEPLOYMENT_ID="${DEV_DEPLOYMENT_ID_B:-$MCP_PLATFORM_DEPLOYMENT_ID}" \
  DEV_API_PORT="$DEV_API_PORT_B" OTEL_METRICS_ADDR=":9465" air -c dev/.air.toml \
    -tmp_dir build/air-b \
    -build.cmd "bash scripts/dev-build.sh ./build/air-b/mcp-data-platform" \
    -build.bin ./build/air-b/mcp-data-platform \
    -build.full_bin "TMPDIR=$DEV_PLATFORM_TMPDIR ./build/air-b/mcp-data-platform" \
    > "$AIR_B_LOG" 2>&1 &
  PIDS+=($!)
  info "Starting the second replica..."
  wait_ready "The second replica" "$AIR_B_LOG" probe_ok "http://localhost:$DEV_API_PORT_B/healthz" \
    || fail "The second replica did not become healthy"
  ok "Second replica ready on :$DEV_API_PORT_B (${WAITED}s)"

  # The proxy is ready when it has answered from both replicas. A replica it
  # reached before that replica listened is set aside for a few seconds, so
  # this waits that out rather than reporting a one-replica lane.
  info "Waiting for the proxy to reach both replicas..."
  probe_proxy() {
    local seen
    seen=$(for _ in 1 2 3 4; do
      { curl -s --max-time 5 -o /dev/null -D - "http://localhost:$DEV_PROXY_PORT/healthz" 2> /dev/null || true; } \
        | tr -d '\r' | awk -F': ' 'tolower($1)=="x-platform-instance"{print $2}'
    done | sort -u | wc -l | tr -d ' ')
    [ "$seen" = 2 ]
  }
  wait_ready "The proxy to both replicas" acme-dev-platform-lb probe_proxy \
    || fail "The proxy on :$DEV_PROXY_PORT did not answer from both replicas"
  ok "Proxy round-robins both replicas on :$DEV_PROXY_PORT (${WAITED}s)"
fi

echo ""

# ─── Seed data ──────────────────────────────────────────────────────

echo -e "${BOLD}Seeding development data${NC}"
# The administrator's key and their sign-in are one person, so both have one id.
# A realm imported before dev/keycloak-realm.json named it has another.
SEED_ADMIN_ID=$(sed -n 's/^ *"id": "\([0-9a-f-]*\)",$/\1/p' dev/keycloak-realm.json | head -1)
REALM_ADMIN_ID=$(docker exec "$PG_CONTAINER" psql -U platform -d keycloak -Atc \
  "SELECT u.id FROM user_entity u JOIN realm r ON r.id = u.realm_id WHERE r.name = 'mcp-platform' AND u.email = 'admin@example.com'")
[ -n "$SEED_ADMIN_ID" ] && [ -n "$REALM_ADMIN_ID" ] || fail "The id of admin@example.com was not found in Keycloak"
sed "s/$SEED_ADMIN_ID/$REALM_ADMIN_ID/g" dev/seed.sql \
  | docker exec -i "$PG_CONTAINER" sh -c 'cat > /tmp/seed.sql'
# ON_ERROR_STOP + no error-swallowing: a seed that has rotted against a schema
# migration (a dropped table, a changed constraint) must fail the run loudly, not
# hide behind >/dev/null. Silently swallowed seed errors let three seed bugs
# survive across many sessions until a volume wipe exposed them.
if ! docker exec "$PG_CONTAINER" psql -U platform -d mcp_platform \
    -v ON_ERROR_STOP=1 -f /tmp/seed.sql > /dev/null; then
  echo "FAIL: seeding failed (see error above); the seed has likely rotted against a migration." >&2
  exit 1
fi
ok "Database seeded"
# The seed made the keys that act as people (#3421). The listing reads the key
# store again, so each replica is asked for it before anything uses one.
for port in "$DEV_API_PORT" $DEV_API_PORT_B; do
  wait_ready "The API keys on :$port" "$AIR_LOG" probe_ok -o /dev/null -H "X-API-Key: acme-setup-key" \
    "http://localhost:$port/api/v1/admin/auth/keys" || fail "The seeded API keys could not be read on :$port"
  probe_ok -o /dev/null -H "X-API-Key: acme-dev-key-2024" "http://localhost:$port/api/v1/admin/auth/keys" \
    || fail "acme-dev-key-2024 is not accepted on :$port"
done
ok "API keys ready"
bash dev/seed-s3.sh
ok "Asset content uploaded to S3"
bash dev/seed-resources.sh
ok "Managed resources seeded"
bash dev/seed-asset-refs.sh
ok "Asset references declared"

# The seeded knowledge pages cite catalog datasets by reference. Nothing else
# creates them on a stack with no Trino holding iceberg.*, so the catalog seed
# writes them, with their curation, into the platform catalog.
docker cp dev/seed-catalog.sql "$PG_CONTAINER":/tmp/seed-catalog.sql
if ! docker exec "$PG_CONTAINER" psql -U platform -d mcp_platform \
    -v ON_ERROR_STOP=1 -f /tmp/seed-catalog.sql > /dev/null; then
  echo "FAIL: catalog seeding failed (see error above)." >&2
  exit 1
fi
ok "Catalog seeded"
# The chat fixture a notification channel posts to (#1720). It is seeded after
# the platform's own data because it shares nothing with it: its own server,
# its own database, and a skip rather than a failure when it is not running.
bash dev/seed-mattermost.sh

# Register the dev-mock MCP gateway connection through the admin API.
# Going through the admin API (rather than just an INSERT in seed.sql)
# triggers the toolkit's AddConnection path, which discovers the
# upstream's tools and registers them on the live MCP server. A direct
# DB insert would only be picked up after a platform restart.
info "Registering dev-mock gateway connection..."
DEVMOCK_BODY='{"config":{"endpoint":"http://localhost:9181/mcp","auth_mode":"bearer","credential":"static-bearer-token","connection_name":"dev-mock","connect_timeout":"5s","call_timeout":"5s"},"description":"Dev fixture: cmd/dev-mcp-mock — echo, add, now"}'
DEVMOCK_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$DEVMOCK_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/mcp/dev-mock || true)
if [ "$DEVMOCK_HTTP" = "200" ] || [ "$DEVMOCK_HTTP" = "201" ]; then
  ok "dev-mock gateway connection registered (tools: dev-mock__echo, dev-mock__add, dev-mock__now)"
else
  echo -e "  ${YELLOW}⚠${NC} dev-mock connection register returned HTTP $DEVMOCK_HTTP — admin API may not be ready"
fi

# Register the mcp-test fixture as an MCP-gateway connection. Same
# rationale as dev-mock: go through the admin API so AddConnection
# discovers the upstream's tools and registers them live. mcp-test
# serves streamable HTTP at "/", so the endpoint includes a trailing
# slash; api-key auth uses the X-API-Key header (matches the fixture's
# api_keys.file entry, default placement).
info "Registering mcp-test fixture connection..."
MCPTEST_DEV_KEY_VAL="${MCPTEST_DEV_KEY:-mcptest-dev-key-2024}"
MCPTEST_BODY=$(MCPTEST_DEV_KEY_VAL="$MCPTEST_DEV_KEY_VAL" python3 -c '
import json, os
key = os.environ.get("MCPTEST_DEV_KEY_VAL", "")
body = {
    "config": {
        "endpoint": "http://localhost:9281/",
        "auth_mode": "api_key",
        "credential": key,
        "connection_name": "mcp-test-fixture",
        "connect_timeout": "5s",
        "call_timeout": "10s",
    },
    "description": "Dev fixture: ghcr.io/plexara/mcp-test — identity, data, failure, streaming groups",
}
print(json.dumps(body))
')
MCPTEST_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$MCPTEST_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/mcp/mcp-test-fixture || true)
if [ "$MCPTEST_HTTP" = "200" ] || [ "$MCPTEST_HTTP" = "201" ]; then
  ok "mcp-test fixture connection registered (tools: mcp-test-fixture__*)"
else
  echo -e "  ${YELLOW}⚠${NC} mcp-test connection register returned HTTP $MCPTEST_HTTP — admin API may not be ready"
fi

# Register the api-test fixture as an apigateway connection.
#
# api-test v1.1.0+ publishes its OpenAPI 3.1 spec at /openapi.yaml. We
# pull it and store it as the default component of an api-catalog
# named `api-test-fixture`, then point the connection at that catalog
# via config.catalog_id. The toolkit reads the spec from the catalog
# at request time so api_discover returns the 17 operations the
# fixture serves (whoami, headers, fixed/{key}, sized, lorem,
# status/{code}, slow, flaky, echo, pagination/*). Operations in the spec are
# pathed under /v1/..., so base_url omits the /v1 suffix; the gateway
# joins base_url + the operation path verbatim.
#
# The platform sends the api key as the X-API-Key header (default
# placement). If the OpenAPI fetch fails (older image, transient
# error), we still register the connection without a catalog so
# api_invoke_endpoint works against direct paths.
info "Fetching api-test OpenAPI spec..."
APITEST_OPENAPI=$(curl -sf http://localhost:9282/openapi.yaml || true)
if [ -n "$APITEST_OPENAPI" ]; then
  APITEST_OPENAPI_BYTES=${#APITEST_OPENAPI}
  ok "api-test OpenAPI spec fetched (${APITEST_OPENAPI_BYTES} bytes)"
else
  echo -e "  ${YELLOW}⚠${NC} api-test /openapi.yaml unavailable — registering without catalog (api_discover will list no operations)"
fi

# Seed the api-test-fixture catalog. Idempotent: catalog create
# accepts a 409 conflict (already exists from a prior dev run), and
# the spec upsert is PUT so it replaces existing content. We wire
# the connection's config.catalog_id only when the upsert succeeds,
# so a transient catalog API failure falls back to the spec-less
# connection state (api_discover lists nothing, direct api_invoke_endpoint
# still works).
APITEST_CATALOG_ID="api-test-fixture"
APITEST_CATALOG_READY=0
if [ -n "$APITEST_OPENAPI" ]; then
  info "Creating api-test-fixture catalog (idempotent)..."
  APITEST_CATALOG_BODY=$(python3 -c '
import json
print(json.dumps({
    "id": "api-test-fixture",
    "name": "api-test-fixture",
    "display_name": "API Test Fixture",
    "description": "Dev fixture: deterministic /v1/* endpoints (whoami, headers, echo, fixed, sized, lorem, status, slow, flaky).",
}))
')
  CATALOG_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X POST \
    -H "X-API-Key: acme-dev-key-2024" \
    -H "Content-Type: application/json" \
    -d "$APITEST_CATALOG_BODY" \
    http://localhost:$DEV_API_PORT/api/v1/admin/api-catalogs || true)
  case "$CATALOG_HTTP" in
    200|201) ok "api-test-fixture catalog created" ;;
    409)     ok "api-test-fixture catalog already exists (reusing)" ;;
    *)       echo -e "  ${YELLOW}⚠${NC} catalog create returned HTTP $CATALOG_HTTP — falling back to no-catalog registration" ;;
  esac

  if [ "$CATALOG_HTTP" = "200" ] || [ "$CATALOG_HTTP" = "201" ] || [ "$CATALOG_HTTP" = "409" ]; then
    info "Upserting default spec into api-test-fixture catalog..."
    APITEST_SPEC_BODY=$(APITEST_OPENAPI="$APITEST_OPENAPI" python3 -c '
import json, os
print(json.dumps({
    "source_kind": "inline",
    "content": os.environ.get("APITEST_OPENAPI", ""),
}))
')
    SPEC_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
      -H "X-API-Key: acme-dev-key-2024" \
      -H "Content-Type: application/json" \
      -d "$APITEST_SPEC_BODY" \
      "http://localhost:$DEV_API_PORT/api/v1/admin/api-catalogs/${APITEST_CATALOG_ID}/specs/default" || true)
    case "$SPEC_HTTP" in
      200|201|204)
        ok "default spec upserted into api-test-fixture catalog"
        APITEST_CATALOG_READY=1
        ;;
      *)
        echo -e "  ${YELLOW}⚠${NC} spec upsert returned HTTP $SPEC_HTTP — falling back to no-catalog registration"
        ;;
    esac
  fi
fi

info "Registering api-test fixture connection..."
APITEST_DEV_KEY_VAL="${APITEST_DEV_KEY:-apitest-dev-key-2024}"
APITEST_BODY=$(APITEST_CATALOG_READY="$APITEST_CATALOG_READY" APITEST_CATALOG_ID="$APITEST_CATALOG_ID" APITEST_DEV_KEY_VAL="$APITEST_DEV_KEY_VAL" python3 -c '
import json, os
ready = os.environ.get("APITEST_CATALOG_READY", "0") == "1"
catalog_id = os.environ.get("APITEST_CATALOG_ID", "")
key = os.environ.get("APITEST_DEV_KEY_VAL", "")
config = {
    "base_url": "http://localhost:9282",
    "auth_mode": "api_key",
    "credential": key,
    "api_key_placement": "header",
    "api_key_header": "X-API-Key",
    "connection_name": "api-test-fixture",
    "connect_timeout": "5s",
    "call_timeout": "10s",
    "trust_level": "untrusted",
}
if ready:
    config["catalog_id"] = catalog_id
body = {
    "config": config,
    "description": "Dev fixture: ghcr.io/plexara/api-test — identity, data, failure, echo endpoints",
}
print(json.dumps(body))
')
APITEST_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$APITEST_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/api-test-fixture || true)
if [ "$APITEST_HTTP" = "200" ] || [ "$APITEST_HTTP" = "201" ]; then
  if [ "$APITEST_CATALOG_READY" = "1" ]; then
    ok "api-test fixture connection registered with catalog ${APITEST_CATALOG_ID} (api_discover will resolve)"
  else
    ok "api-test fixture connection registered (no catalog)"
  fi
else
  echo -e "  ${YELLOW}⚠${NC} api-test connection register returned HTTP $APITEST_HTTP — admin API may not be ready"
fi

# Pre-seed two OAuth-authorization_code fixture connections so the
# unified OAuth flow is testable without manual config-form filling.
# Both point at dev-mcp-mock :9180 as the IdP (issues PKCE tokens, no
# client_id/secret validation, rotates refresh tokens). All the
# operator does is click Connect and complete the browser hop —
# everything else (auth URL, token URL, client credentials, callback)
# is already wired. dev-mcp-mock auto-grants on /authorize, so the
# "browser flow" is a single redirect through a new tab.
# The same fixture behind TLS termination (#1543): the connection's base_url
# is https://, the fixture sees plain HTTP and writes http:// into its links.
# It trusts the self-signed certificate generated above, and shares the
# fixture's catalog.
info "Registering api-test fixture connection behind TLS..."
APITEST_TLS_BODY=$(APITEST_CATALOG_READY="$APITEST_CATALOG_READY" APITEST_CATALOG_ID="$APITEST_CATALOG_ID" APITEST_DEV_KEY_VAL="$APITEST_DEV_KEY_VAL" python3 -c '
import json, os
ready = os.environ.get("APITEST_CATALOG_READY", "0") == "1"
catalog_id = os.environ.get("APITEST_CATALOG_ID", "")
key = os.environ.get("APITEST_DEV_KEY_VAL", "")
with open("dev/.tls/api-test.crt") as f:
    ca = f.read()
config = {
    "base_url": "https://localhost:9284",
    "auth_mode": "api_key",
    "credential": key,
    "api_key_placement": "header",
    "api_key_header": "X-API-Key",
    "connection_name": "api-test-fixture-tls",
    "connect_timeout": "5s",
    "call_timeout": "10s",
    "trust_level": "untrusted",
    "tls_ca_bundle_pem": ca,
}
if ready:
    config["catalog_id"] = catalog_id
body = {
    "config": config,
    "description": "Dev fixture behind TLS termination: the api-test fixture at https://, writing http:// links (#1543)",
}
print(json.dumps(body))
')
APITEST_TLS_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$APITEST_TLS_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/api-test-fixture-tls || true)
if [ "$APITEST_TLS_HTTP" = "200" ] || [ "$APITEST_TLS_HTTP" = "201" ]; then
  ok "api-test fixture connection behind TLS registered (api-test-fixture-tls on :9284)"
else
  echo -e "  ${YELLOW}⚠${NC} api-test-fixture-tls register returned HTTP $APITEST_TLS_HTTP"
fi

info "Registering oauth-mcp-dev connection (MCP gateway via authorization_code, Keycloak IdP)..."
OAUTH_MCP_BODY='{"config":{"endpoint":"http://localhost:9181/mcp","auth_mode":"oauth","oauth_grant":"authorization_code","oauth_authorization_url":"http://localhost:9090/realms/mcp-platform/protocol/openid-connect/auth","oauth_token_url":"http://localhost:9090/realms/mcp-platform/protocol/openid-connect/token","oauth_client_id":"oauth-mcp-dev","oauth_client_secret":"oauth-mcp-dev-secret","oauth_scope":"openid profile email","connection_name":"oauth-mcp-dev","connect_timeout":"5s","call_timeout":"10s"},"description":"Dev fixture: dev-mcp-mock (9181) via authorization_code OAuth against Keycloak (realm mcp-platform). Click Connect to authorize."}'
OAUTH_MCP_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$OAUTH_MCP_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/mcp/oauth-mcp-dev || true)
if [ "$OAUTH_MCP_HTTP" = "200" ] || [ "$OAUTH_MCP_HTTP" = "201" ]; then
  ok "oauth-mcp-dev connection registered (kind=mcp, authorization_code, IdP :9180)"
else
  echo -e "  ${YELLOW}⚠${NC} oauth-mcp-dev connection register returned HTTP $OAUTH_MCP_HTTP"
fi

info "Registering oauth-api-dev connection (HTTP API gateway via authorization_code, Keycloak IdP)..."
OAUTH_API_BODY=$(APITEST_CATALOG_READY="$APITEST_CATALOG_READY" APITEST_CATALOG_ID="$APITEST_CATALOG_ID" python3 -c '
import json, os
ready = os.environ.get("APITEST_CATALOG_READY", "0") == "1"
catalog_id = os.environ.get("APITEST_CATALOG_ID", "")
config = {
    "base_url": "http://localhost:9282",
    "auth_mode": "oauth",
    "oauth_grant": "authorization_code",
    "oauth_authorization_url": "http://localhost:9090/realms/mcp-platform/protocol/openid-connect/auth",
    "oauth_token_url": "http://localhost:9090/realms/mcp-platform/protocol/openid-connect/token",
    "oauth_client_id": "oauth-api-dev",
    "oauth_client_secret": "oauth-api-dev-secret",
    "oauth_scope": "openid profile email",
    "oauth_endpoint_auth_style": "header",
    "connection_name": "oauth-api-dev",
    "connect_timeout": "5s",
    "call_timeout": "10s",
    "trust_level": "untrusted",
}
if ready:
    config["catalog_id"] = catalog_id
body = {
    "config": config,
    "description": "Dev fixture: api-test (9282) via authorization_code OAuth against Keycloak (realm mcp-platform). Click Connect to authorize.",
}
print(json.dumps(body))
')
OAUTH_API_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$OAUTH_API_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/oauth-api-dev || true)
if [ "$OAUTH_API_HTTP" = "200" ] || [ "$OAUTH_API_HTTP" = "201" ]; then
  ok "oauth-api-dev connection registered (kind=api, authorization_code, IdP :9180)"
else
  echo -e "  ${YELLOW}⚠${NC} oauth-api-dev connection register returned HTTP $OAUTH_API_HTTP"
fi

echo ""

# ─── Warm up API Gateway metrics ────────────────────────────────────
#
# The admin Dashboard's "API Gateway" tab reads apigateway_inbound_*
# metrics from Prometheus via the platform's PromQL proxy. With no
# traffic those metrics do not exist and the tab is empty, so the view
# cannot be exercised locally. The view breaks traffic down by
# connection, so a single connection is not a useful demo: register a few
# extra demo connections (all backed by the api-test fixture, sharing its
# catalog so operation_id resolves) and drive weighted traffic across all
# of them with varied endpoints, methods, and a slice of 4xx. Then keep a
# light trickle going so the request-rate timeseries stays live. Gateway
# calls are event_kind apigateway_invoke, so they do NOT pollute the MCP
# tab. Generic vendor names, not real integrations. Best-effort: failures
# never block startup.
echo -e "${BOLD}Warming up API Gateway metrics${NC}"

# Register extra demo api connections so the per-connection breakdown is
# meaningful. They reuse the api-test fixture's URL, key, and catalog.
reg_demo_api() {
  local name="$1" display="$2" body code
  body=$(APITEST_CATALOG_READY="$APITEST_CATALOG_READY" APITEST_CATALOG_ID="$APITEST_CATALOG_ID" \
    APITEST_DEV_KEY_VAL="$APITEST_DEV_KEY_VAL" NAME="$name" DISPLAY="$display" python3 -c '
import json, os
ready = os.environ.get("APITEST_CATALOG_READY", "0") == "1"
cfg = {
    "base_url": "http://localhost:9282",
    "auth_mode": "api_key",
    "credential": os.environ.get("APITEST_DEV_KEY_VAL", ""),
    "api_key_placement": "header",
    "api_key_header": "X-API-Key",
    "connection_name": os.environ["NAME"],
    "connect_timeout": "5s",
    "call_timeout": "10s",
    "trust_level": "untrusted",
}
if ready:
    cfg["catalog_id"] = os.environ.get("APITEST_CATALOG_ID", "")
print(json.dumps({"config": cfg, "description": "Dev demo: %s (api-test fixture) for API Gateway observability" % os.environ["DISPLAY"]}))
')
  code=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
    -H "X-API-Key: acme-dev-key-2024" -H "Content-Type: application/json" \
    -d "$body" "http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/$name" || true)
  case "$code" in
    200|201) ok "demo connection '$name' registered" ;;
    *) echo -e "  ${YELLOW}⚠${NC} demo connection '$name' register returned HTTP $code" ;;
  esac
}
reg_demo_api salesforce Salesforce
reg_demo_api stripe Stripe
reg_demo_api github GitHub

GW_CONNS=(api-test-fixture salesforce stripe github)

gw() { # conn method path [bodyjson]
  curl -s --max-time 5 -o /dev/null -X POST \
    -H "X-API-Key: acme-dev-key-2024" -H "Content-Type: application/json" \
    -d "{\"method\":\"$2\",\"path\":\"$3\"${4:+,\"body\":$4}}" \
    "http://localhost:$DEV_API_PORT/api/v1/gateway/$1/invoke" 2>/dev/null || true
}
gw_bad() { # conn -> malformed body, shim returns 400 (status_class 4xx)
  curl -s --max-time 5 -o /dev/null -X POST \
    -H "X-API-Key: acme-dev-key-2024" -H "Content-Type: application/json" \
    -d 'not-json' "http://localhost:$DEV_API_PORT/api/v1/gateway/$1/invoke" 2>/dev/null || true
}
gw_burst() { # conn
  gw "$1" GET /v1/whoami;  gw "$1" GET /v1/headers;    gw "$1" GET /v1/fixed/demo
  gw "$1" GET /v1/lorem;   gw "$1" GET /v1/status/200; gw "$1" GET /v1/status/200
  gw "$1" GET /v1/slow;    gw "$1" GET /v1/flaky;      gw "$1" POST /v1/echo '{"hello":"world"}'
}

# HasConnection is a live lookup, but a connection added via the admin API
# is not in the metrics clamp set the instant the PUT returns. Probe each
# with a real invoke until it answers 200 so the burst is not dropped.
#
# The whole warm-up (probe + weighted bursts + error samples) runs in the
# background: a slow or unreachable fixture must never delay the "ready"
# banner that tells the operator how to log in. Tracked in PIDS so the
# exit trap stops it. Every curl is bounded by --max-time (see gw/gw_bad).
(
  for c in "${GW_CONNS[@]}"; do
    for _ in $(seq 1 10); do
      code=$(curl -s --max-time 5 -o /dev/null -w "%{http_code}" -X POST \
        -H "X-API-Key: acme-dev-key-2024" -H "Content-Type: application/json" \
        -d '{"method":"GET","path":"/v1/whoami"}' \
        "http://localhost:$DEV_API_PORT/api/v1/gateway/$c/invoke" 2>/dev/null || true)
      [ "$code" = "200" ] && break
      sleep 1
    done
  done

  # Weighted volume (parallel) so "top connections" has a clear ranking.
  for _ in 1 2 3 4 5 6; do gw_burst salesforce; done &
  for _ in 1 2 3 4;       do gw_burst stripe; done &
  for _ in 1 2 3;         do gw_burst github; done &
  for _ in 1 2;           do gw_burst api-test-fixture; done &
  wait
  for c in "${GW_CONNS[@]}"; do for _ in 1 2 3; do gw_bad "$c"; done; done
) &
PIDS+=($!)
ok "API Gateway warm-up running in the background"

# Light continuous trickle across all connections so the request-rate
# timeseries stays live. Registered in PIDS so the exit trap stops it.
(
  while true; do
    sleep 12
    for c in "${GW_CONNS[@]}"; do
      gw "$c" GET /v1/whoami
      gw "$c" GET /v1/status/200
    done
    gw_bad salesforce
  done
) &
PIDS+=($!)
ok "API Gateway trickle running (every 12s); open Dashboard then API Gateway"

echo ""

# ─── Start Vite dev server ──────────────────────────────────────────

echo -e "${BOLD}Starting Vite UI${NC}"
# VITE_API_TARGET points Vite's /api and /portal/auth proxies at the (possibly
# relocated) Go server. Vite itself stays on :5173 so the Keycloak realm's
# OIDC redirect URIs (localhost:5173) keep matching regardless of the API port.
(cd ui && VITE_API_TARGET="http://localhost:$DEV_API_PORT" npm run dev -- --clearScreen false 2>&1) &
PIDS+=($!)

# Wait for Vite
wait_ready "The Vite dev server" "" probe_ok http://localhost:5173/portal/ || fail "Vite dev server did not start"
ok "Vite UI ready on :5173 (${WAITED}s)"

echo ""

# ─── Ready ──────────────────────────────────────────────────────────

echo -e "${BOLD}${GREEN}══════════════════════════════════════════${NC}"
echo -e "${BOLD}${GREEN}  Development environment ready${NC}"
echo -e "${BOLD}${GREEN}══════════════════════════════════════════${NC}"
echo ""
echo -e "  Portal UI:        ${CYAN}http://localhost:5173/portal/${NC}"
echo -e "  Go API:           ${CYAN}http://localhost:$DEV_API_PORT${NC}"
if [ "$DEV_REPLICAS" = 2 ]; then
  echo -e "  Second replica:   ${CYAN}http://localhost:$DEV_API_PORT_B${NC}"
  echo -e "  Replica proxy:    ${CYAN}http://localhost:$DEV_PROXY_PORT${NC}  (round robin, no affinity; make acceptance connects here)"
fi
echo -e "  Postgres:         ${CYAN}localhost:$DEV_PG_PORT${NC} (platform / platform_secret, db mcp_platform)"
echo -e "  S3 (SeaweedFS):   ${CYAN}http://localhost:$DEV_S3_PORT${NC}"
echo -e "  S3 (SeaweedFS TLS): ${CYAN}https://localhost:$DEV_S3_TLS_PORT${NC}  (managed resources)"
echo -e "  API Key:          ${CYAN}acme-dev-key-2024${NC}"
if [ "$DEV_OFFSET" != 0 ]; then
  echo -e "  ${YELLOW}Ports relocated +$DEV_OFFSET${NC} (5432/8080/9000/11434 were busy) — coexisting with your other stacks."
fi
echo -e "  Metrics:          ${CYAN}http://localhost:9464/metrics${NC} (scraped by Prometheus)"
echo -e "  Prometheus:       ${CYAN}http://localhost:9091${NC}"
echo ""
echo -e "  ${BOLD}API Gateway activity tab${NC} (admin Dashboard)"
echo -e "  Invoke an ${BOLD}api_*${NC} tool against ${BOLD}api-test-fixture${NC}, then watch"
echo -e "  ${CYAN}Dashboard → API Gateway${NC} populate (allow a few seconds for the scrape)."
echo ""
echo -e "  ${BOLD}OIDC operator login (Keycloak)${NC}"
echo -e "  Issuer:           ${CYAN}http://localhost:9090/realms/mcp-platform${NC}"
echo -e "  Admin console:    ${CYAN}http://localhost:9090/admin${NC} (admin / admin)"
echo -e "  Test users:       ${CYAN}admin@example.com / admin-password${NC} (dp_admin)"
echo -e "                    ${CYAN}analyst@example.com / analyst-password${NC} (dp_analyst)"
echo ""
echo -e "  ${BOLD}Pre-wired upstream fixtures${NC}"
echo -e "  dev-mock (MCP):   ${CYAN}http://localhost:9181/mcp${NC} (echo, add, now)"
echo -e "                    ${CYAN}OAuth at http://localhost:9180${NC}"
echo -e "  mcp-test (MCP):   ${CYAN}http://localhost:9281/${NC}  portal: ${CYAN}http://localhost:9281/portal/${NC}"
echo -e "                    ${CYAN}API key: $MCPTEST_DEV_KEY_VAL${NC}"
echo -e "  api-test (HTTP):  ${CYAN}http://localhost:9282/v1${NC}  portal: ${CYAN}http://localhost:9282/portal/${NC}"
echo -e "                    ${CYAN}API key: $APITEST_DEV_KEY_VAL${NC}"
echo -e "  graphql fixture:  ${CYAN}http://localhost:9286/graphql${NC} (PostGraphile over gql_fixture)"
echo -e "  caldav server:    ${CYAN}http://localhost:${DEV_RADICALE_PORT:-5232}/${NC} (Radicale, dana / calendar-pw)"
echo -e "  imap server:      ${CYAN}imaps://localhost:${DEV_IMAPS_PORT:-9993}${NC} (Dovecot, platform / app-password)"
echo -e "  file scanner:     ${CYAN}localhost:${DEV_CLAMD_PORT:-3310}${NC} (clamd, the EICAR test signature only)"
echo -e "  mailpit (SMTP):   ${CYAN}http://localhost:${DEV_MAILPIT_HTTP_PORT:-8025}${NC} — every email the platform sends lands here"
echo -e "  mattermost:       ${CYAN}http://localhost:${DEV_MATTERMOST_PORT:-8065}${NC} — admin@example.com / Dev-Password-1"

# Point the deployment's mail server at mailpit, and register the api
# connection a mattermost notification channel delivers through (#1720).
#
# Both go through the admin API rather than an INSERT: the SMTP password is
# encrypted at rest by the platform's FieldEncryptor, and a connection's
# credential the same way, so a row written behind the platform's back is a row
# it cannot decrypt.
info "Configuring notifications (mailpit SMTP + mattermost channel upstream)..."
SMTP_BODY=$(printf '{"enabled":true,"host":"127.0.0.1","port":%s,"from":"platform@example.com","from_name":"ACME Data Platform","tls_mode":"none"}' "${DEV_MAILPIT_SMTP_PORT:-1025}")
SMTP_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$SMTP_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/settings/smtp || true)
if [ "$SMTP_HTTP" = "200" ]; then
  ok "SMTP points at mailpit (read it at http://localhost:${DEV_MAILPIT_HTTP_PORT:-8025})"
else
  echo -e "  ${YELLOW}⚠${NC} SMTP settings returned HTTP $SMTP_HTTP — admin API may not be ready"
fi

# The mattermost fixture's token, written by dev/seed-mattermost.sh. Absent
# when that server is not running, in which case the chat channel is skipped
# and the email one still works.
if [ -f dev/.mattermost-env ]; then
  # shellcheck source=/dev/null
  . dev/.mattermost-env
  MM_CONN_BODY=$(MM_URL="$MATTERMOST_URL" MM_TOKEN="$MATTERMOST_TOKEN" python3 -c '
import json, os
print(json.dumps({
    "config": {
        "base_url": os.environ["MM_URL"],
        "auth_mode": "bearer",
        "credential": os.environ["MM_TOKEN"],
        "connection_name": "mattermost-dev",
        "connect_timeout": "5s",
        "call_timeout": "10s",
    },
    "description": "Dev fixture: the Mattermost a notification channel posts to (#1720)",
}))')
  MM_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
    -H "X-API-Key: acme-dev-key-2024" \
    -H "Content-Type: application/json" \
    -d "$MM_CONN_BODY" \
    http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/mattermost-dev || true)
  if [ "$MM_HTTP" = "200" ] || [ "$MM_HTTP" = "201" ]; then
    CH_BODY=$(MM_CHANNEL="$MATTERMOST_CHANNEL_ID" python3 -c '
import json, os
print(json.dumps({
    "kind": "mattermost",
    "description": "Dev fixture: the ops-alerts channel on the dev Mattermost",
    "enabled": True,
    "connection": "mattermost-dev",
    "target": os.environ["MM_CHANNEL"],
    "mode": "immediate",
}))')
    curl -s -o /dev/null -X PUT \
      -H "X-API-Key: acme-dev-key-2024" \
      -H "Content-Type: application/json" \
      -d "$CH_BODY" \
      http://localhost:$DEV_API_PORT/api/v1/admin/notification-channels/ops-alerts || true
    ok "mattermost-dev connection + 'ops-alerts' channel registered"
  else
    echo -e "  ${YELLOW}⚠${NC} mattermost-dev connection register returned HTTP $MM_HTTP"
  fi
fi

# The Storage page reads the dev SeaweedFS cluster's disks (#2148): the master,
# and the volume server at its published port, since the master lists it at an
# address only the container network reaches. Only the seaweedfs field is
# sent, so a budget or threshold set in the portal is kept across restarts.
STORAGE_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "{\"seaweedfs\":{\"master_url\":\"http://localhost:$DEV_SEAWEEDFS_MASTER_PORT\",\"volume_urls\":[\"http://localhost:$DEV_SEAWEEDFS_VOLUME_PORT\"]}}" \
  http://localhost:$DEV_API_PORT/api/v1/admin/settings/storage || true)
if [ "$STORAGE_HTTP" = "200" ]; then
  ok "Storage settings name the dev SeaweedFS cluster"
else
  echo -e "  ${YELLOW}⚠${NC} storage settings returned HTTP $STORAGE_HTTP"
fi

# A Slack channel when the developer has put their own workspace's bot token
# in dev/.slack-env (gitignored): SLACK_TEST_BOT_TOKEN and
# SLACK_TEST_CHANNEL_ID. No Slack fixture can run locally, so without the file
# there is no slack-dev channel (#1824).
if [ -f dev/.slack-env ]; then
  # shellcheck source=/dev/null
  . dev/.slack-env
  SLACK_CONN_BODY=$(SLACK_TOKEN="$SLACK_TEST_BOT_TOKEN" python3 -c '
import json, os
print(json.dumps({
    "config": {
        "base_url": "https://slack.com/api",
        "auth_mode": "bearer",
        "credential": os.environ["SLACK_TOKEN"],
        "connection_name": "slack-dev",
        "connect_timeout": "5s",
        "call_timeout": "20s",
    },
    "description": "Dev: a Slack workspace of your own, from dev/.slack-env (#1824)",
}))')
  SLACK_HTTP=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
    -H "X-API-Key: acme-dev-key-2024" \
    -H "Content-Type: application/json" \
    -d "$SLACK_CONN_BODY" \
    http://localhost:$DEV_API_PORT/api/v1/admin/connection-instances/api/slack-dev || true)
  if [ "$SLACK_HTTP" = "200" ] || [ "$SLACK_HTTP" = "201" ]; then
    SLACK_CH_BODY=$(SLACK_CHANNEL="$SLACK_TEST_CHANNEL_ID" python3 -c '
import json, os
print(json.dumps({
    "kind": "slack",
    "description": "Dev: a channel in a Slack workspace of your own",
    "enabled": True,
    "connection": "slack-dev",
    "target": os.environ["SLACK_CHANNEL"],
    "mode": "immediate",
}))')
    curl -s -o /dev/null -X PUT \
      -H "X-API-Key: acme-dev-key-2024" \
      -H "Content-Type: application/json" \
      -d "$SLACK_CH_BODY" \
      http://localhost:$DEV_API_PORT/api/v1/admin/notification-channels/slack-dev || true
    ok "'slack-dev' notification channel registered (dev/.slack-env)"
  else
    echo -e "  ${YELLOW}⚠${NC} slack-dev connection register returned HTTP $SLACK_HTTP"
  fi
fi

# An email channel needs no connection, so it exists wherever SMTP does.
EMAIL_CH_BODY='{"kind":"email","description":"Dev fixture: the operations mailing list","enabled":true,"recipients":["ops@example.com"],"mode":"immediate"}'
curl -s -o /dev/null -X PUT \
  -H "X-API-Key: acme-dev-key-2024" \
  -H "Content-Type: application/json" \
  -d "$EMAIL_CH_BODY" \
  http://localhost:$DEV_API_PORT/api/v1/admin/notification-channels/ops-email || true
ok "'ops-email' notification channel registered"

echo ""
echo -e "  ${BOLD}Pre-wired OAuth authorization_code fixtures${NC}"
echo -e "  ${CYAN}Portal → Settings → Connections${NC} — click ${BOLD}Connect${NC} on either to test the browser flow:"
echo -e "    • ${BOLD}oauth-mcp-dev${NC}  (kind=mcp, MCP fixture, IdP=Keycloak)"
echo -e "    • ${BOLD}oauth-api-dev${NC}  (kind=api, api-test fixture, IdP=Keycloak)"
echo ""
echo -e "  Go files  → air rebuilds automatically"
echo -e "  UI files  → Vite hot-reloads automatically"
echo ""
echo -e "  Scrolled away? Re-print the login any time with ${BOLD}make dev-info${NC}"
echo ""
# Ready: the start's events are kept in the file, and recording stops.
kill "$EVENTS_PID" 2>/dev/null || true
# The whole start's seconds, which runs with and without DEV_JVM_LAST are
# compared by (#2857).
echo -e "  Stack started in ${SECONDS}s${DEV_JVM_LAST:+ (DEV_JVM_LAST=1)}."
echo -e "  Press ${BOLD}Ctrl-C${NC} to stop all services."
echo ""

# Keep running until interrupted
wait
