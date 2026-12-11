# internal/exporttrunc/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/exporttrunc/`**: What an export cut at a row limit or page bound does (#2057): the judgment trino_export, api_export and graphql_export share (a cut the caller asked for is written and flagged, one at the deployment cap or the default page bound is refused unless on_truncation is warn), the truncated/limit_applied/limit_source/limit_unit fields, the count expectations, the version metadata keys and the `_sys-truncated` tag the portal version store keeps in step with the content
