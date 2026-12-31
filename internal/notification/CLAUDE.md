# internal/notification/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/notification/`**: Notification delivery layers built only by internal/platform/notifydelivery, extracted by #1080: notifypeople/ (a message to people by name, #3044), notifybudget/ (a budget or goal of a project reached a percentage, #3738: built by httpserver/projectwire, its notices are queued with `notifyqueue.EnqueueIn` in the transaction that keeps who was told), notifyprefs/ (preference persistence), notifyqueue/ (queue persistence + LISTEN wakeup), notifyrender/ (branded templates), notifysend/ (SMTP transport), notifyworker/ (send worker)
