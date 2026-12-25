# pkg/notification/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/notification/`**: Email-notification domain: event/preference model, store contracts, enqueue path (smtp/ = admin mail-server settings, validation and store; delivery layers live under internal/notification/) — decomposed by #1080

## Configuration: Email Notifications

Enabled by default when a database is available (`*bool`, nil = enabled). The
YAML controls only enqueue/delivery; SMTP host/credentials are admin-configured
at runtime (portal Admin > Settings or `/api/v1/admin/settings/smtp`,
password encrypted via `FieldEncryptor`, write-only in the API).

```yaml
notifications:
  enabled: false        # opt out of email notifications
  digest_hour: 7        # hour (0-23) in portal.timezone daily digests are sent; unset, digest_hour_utc decides
  digest_hour_utc: 13   # UTC hour (0-23) daily digests are sent
  people_per_hour: 100  # people one person's messages by name may reach in an hour (#3044)
```
