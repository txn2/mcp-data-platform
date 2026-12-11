# internal/platform/sqllineage/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/sqllineage/`**: (under internal/platform) lineage recorded from the statements the platform runs and from managed-script runs (#1922): an audit decorator turns a trino_execute write (CTAS, INSERT ... SELECT, MERGE, CREATE VIEW) into edges from each table read to the table written; a per-run collector records edges from the tables a script read to the files it exported
