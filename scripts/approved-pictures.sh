#!/usr/bin/env bash
# approved-pictures.sh -- compare the portal with the pictures that were
# approved as its mockups (#3741).
#
# ui/e2e/approved/states.ts lists the states: a page, what is pressed on it, and
# the picture approved for it at 1440 and at 390 pixels. This starts the portal
# over its made-up data and opens every state in the browser image below, so a
# developer's machine and CI draw the same picture. A page that differs fails,
# and ui/test-results/approved holds the approved picture, the page and the
# difference.
#
# Arguments go to Playwright: `--shard=1/4`, `-g 3724`. New pictures, for an
# approval, are made with `--update-snapshots=missing`; without an argument
# that names one, a state that has no picture fails.
#
# Environment: APPROVED_PORT (default 5291).
set -euo pipefail

cd "$(dirname "$0")/../ui"

# The version is the one in ui/package.json; the digest is its amd64 image,
# which is what the runners are. Another processor draws letters differently.
IMAGE="mcr.microsoft.com/playwright:v1.66.1-noble@sha256:6e4815b5ff11cda4a541946976a4d75be8ad3aa034198628327e1e251067d79e"
PORT="${APPROVED_PORT:-5291}"

if curl -s -o /dev/null -m 2 "http://127.0.0.1:$PORT/"; then
  echo "approved-pictures: port $PORT is in use; name a free one in APPROVED_PORT." >&2
  exit 2
fi

mkdir -p test-results
VITE_API_TARGET=http://127.0.0.1:9 VITE_MSW=true VITE_MOCKUPS=true \
  node --no-turbo-fast-api-calls node_modules/vite/bin/vite.js --bypass-lock --port "$PORT" --strictPort --host 127.0.0.1 > test-results/approved-portal.log 2>&1 &
portal=$!
trap 'kill "$portal" 2> /dev/null || true' EXIT

for _ in $(seq 1 60); do
  curl -sf -o /dev/null -m 2 "http://127.0.0.1:$PORT/portal/" && break
  kill -0 "$portal" 2> /dev/null || break
  sleep 1
done
curl -sf -o /dev/null -m 5 "http://127.0.0.1:$PORT/portal/" || {
  echo "approved-pictures: the portal did not start:" >&2
  tail -n 20 test-results/approved-portal.log >&2
  exit 1
}

# On Linux the container shares the host's network. Docker on a Mac runs in a
# virtual machine, and reaches the host by name.
network=(--network host)
if [ "$(uname -s)" != Linux ]; then
  network=(-e E2E_HOST=host.docker.internal)
fi

case " $* " in *" --update-snapshots"*) ;; *) set -- "$@" --update-snapshots=none ;; esac
docker run --rm --ipc=host --platform linux/amd64 --user "$(id -u):$(id -g)" "${network[@]}" \
  -e HOME=/tmp -e CI="${CI:-}" -e E2E_PORT="$PORT" -v "$PWD":/ui -w /ui "$IMAGE" \
  npx playwright test --config e2e/approved/playwright.config.ts "$@"
