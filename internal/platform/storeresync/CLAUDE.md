# internal/platform/storeresync/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/storeresync/`**: A replica's live connections and personas made to match the database: the reload bus's peer handlers (a delete without a store read, an upsert that reads and decides, a catalog rebuild) and the full re-read the bus runs when its LISTEN connection comes back, since a notification sent while it was down is lost (#1902)
