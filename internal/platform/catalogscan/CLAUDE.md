# internal/platform/catalogscan/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/catalogscan/`**: (under internal/platform) the platform catalog's scan (#1918): Trino/API/GraphQL sources, per-connection exclusions and the interval (platform_settings section "catalog"), each connection's last scan (catalog_scans), the advisory-locked loop; internal/httpserver/catalogwire assembles it from the live toolkits and internal/admin/catalogscanapi serves it
