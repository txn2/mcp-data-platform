# internal/reqlog/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/reqlog/`**: A failure an HTTP handler met, logged at ERROR while the caller waits and at DEBUG once the request's context is done (#2728): reqlog.Failed sanitizes the error and reports whether the caller has gone; .semgrep/go-request-error-log.yml refuses slog.ErrorContext on a request's context anywhere else
