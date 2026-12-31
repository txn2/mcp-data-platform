#!/usr/bin/env bash
# release-acceptance.sh -- run the acceptance suite for `make verify-release`
# against the dev stack, starting one when none answers (#1969).
#
# verify-release runs `verify` and then the acceptance suite. verify's
# frontend-e2e once wanted port 5173 for its MSW server and the acceptance
# suite wants a running `make dev`, so with the stack up the first refused and
# with it down the second failed. frontend-e2e now defaults to 5273, a port
# `make dev` never takes (#2523); this covers the other half.
#
# The live-stack Playwright suite (frontend-e2e-public-viewer) runs after it
# against the same stack. It is the one browser suite served by the Go binary
# rather than the Vite dev server, so it is the one that loads a portal page
# through internal/ui. Nothing ran it, and v1.147.0 shipped every asset URL
# answering 404 with its "renders a portal asset by range" failing (#2205,
# #2206).
#
# A platform already answering is used as it is and left running: it is the
# caller's stack. With none, dev/start.sh is started in the background, the
# suite runs once it reports ready, and the stack it started is stopped on the
# way out, pass or fail: start.sh's own exit trap, then `make dev-stop`, which
# also stops what that trap misses (Vite under its subshell, the second
# replica's containers). The volumes are kept.
#
# ACCEPTANCE_ENV names an environment in test/acceptance/environments.txt
# (#2219): the stack it starts is given that environment's variables, the
# services the environment lists are started beside it once it is ready
# (scripts/acceptance-services.sh), and the run is that environment's criteria
# alone. The live-stack Playwright suite runs with the plain stack only.
#
# ACCEPTANCE_SMOKE=1 runs `make dev-smoke` against the stack before the
# criteria: one call through each service the stack runs, which says which
# service did not come up in under a minute (#2274).
#
# ACCEPTANCE_TICKETS=<n>,<n> runs those tickets' criteria alone and not the
# browser suite.
#
# ACCEPTANCE_PLAN=<file> and ACCEPTANCE_GROUP=<name> run one group of a plan
# (scripts/acceptance-plan.py, #3726), each criterion ACCEPTANCE_COUNT times,
# and the browser suite only with ACCEPTANCE_VIEWER=1.
#
# ACCEPTANCE_STRESS=<-run pattern> runs those criteria alone,
# ACCEPTANCE_STRESS_COUNT times each, with stress-ng loading every CPU beside
# the stack (.github/workflows/acceptance-stress.yml, #2857).
# ACCEPTANCE_START_ONLY=1 starts the stack and runs nothing, which is how the
# start order is measured (DEV_JVM_LAST).
#
# Environment: MCP_BASE_URL (as `make acceptance` reads it), ISSUE,
# ACCEPTANCE_ENV, ACCEPTANCE_PLAN, ACCEPTANCE_GROUP and ACCEPTANCE_TICKETS (passed through), ACCEPTANCE_SMOKE, RELEASE_DEV_TIMEOUT seconds to wait for the
# stack (default 900), RELEASE_INDEX_DRAIN_TIMEOUT seconds to wait for a fresh
# stack's first index pass (default 1800).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
LOG_DIR="build/release"
LOG="$LOG_DIR/dev-stack.log"
# The container events of the stack's start (#3134), uploaded with the logs.
export DEV_EVENTS_LOG="$LOG_DIR/docker-events.log"
READY="Press Ctrl-C to stop all services."
TIMEOUT="${RELEASE_DEV_TIMEOUT:-900}"
ACCEPTANCE_ENV="${ACCEPTANCE_ENV:-}"
export ACCEPTANCE_ENV

# The environment's variables reach the stack start.sh starts; an unknown
# environment stops here, naming the known ones.
env_vars="$(python3 scripts/acceptance-env.py vars "$ACCEPTANCE_ENV")"
services="$(python3 scripts/acceptance-env.py services "$ACCEPTANCE_ENV")"
for assignment in $env_vars; do
  export "${assignment?}"
done

