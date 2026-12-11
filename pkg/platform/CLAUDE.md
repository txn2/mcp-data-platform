# pkg/platform/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/platform/`**: Core orchestration: facade, config, options, lifecycle (fieldcrypt/, instructions/, personastore/ = seams shared with pkg/admin; other facade-internal seams live under internal/platform/)

## Deployment shapes (Project Overview)

Cross-enrichment requires a semantic provider: with a database it is the platform catalog (`pkg/catalog`, `internal/platform/catalogstore`, `docs/server/catalog.md`), and `semantic.provider: noop` turns it off. The rest of the platform does not need one: `createSemanticProvider` returns a noop with no database or for `noop`, and `createQueryProvider` one for an empty or `noop` provider, so a deployment with no `query:` block starts normally and the database-backed surfaces (gateways, knowledge, memory, portal, `search`/`fetch`) run on PostgreSQL alone. See `docs/server/deployment-shapes.md`.
