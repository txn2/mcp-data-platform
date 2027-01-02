# Data Retention

Everything the platform writes to its database and its buckets is either removed
by something, bounded by a count, or kept on purpose. This page lists which, for
the tables that grow with use. Every retention below runs on its own; a
deployment sets nothing unless it wants a different age.

## Removed on age

| What | Kept for | Setting | Removed with it |
|---|---|---|---|
| Deleted assets, collections, files, saved views, feedback threads and knowledge pages | 30 days after the delete | `portal.deleted_retention_days` | Every version object, tile and collection mosaic the item names; its shares, its places in collections and its feedback threads. For a file, its stored content with every version, its shares, attributes and project links |
| Deleted messages of chats (#3602, #3603) | 30 days after the delete | `portal.deleted_retention_days` | The text, the reactions and the files. That there was a message, whose, and who deleted it stays. A file of a project's channel that was moved out of `discussions/chat`, or one of General out of the folder `chat` of the Global library, or that another message or comment holds, is kept |
| Files attached to a chat message that was never sent | 1 day, then the next daily sweep | (fixed) | The file with its stored content |
| Archived memory records: forgotten memories and declined insights | 90 days after the delete or the decision | `memory.archived_retention_days` | The delete is the record's last edit. The platform's own writes about a record (its embedding, and the check of a new record against the ones like it) do not move it, so an archived record is not kept longer for having been indexed late (#2217) |
| Records of what produced an asset or managed resource whose file is gone | 90 days after the last write | `portal.orphaned_producer_retention_days` | |
| Failed indexing jobs nobody resolved | 90 days after they finished | `apigateway.embed_jobs.failed_retention_days` | |
| Finished indexing jobs | 14 days | `apigateway.embed_jobs.retention_days` | |
| Records of expired webhook windows | 90 days after expiry | `webhooks.compactor.expired_window_retention_days` | |
| Audit log, and the list of sessions made from it (`audit_sessions`, with what each was for in `audit_session_words`) | 90 days | `audit.retention_days` | |
| Call catalog records nothing came of | 90 days | `calls.retention_days` | |
| Managed-script runs | 365 days | `scripts.run_retention_days` | |
| Exports run as MCP tasks (`call_tasks`) | 7 days after the call | `tasks.retention_days` | The export's asset or file is kept; only the record a client reads the task's outcome from is removed |
| Failed endpoint requests (`script_endpoint_failures`) | 7 days | (fixed) | What a script's owner reads of the requests its endpoint failed (#2172); the audit row of each request is kept for `audit.retention_days` |
| Answered bot check challenges (`bot_check_answers`) | Until the challenge expires, then the next daily sweep | `challenge_ttl_seconds` of each bot check | Removed once the challenge could no longer be answered, so a replay is refused by its expiry (#2173) |
| Sendings of forms (`form_sends`), which recognize answers sent twice | 2 days | (fixed) | The submissions are kept |
| Pictures a person took of a site's pages in the portal | 7 days, and at most 100 for each person and site | (fixed) | The stored picture |
| Planned script runs that did not start (`script_missed_fires`) | 400 days | (fixed) | |
| Files uploaded for a comment in a project's discussion and never posted with one (#3595) | 1 day, then the next daily sweep | (fixed) | The file with its stored content and its picture. One that was moved out of the discussion's folder is kept |
| Notifications and the delivery history | See [Email notifications](notifications.md) | `notifications.inbox_retention_days` for the Inbox | The record that a message was sent again goes with the message |
| Sign-ins of the desktop app (`desktop_sessions`) that ended, and those nobody finished (`desktop_sign_ins`) (#3720) | Until they end, then the next daily sweep | `auth.desktop_session.idle` and `auth.desktop_session.max` | A computer that is removed or signed out is deleted at once |
| Used single-use script tokens (`script_token_uses`) | Until the token expires, then the next daily sweep | The `ttl` the script minted the token with | Removed once the token could no longer verify, so a second use is refused by its expiry (#2175) |

For each setting, `0` or unset takes the default shown and a negative value
keeps the rows forever.

A deleted asset, collection, file or saved view is in Trash until the retention
has passed. Who could have deleted it, and an administrator, can bring it back or
remove it for good before that. A deleted item keeps its stored content, which is
still part of what the storage holds. `manage_resource` and `manage_asset` delete
at once, without Trash, with `permanent: true`, and a file a managed script
deletes skips Trash unless the script passes `permanent = False`. A built-in knowledge page an administrator hides is never
removed, because restoring the built-in pages brings it back.

The portal, file, memory, producer and GraphQL sweeps run once a day on every
replica; each takes a PostgreSQL advisory lock of its own, so only one replica
deletes at a time. The first run happens at startup. A sweep a later layer of
the platform adds, such as the collection item sweep (#2752), runs in that first
run too, as soon as it is added, so a replica restarted more often than the
interval still runs every sweep (#2757). How often they run is
`retention.every`:

```yaml
retention:
  every: 24h   # default; zero or negative takes the default
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `retention.every` | duration | `24h` | How often the portal, file, memory, producer, GraphQL, call-task and form sweeps run. The ages they remove at are the `*_retention_days` settings above |
 An asset whose stored object cannot be
deleted keeps its row, and the next day's run tries again, so no object is left
behind with nothing naming it.

## Removed when superseded

GraphQL operation embeddings are kept for the schema a connection currently
holds. The embeddings of a schema the connection has since replaced are never
read again and are removed by the daily sweep. The schema itself is one row per
connection.

## Bounded by count

| What | Bound | Setting |
|---|---|---|
| Asset versions | 100 per asset | `portal.max_versions`, and per asset |
| Managed resource versions | 10 per resource | `resources.managed.max_versions` |
| Script draft runs | 20 per script and author | |

A pruned version's content and tiles are deleted with it.

## Kept on purpose

These grow with use and have no retention, by decision:

- **Messages of chats (`chat_messages`), with their files.** A chat is read back
  long after it was written. `portal.chat_retention_days` sets a number of days
  where a deployment wants one (#3602).
- **Script, prompt and knowledge-page version history.** It is product history,
  the way a script's run history is: a person reading an old version or
  restoring one relies on it being there. Each row is the text of one version.
  The history goes when its script, prompt or page is removed.
- **Configuration change log (`config_changelog`) and knowledge changesets
  (`knowledge_changesets`).** They record who changed the platform's
  configuration and its catalog, and they grow only with administrative
  changes.
