// Package filescan asks the file scanner a deployment runs whether a file is
// infected (#3032): clamd, over its INSTREAM command. An administrator sets
// its address; with none set nothing is scanned and nothing changes.
//
// A file is untrusted input and goes to the configured scanner and nowhere
// else. What is kept of a scan is its verdict and a signature name: no log
// line, error or answer here carries a file's bytes or its name.
//
// A file is clean only when the scanner said so. An unreachable scanner, a
// timeout, an answer that is not a verdict, a file over the size limit and
// settings that cannot be read are all the verdict error.
package filescan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
)

// The verdicts.
const (
	VerdictClean    = "clean"
	VerdictInfected = "infected"
	VerdictError    = "error"
)

// What asked for a scan, as file_scans_total counts it.
const (
	SourceScript = "script"
	SourceForm   = "form"
	SourceNotify = "notify"
	// SourceDiscussion is a file attached to a comment (#3595).
	SourceDiscussion = "discussion"
)

// SettingsSection is the platform_settings section an administrator's
// settings are saved in.
const SettingsSection = "file_scan"

// The defaults of a setting left out, and its bounds.
const (
	DefaultTimeout        = 15 * time.Second
	MinTimeout            = time.Second
	MaxTimeout            = 60 * time.Second
	DefaultMaxBytes int64 = 25 << 20
	MaxMaxBytes     int64 = 2 << 30
	maxAddress            = 255
	maxPort               = 65535
)

// ErrInvalid is wrapped by every refusal of a setting.
var ErrInvalid = errors.New("invalid file scan settings")

// Config is the configuration file's file_scan section: the settings in force
// until an administrator saves others.
type Config struct {
	// Address is the host:port clamd listens on; empty scans nothing.
	Address string `yaml:"address"`
	// Timeout bounds one scan, connecting included; default 15s.
	Timeout time.Duration `yaml:"timeout"`
	// MaxBytes is the largest file sent to the scanner; default 25 MiB. It
	// is at most clamd's own StreamMaxLength.
	MaxBytes int64 `yaml:"max_bytes"`
	// off keeps an address that nothing is scanned with (#3524).
	off bool
}

// scanner is the address files are sent to, empty when nothing is scanned.
func (c Config) scanner() string {
	if c.off {
		return ""
	}
	return c.Address
}

// Settings is the section in the shape an administrator saves.
func (c Config) Settings() Settings { return settingsOf(c.withDefaults()) }

// Validate reports what is wrong with the section.
func (c Config) Validate() error {
	if err := c.withDefaults().check(); err != nil {
		return fmt.Errorf("file_scan: %w", err)
	}
	return nil
}

// withDefaults is the section with the settings it leaves out.
func (c Config) withDefaults() Config {
	c.Address = strings.TrimSpace(c.Address)
	if c.Timeout == 0 {
		c.Timeout = DefaultTimeout
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = DefaultMaxBytes
	}
	return c
}

func (c Config) check() error {
	switch {
	case c.Timeout < MinTimeout || c.Timeout > MaxTimeout:
		return fmt.Errorf("%w: the timeout is from %s to %s", ErrInvalid, MinTimeout, MaxTimeout) //nolint:revive // begins with the error it wraps
	case c.MaxBytes < 1 || c.MaxBytes > MaxMaxBytes:
		return fmt.Errorf("%w: the largest file is from 1 to %d bytes", ErrInvalid, MaxMaxBytes) //nolint:revive // begins with the error it wraps
	case c.Address == "":
		return nil
	}
	return checkAddress(c.Address)
}

// checkAddress accepts host:port and nothing else.
func checkAddress(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	n, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || host == "" || len(addr) > maxAddress ||
		n < 1 || n > maxPort || strings.ContainsAny(host, "/@ \t\r\n") {
		return fmt.Errorf("%w: the address is a host and a port, such as clamd:3310", ErrInvalid) //nolint:revive // begins with the error it wraps
	}
	return nil
}

