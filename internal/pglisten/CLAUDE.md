# internal/pglisten/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/pglisten/`**: Shared LISTEN adapter: one goroutine per pg_notify channel waking the workers registered on it (notification delivery, managed-script runs). A worker is only woken; `NewReceiver` also passes on what each NOTIFY says, and tells a reconnect apart (`Missed`), for the live updates of open portal pages (`internal/live`, #3601)
