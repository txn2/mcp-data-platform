# internal/secretstore/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/secretstore/`**: Stored secrets (#2051): the record, its validation, the Postgres store (`gateway_secrets`, value encrypted, write-only), the per-call lookup scoped by allow_connections and allow_personas, the read a connection's own configuration goes through (#2066), and an authenticator seed's one-time code issued once per period (#2065), and an application's own secrets (#3116): rows marked with the application and, for one kept for a person, that person, named app/<application>/<name> in a placeholder, never listed or read by the admin routes, filled only in a run of that application (WithAppRuns), only through a connection it declares, the run's person's row first and the application's own after
