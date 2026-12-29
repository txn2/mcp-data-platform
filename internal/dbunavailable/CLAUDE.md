# internal/dbunavailable/

**`internal/dbunavailable/`**: Whether an error is a database that could not take a statement now (restarting, failing over, out of connections, unreachable) rather than an answer about the statement; read by the writes that are tried again (a script run's result, the audit writer)