// Settings are the settings an administrator saves, in place of the
// configuration file's.
type Settings struct {
	Address        string `json:"address"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxBytes       int64  `json:"max_bytes"`
	// Enabled false keeps the address and scans nothing. Left out, files are
	// scanned when there is an address.
	Enabled *bool `json:"enabled,omitempty"`
}

func (s Settings) config() Config {
	// A number of seconds past the bound is held at one past it, so a huge one
	// is refused and does not wrap around to one that is allowed.
	seconds := min(s.TimeoutSeconds, int(MaxTimeout/time.Second)+1)
	return Config{Address: s.Address, Timeout: time.Duration(seconds) * time.Second, MaxBytes: s.MaxBytes, off: s.Enabled != nil && !*s.Enabled}.withDefaults()
}

func settingsOf(c Config) Settings {
	on := c.scanner() != ""
	return Settings{Address: c.Address, TimeoutSeconds: int(c.Timeout / time.Second), MaxBytes: c.MaxBytes, Enabled: &on}
}

// Result is one scan's verdict.
type Result struct {
	// Verdict is VerdictClean, VerdictInfected or VerdictError.
	Verdict string
	// Signature is the signature an infected file matched.
	Signature string
	// Message says why a scan ended in an error. It names no address.
	Message string
	// TooLarge marks an error that scanning the file again cannot change.
	TooLarge bool
}

// The reasons of a verdict of error.
const (
	msgNotSet      = "no file scanner is set"
	msgSettings    = "the file scanner's settings could not be read"
	msgUnreachable = "the file scanner could not be reached"
	msgTimeout     = "the file scanner did not respond in time"
	msgAnswer      = "the file scanner sent an invalid response"
	msgTooLarge    = "the file is too large for the file scanner"
	msgUnreadable  = "the file could not be read"
	msgChanged     = "the file changed while it was being scanned"
	msgBusy        = "the file scanner is busy; try again later"
)

// store reads and writes the saved settings.
type store interface {
	Get(ctx context.Context) (settingsjson.Stored[Settings], error)
	Set(ctx context.Context, v Settings, author string) error
}

// Scanner scans files with the settings in force. Each scan reads them, so a
// save applies to the next scan on every replica. A nil Scanner is one with no
// scanner set.
type Scanner struct {
	store  store
	config Config
	// stored holds the scans of stored files under way, at most its capacity.
	stored chan struct{}
}

// New returns the scanner of a deployment: cfg until settings are saved in
// db. A nil db saves none.
func New(db *sql.DB, cfg Config) *Scanner {
	s := &Scanner{config: cfg.withDefaults(), stored: make(chan struct{}, maxStoredScans)}
	if db != nil {
		s.store = settingsjson.New[Settings](db, SettingsSection)
	}
	return s
}

// inForce is the settings a scan runs with, and who saved them.
func (s *Scanner) inForce(ctx context.Context) (Config, settingsjson.Stored[Settings], error) {
	if s == nil {
		return Config{}, settingsjson.Stored[Settings]{}, nil
	}
	if s.store == nil {
		return s.config, settingsjson.Stored[Settings]{}, nil
	}
	saved, err := s.store.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return s.config, settingsjson.Stored[Settings]{}, nil
	}
	if err != nil {
		return Config{}, settingsjson.Stored[Settings]{}, err
	}
	return saved.Value.config(), saved, nil
}

// Scan is the verdict on data, asked for by source. It never fails: whatever
// kept the scanner from answering is the verdict error, with why.
func (s *Scanner) Scan(ctx context.Context, source string, data []byte) Result {
	cfg, _, err := s.inForce(ctx)
	if err != nil {
		return s.settingsFailed(ctx, err)
	}
	if cfg.scanner() == "" {
		return Result{Verdict: VerdictError, Message: msgNotSet}
	}
	return scan(ctx, cfg, source, held(data))
}

func (*Scanner) settingsFailed(ctx context.Context, err error) Result {
	slog.ErrorContext(ctx, "file scan: reading the settings failed", "error", logsan.SanitizeForLog(err.Error()))
	return Result{Verdict: VerdictError, Message: msgSettings}
}

// scan runs one scan within cfg's limits and records how it ended. The log
// names the reason and never the file.
func scan(ctx context.Context, cfg Config, source string, f File) Result {
	ctx, op := opsobs.Start(ctx, opsobs.OpFileScan)
	res, err := ask(ctx, cfg, f)
	op.End(ctx, err)
	opsobs.Metrics().RecordFileScan(ctx, source, res.Verdict)
	switch res.Verdict {
	case VerdictInfected:
		slog.WarnContext(ctx, "file scan: an infected file was found", "source", source, "signature", res.Signature, "bytes", f.Size) // #nosec G706 -- cleanSignature bounds the name to ClamAV's characters
	case VerdictError:
		slog.WarnContext(ctx, "file scan: a file could not be scanned", "source", source, "reason", res.Message,
			"bytes", f.Size, "error", logsan.SanitizeForLog(err.Error()))
	}
	return res
}

// ask is the verdict on f and the failure behind a verdict of error.
func ask(ctx context.Context, cfg Config, f File) (Result, error) {
	if f.Size > cfg.MaxBytes {
		return Result{Verdict: VerdictError, Message: msgTooLarge, TooLarge: true}, fmt.Errorf("over max_bytes, %d", cfg.MaxBytes)
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	signature, err := instream(ctx, cfg.Address, f)
	switch {
	case err != nil:
		return failed(ctx, err), err
	case signature != "":
		return Result{Verdict: VerdictInfected, Signature: signature}, nil
	}
	if err := f.unchanged(ctx); err != nil {
		return failed(ctx, err), err
	}
	return Result{Verdict: VerdictClean}, nil
}

// failed is the verdict an exchange that failed leaves.
func failed(ctx context.Context, err error) Result {
	res := Result{Verdict: VerdictError, Message: msgUnreachable}
	switch {
	case errors.Is(err, errOverLimit):
		res.Message, res.TooLarge = msgTooLarge, true
	case errors.Is(err, ErrChanged):
		res.Message = msgChanged
	case ctx.Err() != nil:
		res.Message = msgTimeout
	case errors.Is(err, errRead):
		res.Message = msgUnreadable
	case errors.Is(err, errAnswer):
		res.Message = msgAnswer
	}
	return res
}
