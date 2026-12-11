# internal/inprocess/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/inprocess/`**: Marks the MCP sessions the platform opens to its own server over an in-memory transport (a script run, the REST shim, the admin console's tool runs, the inventory and tools-index listings), so the shutdown drain's close of live agent sessions leaves them to the work they carry (#2058)
