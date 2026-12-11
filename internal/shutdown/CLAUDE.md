# internal/shutdown/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/shutdown/`**: What a shutdown does with work in flight (#2058): the drains a lifecycle runs from the signal beside the HTTP drain (a managed-script run finishes there instead of being cut off), and the close of live MCP sessions that leaves internal/inprocess sessions to the work they carry
