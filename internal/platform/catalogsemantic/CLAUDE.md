# internal/platform/catalogsemantic/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/catalogsemantic/`**: (under internal/platform) the semantic.Provider over the platform catalog (#1919), the only provider on a deployment with a database; resolves a table by the calling connection, else the first connection that catalogs its path; a dataset is named only by its mcp:dataset reference
