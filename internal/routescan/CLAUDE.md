# internal/routescan/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/routescan/`**: The platform's HTTP route table read out of its source: every ServeMux pattern, folded from literals, package constants and the mount prefixes a registrar's call sites pass, with the registrations it cannot fold reported rather than skipped. Read by the admin catalog parity gate (#697) and the inbound request observer's gate (#1889, `TestEveryRouteReportsItsTemplate_RealDB`), so the two check one table
