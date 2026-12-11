# internal/apichange/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/apichange/`**: API catalog specs kept current (#2469): the spec diff (operations added, removed, changed, newly deprecated, info.version), the one Refresher the manual refresh and the scheduled loop check through (conditional fetch, apply, hold for review, an uploaded spec's upstream_url reported and never applied), the watch/change store, the used-by index (scripts by source and by run, endpoints, prompts), upstream warnings (Deprecation, Sunset, removal) recorded from answers upstreamwarn hands it, the audit decorator recording a script run's operations, and the channel notifier (settings section api_changes)
