#!/usr/bin/env bash
# dev-embed.sh: build the portal the server embeds when the embed is empty (#2548).
#
# make verify's embed-clean empties internal/ui/dist and
# internal/contentviewer/dist, as a clean CI checkout has them. A dev server
# compiled after that embeds no tile page, so it draws no tile, and
# dev-smoke's tile check waited 45 seconds and failed without naming why.
# make dev runs this before it compiles the server, and air runs it before each
# rebuild, so the stack is never built from an empty embed. With both builds in
# place it does nothing.
#
# make dev also sets DEV_EMBED_FRESH=1, which rebuilds an embed older than the
# portal's sources: the browser criteria open the portal the server embeds, so a
# stack started after a UI change otherwise serves the portal from before it
# (#3049). air does not set it, so a Go edit never waits for a portal build.
set -euo pipefail

ui=internal/ui/dist/index.html
viewer=internal/contentviewer/dist/.vite/manifest.json
missing=()
check() {
  missing=()
  [ -f "$ui" ] || missing+=("$ui")
  [ -f "$viewer" ] || missing+=("$viewer")
  if [ ${#missing[@]} -eq 0 ] && [ -n "${DEV_EMBED_FRESH:-}" ] && [ -d ui/src ] &&
    [ -n "$(find ui/src ui/index.html ui/package-lock.json -type f -newer "$ui" -print -quit 2>/dev/null)" ]; then
    missing+=("a portal built since ui/ last changed")
  fi
}
check
[ ${#missing[@]} -eq 0 ] && exit 0

# Both replicas' air rebuild at once after one edit, and frontend-build starts
# with npm ci: two at a time delete each other's ui/node_modules (and anything
# reading it). One builds; the other waits, then finds the embed built. The lock
# is a file the shell itself makes only where there is none (noclobber): mkdir
# of uutils coreutils 0.10, Ubuntu 26.04's, can succeed for both of two callers.
mkdir -p build
lock=build/dev-embed.lock
waited=0
until (set -o noclobber; : > "$lock") 2>/dev/null; do
  if [ "$waited" -ge "${DEV_EMBED_LOCK_WAIT:-900}" ]; then
    echo "dev-embed: another build has held $lock for ${waited}s; remove it if no build is running" >&2
    exit 1
  fi
  sleep 1
  waited=$((waited + 1))
done
trap 'rm -f "$lock"' EXIT
check
[ ${#missing[@]} -eq 0 ] && exit 0

log=build/dev-embed.log
echo "dev-embed: ${missing[*]} missing (make verify's embed-clean empties the embed); building the portal and the tile page (make frontend-build, log: $log)..."
if ! "${MAKE:-make}" --no-print-directory frontend-build > "$log" 2>&1; then
  echo "dev-embed: make frontend-build failed; the last lines of $log:" >&2
  tail -n 30 "$log" >&2
  exit 1
fi
echo "dev-embed: built"
