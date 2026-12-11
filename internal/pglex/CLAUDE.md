# internal/pglex/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/pglex/`**: PostgreSQL SQL read lexically: where top-level statements end (a BEGIN ATOMIC body kept whole) and where literals, quoted identifiers, dollar bodies and comments start and stop; the appdb kind's statement checks, migration lint and the admin console read SQL through it
