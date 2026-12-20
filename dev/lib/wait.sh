#!/usr/bin/env bash
# Sourced by dev/start.sh: the one wait every service the dev stack starts is
# waited for through (#2857). test/gates/devwait_test.go runs it against a
# stand-in docker.
#
# shellcheck disable=SC2034 # WAITED is read by the script that sources this.

RED="${RED:-\033[0;31m}"
NC="${NC:-\033[0m}"

# One bound for every service the stack waits on. Each wait had its own literal
# (30, 60 or 120 seconds), and on a loaded CI runner the 30-second SeaweedFS
# wait gave up while Keycloak, Trino and Mattermost took every core starting
# beside it (#2856). DEV_WAIT_TIMEOUT overrides it.
DEV_WAIT_TIMEOUT="${DEV_WAIT_TIMEOUT:-240}"

# bounded SECONDS COMMAND... runs a command and stops it after SECONDS, so a
# probe against a paused container (which accepts the connection and never
# answers) cannot hold a wait past its bound. macOS has no timeout(1).
#
# The timer is ended with KILL. A subshell holds its parent's traps until bash
# resets them, so a TERM sent as soon as it started, which is when a probe that
# is refused at once returns, ran start.sh's cleanup in the timer: every
# container was stopped and the wait never returned (#3190).
bounded() {
  local secs="$1" pid killer rc
  shift
  "$@" &
  pid=$!
  (sleep "$secs" && kill "$pid" 2> /dev/null) > /dev/null 2>&1 &
  killer=$!
  rc=0
  wait "$pid" || rc=$?
  kill -KILL "$killer" 2> /dev/null || true
  wait "$killer" 2> /dev/null || true
  return "$rc"
}

# wait_ready NAME SOURCE PROBE... waits until PROBE succeeds, for at most
# DEV_WAIT_TIMEOUT seconds, and sets WAITED to the seconds it took. SOURCE is
# the container that runs the service, the log file of a process the caller
# runs (an absolute path), or empty. A container that has exited is reported
# at once rather than waited out; one that is paused or restarting is waited
# for. A wait that gives up prints why: the container's state and exit code and
# the last lines of its log, or the last lines of the process's log.
WAITED=0
wait_ready() {
  local name="$1" source="$2" start=$SECONDS down=0 state
  shift 2
  while :; do
    if bounded 10 "$@" > /dev/null 2>&1; then
      WAITED=$((SECONDS - start))
      return 0
    fi
    if [ -n "$source" ] && [ "${source#/}" = "$source" ]; then
      state=$(docker inspect -f '{{.State.Status}}' "$source" 2> /dev/null || echo missing)
      case "$state" in
        exited | dead | missing) down=$((down + 1)) ;;
        *) down=0 ;;
      esac
      if [ "$down" -ge 3 ]; then
        report_unready "$name" "$source" "the container $source is $state"
        return 1
      fi
    fi
    if [ $((SECONDS - start)) -ge "$DEV_WAIT_TIMEOUT" ]; then
      report_unready "$name" "$source" "not ready after ${DEV_WAIT_TIMEOUT}s (DEV_WAIT_TIMEOUT)"
      return 1
    fi
    sleep 1
  done
}

# report_unready NAME SOURCE WHY prints what a wait that gave up knows.
report_unready() {
  local name="$1" source="$2" why="$3"
  echo -e "  ${RED}$name: $why${NC}" >&2
  [ -n "$source" ] || return 0
  if [ "${source#/}" != "$source" ]; then
    echo "  last lines of $source:" >&2
    tail -n 40 "$source" 2> /dev/null | sed 's/^/    /' >&2
    return 0
  fi
  echo "  container $source: $(docker inspect -f 'status={{.State.Status}} exit_code={{.State.ExitCode}} oom_killed={{.State.OOMKilled}} restarts={{.RestartCount}} started={{.State.StartedAt}} finished={{.State.FinishedAt}}{{if .State.Health}} health={{.State.Health.Status}}{{end}}' "$source" 2>&1)" >&2
  echo "  last lines of its log (docker logs --tail 40 $source):" >&2
  docker logs --tail 40 "$source" 2>&1 | sed 's/^/    /' >&2
}
