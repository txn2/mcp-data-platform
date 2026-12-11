# pkg/script/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/script/`**: Managed-script domain: record, typed params, version history, edit funnel (engine + MCP surface live under internal/platform/)

## Configuration: Managed Scripts

The portal names this section **Automations** (`/portal/automations` and `/portal/admin/automations`; the old `/portal/scripts` paths redirect with the rest of the path intact, #1912). A script is the one kind of automation that exists: the MCP tools, the REST API under `/api/v1/*/scripts`, `mcp:script:` references, `script:` principals, tables, metrics and config keys keep the script name.

Authoring needs no configuration and is available wherever there is a database.
A saved script runs: `run_script` and a schedule execute the latest saved
version, presenting the roles its author held at the save, and the persona
filter authorizes every call at run time. A script is personal: its owner sees
it, edits it, runs it, and schedules it, administrators do all four on every
script, and an administrator can move a script to another owner (which
re-captures the run identity from the administrator making the move). Its
definition -- source and version history, without the authors' roles -- is
readable by everyone signed in (#1866), and on the portal so is how it is
going -- its cadence and each run's status, timing, cause and error (#1994);
acting on it, and what a run was given, printed and wrote, stay the owner's
and an administrator's. The knobs
are how long the record of a run is kept, whether this replica executes runs at
all, and which bucket destinations a script's output may be delivered to.

```yaml
scripts:
  run_retention_days: 365   # how long a FINISHED run is kept (default 365)
  worker:
    enabled: false          # this replica enqueues runs but never claims them
    concurrency: adaptive   # default; claims while memory/CPU have headroom; a number fixes it, 1 is serial
    run_timeout: 15m        # wall-clock cap for one platform run (lease = timeout + 5m)
    max_run_memory: 50%     # default; what one run may hold: a size, a share of the memory limit, or unlimited
    max_reclaims: 2         # default; take-overs from a dead worker before the run is failed
  sql:
    max_timeout_seconds: 300  # default and maximum; the most a statement's timeout_seconds may be
  destinations:             # named bucket destinations platform.export may write to
    - name: acme-drop
      connection: acme-s3
      bucket: acme-exports
      prefix: weekly
```

A script carries one JSON object of state between runs (`run.state` in,
`platform.save_state` out, 64 KiB): applied when the run succeeds, in the
transaction that marks it so, under a compare-and-set on the revision the run
read at creation; a failed run leaves it alone, the loser of two runs that read
one revision fails naming the winner, and the owner or an administrator resets
it with `manage_script command=state` or on the script's page.

A run still pending or running is never swept. The default is far longer than
the notification queue's because a scheduled script's run history is its refresh
history — product surface, not queue residue. `worker.concurrency` is adaptive
by default (#1843): a replica claims another run only while its memory and CPU
are under `max_memory_percent`/`max_cpu_percent` of the container's limits,
between `min_concurrency` and `max_concurrency`, and stops and requeues its
newest run past `shed_memory_percent`, failing the run instead when it is the
only one executing (#1861); see `docs/scripts/running.md`. A run is measured at
every host call -- walked whenever the process's heap growth since the last
walk could cross the budget, and once more when it ends (#1867) -- and fails
with cause `memory` past `max_run_memory`; a run whose
worker died is taken over at most `max_reclaims` times, then failed with cause
`worker_lost` (#1860). A failed run records its `cause` (`script`, `upstream`,
`memory`, `worker_lost`, `platform`, `state_conflict`) and whether it is
`retryable`; the platform never re-executes a run on its own (#1859).
`worker.enabled` is a `*bool`
defaulting to on: one process serves and executes unless a deployment splits
them, and a worker-off replica still registers `run_script`, enqueues, and waits
on the result a worker deployment produces. A destination is resolved by name at
run time, so repointing one here takes effect on the next run; the portal is
built in and never declared. See `docs/scripts/running.md` and
`docs/scripts/security.md`.
