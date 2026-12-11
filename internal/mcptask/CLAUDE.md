# internal/mcptask/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/mcptask/`**: The MCP Tasks extension (io.modelcontextprotocol/tasks, revision 2026-07-28; #2009), carried at the protocol level since go-sdk v1.8.0 has none: the per-request declaration check, the task handle and tasks/get answers as result types, the tasks/get, tasks/update and tasks/cancel custom methods, the receiving middleware that answers a declaring client's run_script and export calls with a task, the Claim a tool that keeps its own record accepts with that record's id, and the completion hook the audit layer records a task's call through when its work ends. A task is held by a Source chosen by its id prefix
