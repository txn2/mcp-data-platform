# pkg/catalog/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/catalog/`**: The platform's own catalog: datasets, columns, glossary, tags, domains, data products, their curation as versioned aspects with rollback, and the mcp:dataset:(kind,connection,path) reference form; its PostgreSQL store is internal/platform/catalogstore (#1917)
