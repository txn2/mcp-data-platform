# internal/platform/catalogsemantic/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/catalogsemantic/`**: (under internal/platform) the semantic.Provider over the platform catalog (#1919), the only provider on a deployment with a database; resolves a table by the calling connection, else the first connection that catalogs its path; a dataset is named only by its mcp:dataset reference. A retired entry is answered by the live entry of the same table on another connection to the same engine, or withheld when the caller does not reach it (#3039); internal/platform/catalogcopies is the one rule for which entry that is, and internal/platform/trinoengine the one rule for which connections share an engine (the schema gate reads it too, #3040)
