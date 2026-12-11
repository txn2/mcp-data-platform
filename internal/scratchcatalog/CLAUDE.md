# internal/scratchcatalog/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/scratchcatalog/`**: The query engine's refusals of the scratch catalog's partition procedures read into the setting that fixes each (#1888): a procedure access control denies the connection's Trino user (add a procedures rule) and register_partition disabled by the catalog (set hive.allow-register-partition-procedure). One copy for the webhook source pre-check and the Trino connection test
