# internal/platform/listenbridge/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/listenbridge/`**: Delivers the broadcaster's list_changed events to the `subscriptions/listen` streams 2026-07-28 clients hold on this replica, stamped with each stream's subscription id; records listens from the SDK's acknowledgement in a sending middleware and leaves a gateway tool change to the SDK's own notify (#1967)
