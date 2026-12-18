# internal/appdbops/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/appdbops/`**: Maintenance of an application database (#2410): analyze, vacuum, vacuum_full, reindex outside a transaction under a lock timeout; index create/drop refused naming manage_schema; `Request.Schema` keeps a command to one schema, its tables looked up in the catalog and the name written and quoted here, which is how an application's script maintains its own environment only (#3164)
