# internal/filescan/

**`internal/filescan/`**: The file scanner a deployment runs (#3032): a clamd client (PING and INSTREAM over TCP, bounded by a timeout and a size), the `file_scan:` section and the settings an administrator saves over it (`platform_settings` section `file_scan`, read at every scan so a save needs no restart), `/api/v1/admin/settings/file-scan` with whether the scanner answers now, and `Admit`, the one rule a form's file field (`internal/endpoint/eprun`) and a message's attachment (`internal/notification/notifyattach`) share. `platform.scan` is `internal/platform/scriptscan`. filescantest/ is a clamd for tests.

A file is clean only when the scanner said so: unreachable, late, over the limit, an answer that is not a verdict and settings that cannot be read are all `error`, and `Admit` refuses them. The one exception is a deployment with no scanner set, where `Admit` takes the file and logs a warning. No log line, error, answer or recording here carries a file's bytes or name, and none but the settings routes the scanner's address.

The dev stack's clamd (`dev/clamav`) knows the EICAR test file's signature and nothing else. `docs/server/file-scanning.md`.