# run_suite runs the environment's criteria (one group of them under
# ACCEPTANCE_PLAN), and with the plain stack the live-stack browser suite
# after them, in the group the plan gives it to. That suite runs when a
# criterion failed too, so one run says everything that is wrong, and what it
# answered is kept for the ledger.
run_suite() {
  if [ "${ACCEPTANCE_START_ONLY:-}" = 1 ]; then
    echo "release-acceptance: ACCEPTANCE_START_ONLY: the stack started; no criteria run."
    return 0
  fi
  if [ -n "${ACCEPTANCE_STRESS:-}" ]; then
    run_under_load
    return
  fi
  if [ "${ACCEPTANCE_SMOKE:-}" = 1 ]; then
    make --no-print-directory dev-smoke
  fi
  local rc=0
  make --no-print-directory acceptance || rc=$?
  if [ -n "${ACCEPTANCE_TICKETS:-}" ] || { [ -n "$ACCEPTANCE_ENV" ] && [ "$ACCEPTANCE_ENV" != dev ]; }; then
    return "$rc"
  fi
  if [ -n "${ACCEPTANCE_PLAN:-}" ] && [ "${ACCEPTANCE_VIEWER:-}" != 1 ]; then
    return "$rc"
  fi
  if make --no-print-directory frontend-e2e-public-viewer; then
    mkdir -p build && echo passed > build/viewer-suite.txt
  else
    rc=1
  fi
  return "$rc"
}

# run_under_load runs the criteria ACCEPTANCE_STRESS names (a -run pattern)
# ACCEPTANCE_STRESS_COUNT times each (default 10) with stress-ng holding every
# CPU of the host busy beside the stack: #2857's proof that a hardened
# criterion holds on a loaded runner. The verbose output names each run.
run_under_load() {
  local workers stress rc=0
  workers="$(getconf _NPROCESSORS_ONLN)"
  stress-ng --cpu "$workers" --cpu-load "${ACCEPTANCE_STRESS_LOAD:-100}" --timeout 0 > "$LOG_DIR/stress-ng.log" 2>&1 &
  stress=$!
  echo "release-acceptance: stress-ng holds $workers CPUs at ${ACCEPTANCE_STRESS_LOAD:-100}% beside the stack; running $ACCEPTANCE_STRESS ${ACCEPTANCE_STRESS_COUNT:-10} times each."
  set -a
  # shellcheck disable=SC1091
  [ -f dev/.dev-ports.env ] && . ./dev/.dev-ports.env
  set +a
  go test -count="${ACCEPTANCE_STRESS_COUNT:-10}" -timeout 240m -tags=integration ./test/acceptance/ -v -run "$ACCEPTANCE_STRESS" || rc=$?
  kill "$stress" 2> /dev/null || true
  wait "$stress" 2> /dev/null || true
  return "$rc"
}

platform_url() {
  set -a
  # shellcheck disable=SC1091
  [ -f dev/.dev-ports.env ] && . ./dev/.dev-ports.env
  set +a
  echo "${MCP_BASE_URL:-http://localhost:${DEV_PROXY_PORT:-${DEV_API_PORT:-8080}}}"
}

answers() {
  curl -sf -m 5 "$(platform_url)/healthz" > /dev/null 2>&1
}

if answers; then
  echo "release-acceptance: a platform answers at $(platform_url); running the suite against it and leaving it up."
  run_suite
  exit 0
fi

mkdir -p "$LOG_DIR"
# verify's embed-clean leaves the portal and content-viewer embed directories
# empty, and the binary start.sh compiles serves what they hold, so the build
# is embedded first: the portal criteria and the live-stack suite read pages
# the binary serves.
echo "release-acceptance: building the portal the binary embeds (log: $LOG_DIR/frontend-build.log)."
make --no-print-directory frontend-build > "$LOG_DIR/frontend-build.log" 2>&1 || {
  echo "FAIL release-acceptance: make frontend-build failed. Last lines of $LOG_DIR/frontend-build.log:" >&2
  tail -n 30 "$LOG_DIR/frontend-build.log" >&2
  exit 1
}
echo "release-acceptance: no platform answers at $(platform_url); starting the dev stack (log: $LOG)."
# The criteria search and embed, so a stack without the embedding model fails
# to start rather than failing them one by one (#2349).
DEV_REQUIRE_EMBEDDER=1 bash dev/start.sh > "$LOG" 2>&1 &
DEV_PID=$!

