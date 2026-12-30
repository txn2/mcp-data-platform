package filescan

import (
	"context"
	"log/slog"
)

// RefusedError is a file that may not be taken: an infected one, or one the
// scanner gave no verdict on.
type RefusedError struct {
	Result
}

// Error names the verdict and the signature or the reason, and nothing about
// the file.
func (r *RefusedError) Error() string {
	if r.Verdict == VerdictInfected {
		return "the file is infected: " + r.Signature
	}
	return "the file was not scanned: " + r.Message
}

// Retry reports whether scanning the same file later may end differently.
func (r *RefusedError) Retry() bool { return r.Verdict == VerdictError && !r.TooLarge }

// Admit is the one rule of a file whose scan was asked for: it is taken when
// the scanner says it is clean, or when the deployment has no scanner, and
// anything else is a *RefusedError.
func (s *Scanner) Admit(ctx context.Context, source string, data []byte) error {
	return s.taken(ctx, source, func(cfg Config) Result { return scan(ctx, cfg, source, held(data)) })
}

// AdmitFile is Admit for a file that is stored already, read a part at a time
// (#3595).
func (s *Scanner) AdmitFile(ctx context.Context, source string, f File) error {
	return s.taken(ctx, source, func(Config) Result { return s.ScanFile(ctx, source, f) })
}

// taken is the rule, for a scan the settings in force are given to.
func (s *Scanner) taken(ctx context.Context, source string, scan func(Config) Result) error {
	cfg, _, err := s.inForce(ctx)
	if err != nil {
		return &RefusedError{Result: s.settingsFailed(ctx, err)}
	}
	if cfg.scanner() == "" {
		slog.WarnContext(ctx, "file scan: a file was taken unscanned, because no file scanner is set", "source", source)
		return nil
	}
	if res := scan(cfg); res.Verdict != VerdictClean {
		return &RefusedError{Result: res}
	}
	return nil
}

// Unread is why a file whose scan was asked for has no content to scan.
type Unread string

// The reasons a file is not read.
const (
	Oversize   Unread = msgTooLarge
	Unreadable Unread = msgUnreadable
)

// AdmitUnread is Admit for a file there is nothing to scan of: refused, unless
// the deployment has no scanner.
func (s *Scanner) AdmitUnread(ctx context.Context, why Unread) error {
	cfg, _, err := s.inForce(ctx)
	switch {
	case err != nil:
		return &RefusedError{Result: s.settingsFailed(ctx, err)}
	case cfg.scanner() == "":
		return nil
	}
	return &RefusedError{Verdict: VerdictError, Message: string(why), TooLarge: why == Oversize}
}
