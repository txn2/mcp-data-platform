# internal/platform/integration/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/platform/integration/`**: (under internal/platform) integrations (#2659): an operation only the deployment's environment knows how to do handed to a script an administrator chooses (Site routing first, route(req)); the operation registry and contract, integration_bindings/integration_items, the pass that diffs an operation's items against what the script was last handed (statement triggers notify integration_changed; one replica under advisory lock 4713210405; a timer per operation), one run at a time as a queued script run of trigger `integration` whose return is the run's result, and Prepare, which the run worker calls; internal/admin/integrationapi serves Admin > Settings > Integrations and internal/site/siterouting is Site routing's items and the statuses sites show