# save_stack_state writes what every container of the stack was doing:
# `docker compose ps -a` and each container's whole log, into $LOG_DIR, which
# the nightly uploads (#2857). #2856's group failed waiting for SeaweedFS and
# the artifact held no word from SeaweedFS itself.
save_stack_state() {
  mkdir -p "$LOG_DIR/containers"
  docker compose -f dev/docker-compose.yml ps -a > "$LOG_DIR/compose-ps.txt" 2>&1 || true
  docker ps -a --format '{{.Names}}\t{{.Status}}\t{{.Image}}' > "$LOG_DIR/docker-ps.txt" 2>&1 || true
  for name in $(docker ps -a --format '{{.Names}}' 2> /dev/null); do
    docker logs --timestamps "$name" > "$LOG_DIR/containers/$name.log" 2>&1 || true
  done
  echo "release-acceptance: the stack's state is in $LOG_DIR/compose-ps.txt and every container's log in $LOG_DIR/containers/."
}

stop_stack() {
  local status=$?
  # A stack that did not start, or a suite that failed, keeps the state of
  # every container before anything is stopped.
  if [ "$status" -ne 0 ]; then
    save_stack_state
  fi
  for service in $services; do
    bash scripts/acceptance-services.sh down "$service" > "$LOG_DIR/$service-down.log" 2>&1 || true
  done
  echo "release-acceptance: stopping the dev stack it started (data kept)."
  kill -TERM "$DEV_PID" 2> /dev/null || true
  wait "$DEV_PID" 2> /dev/null || true
  make --no-print-directory dev-stop > "$LOG_DIR/dev-stop.log" 2>&1 || true
  # Each replica's own output and the mocks' (dev/start.sh writes them under
  # /tmp), kept beside the stack's log: a request that hung or ran slow is
  # named there by route and duration, and nowhere else.
  cp /tmp/mcp-dev-*.log "$LOG_DIR"/ 2> /dev/null || true
}
trap stop_stack EXIT
trap 'exit 130' INT TERM

# start.sh colours its output, so the ready line is matched with the colour
# codes taken out.
ready() {
  sed $'s/\x1b\[[0-9;]*m//g' "$LOG" 2> /dev/null | grep -qF "$READY"
}

waited=0
until ready; do
  if ! kill -0 "$DEV_PID" 2> /dev/null; then
    echo "FAIL release-acceptance: the dev stack exited before it was ready. Last lines of $LOG:" >&2
    tail -n 30 "$LOG" >&2
    exit 1
  fi
  if [ "$waited" -ge "$TIMEOUT" ]; then
    echo "FAIL release-acceptance: the dev stack was not ready after ${TIMEOUT}s. Last lines of $LOG:" >&2
    tail -n 30 "$LOG" >&2
    exit 1
  fi
  sleep 5
  waited=$((waited + 5))
done

echo "release-acceptance: dev stack ready at $(platform_url) after ${waited}s."
for service in $services; do
  echo "release-acceptance: starting $service beside the stack (log: $LOG_DIR/$service.log)."
  bash scripts/acceptance-services.sh up "$service" > "$LOG_DIR/$service.log" 2>&1 || {
    echo "FAIL release-acceptance: $service did not start. Last lines of $LOG_DIR/$service.log:" >&2
    tail -n 30 "$LOG_DIR/$service.log" >&2
    exit 1
  }
  for assignment in $(bash scripts/acceptance-services.sh env "$service"); do
    export "${assignment?}"
  done
done

# A stack started on new volumes indexes everything it seeded at once, and a
# criterion waiting on the index job of a file it just wrote waits behind all
# of it: on a CPU-only runner that took longer than the criterion waits
# (#2276). The criteria start once the first pass has drained, or after
# RELEASE_INDEX_DRAIN_TIMEOUT seconds (default 1800), saying so. Ten minutes
# was not enough: the same suite drained in under ten on some runners and left
# 530 and 1048 jobs on others, whose criteria then searched for what was not
# indexed yet (#2284). The nightly job's 100 minutes hold the stack's start, a
# full wait and the criteria.
pending=""
drain_waits=$(( ${RELEASE_INDEX_DRAIN_TIMEOUT:-1800} / 5 ))
for _ in $(seq 1 "$drain_waits"); do
  pending="$(docker exec acme-dev-postgres psql -U platform -d mcp_platform -tAc \
    "SELECT count(*) FROM index_jobs WHERE status IN ('pending', 'running')" 2> /dev/null || true)"
  [ "$pending" = 0 ] && break
  sleep 5
done
echo "release-acceptance: index jobs pending or running before the criteria: ${pending:-unknown} (waited up to ${RELEASE_INDEX_DRAIN_TIMEOUT:-1800}s)."
run_suite
