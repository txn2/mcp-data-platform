# internal/scriptcallsite/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/scriptcallsite/`**: Where in a managed script a host call was made (#1907): the line:col of each script frame on the Starlark stack, outermost first, carried on the run's context, on the MCP request's _meta to the audit row (audit_logs.call_site) and on a run output, and read back from a failed run's backtrace. The flow graph records the same positions per card, which is how a run's calls land on the card that made them
