# internal/connstate/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/connstate/`**: Each connection's state as the calls that used it last found it (#1898): healthy, unreachable, auth_failed. Fed by the outbound chain (api, graphql, mcp), the Trino telemetry (mcp-trino's failure classification) and the S3 toolkit, read by mcp_platform_connections; nothing in it sends a request, and a connection no call has used reads configured
