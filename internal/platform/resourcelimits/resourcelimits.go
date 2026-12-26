// Package resourcelimits is the Resources section of Admin > Settings: how
// large an uploaded file, a zip of a folder and an extracted archive may be
// (#3153, #3572). A limit saved there wins; one that is not comes from the
// configuration file, else the default. Every reader asks for the limit when
// it uses it, so a save applies to the next request on every replica.
//
// How far a member may expand past its compressed size is the configuration
// file's alone: it is what stops an archive built to expand without bound.
package resourcelimits

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Section is the platform_settings section the limits are kept in.
const Section = "resources"

// DefaultZipMaxBytes is the largest zip where no administrator has set one.
const DefaultZipMaxBytes int64 = 10 << 30

// The range of each limit an administrator may save. A stored object is sent
// in at most 10,000 parts of 8 MiB, so a file past about 78 GiB could not be
// stored whatever the limit said; an archive's directory is parsed in memory,
// about 100 MB at the most entries.
const (
	minBytes       int64 = 1 << 20
	maxFileBytes   int64 = 50 << 30
	maxTotalBytes  int64 = 1 << 40
	maxMemberCount int64 = 500_000
)

// Settings is the section as saved. 0 is a limit not set here.
type Settings struct {
	// ZipMaxBytes is the largest a zip may be, in bytes: the files of a
	// folder's download link added up.
	ZipMaxBytes int64 `json:"zip_max_bytes" example:"10737418240"`
	// MaxUploadBytes is the largest file an upload, an upload link, a form or
	// an export may store, in bytes.
	MaxUploadBytes int64 `json:"max_upload_bytes" example:"1073741824"`
	// ExtractMaxMembers is how many files an archive may hold to be extracted.
	ExtractMaxMembers int64 `json:"extract_max_members" example:"100000"`
	// ExtractMaxMemberBytes is the largest one extracted file may be, in bytes.
	ExtractMaxMemberBytes int64 `json:"extract_max_member_bytes" example:"2147483648"`
	// ExtractMaxTotalBytes is the most the extracted files may add up to, in
	// bytes.
	ExtractMaxTotalBytes int64 `json:"extract_max_total_bytes" example:"4294967296"`
}

// Config is what the configuration file says; a non-positive value says
// nothing.
type Config struct {
	// MaxUploadBytes is resources.managed.max_upload_bytes.
	MaxUploadBytes int64
	// Extract is resources.managed.extract.
	Extract unarchive.Limits
}

// field is one limit of the section: where it is in the settings and in the
// configuration, its default, and the range it may be saved in.
type field struct {
	name      string
	configKey string
	fallback  int64
	min, max  int64
	saved     func(*Settings) *int64
	config    func(Config) int64
	// count is a number of files rather than bytes.
	count bool
}

const extractKey = "resources.managed.extract."

// fields are the section's limits.
var fields = []field{
	{
		name: "zip_max_bytes", fallback: DefaultZipMaxBytes, min: minBytes, max: maxTotalBytes,
		saved: func(s *Settings) *int64 { return &s.ZipMaxBytes }, config: func(Config) int64 { return 0 },
	},
	{
		name: "max_upload_bytes", configKey: "resources.managed.max_upload_bytes", fallback: resource.MaxUploadBytes, min: minBytes, max: maxFileBytes,
		saved: func(s *Settings) *int64 { return &s.MaxUploadBytes }, config: func(c Config) int64 { return c.MaxUploadBytes },
	},
	{
		name: "extract_max_members", configKey: extractKey + unarchive.LimitMembers, fallback: unarchive.DefaultMaxMembers, min: 1, max: maxMemberCount, count: true,
		saved: func(s *Settings) *int64 { return &s.ExtractMaxMembers }, config: func(c Config) int64 { return int64(c.Extract.MaxMembers) },
	},
	{
		name: "extract_max_member_bytes", configKey: extractKey + unarchive.LimitMemberBytes, fallback: unarchive.DefaultMaxMemberBytes, min: minBytes, max: maxFileBytes,
		saved: func(s *Settings) *int64 { return &s.ExtractMaxMemberBytes }, config: func(c Config) int64 { return c.Extract.MaxMemberBytes },
	},
	{
		name: "extract_max_total_bytes", configKey: extractKey + unarchive.LimitTotalBytes, fallback: unarchive.DefaultMaxTotalBytes, min: minBytes, max: maxTotalBytes,
		saved: func(s *Settings) *int64 { return &s.ExtractMaxTotalBytes }, config: func(c Config) int64 { return c.Extract.MaxTotalBytes },
	},
}

// Where a limit in force comes from.
const (
	SourceSettings = "settings"
	SourceConfig   = "config"
	SourceDefault  = "default"
)

// unset is the limit where none is saved: the configuration file's, else the
// default.
func (f field) unset(c Config) (value int64, source string) {
	if v := f.config(c); v > 0 {
		return v, SourceConfig
	}
	return f.fallback, SourceDefault
}

// inForce is the limit that applies, and where it comes from.
func (f field) inForce(s Settings, c Config) (value int64, source string) {
	if v := *f.saved(&s); v > 0 {
		return v, SourceSettings
	}
	return f.unset(c)
}

// Settings is every limit with none saved: the configuration file's, else the
// default.
func (c Config) Settings() Settings {
	out := Settings{}
	for _, f := range fields {
		*f.saved(&out), _ = f.unset(c)
	}
	return out
}

// store reads and writes the saved settings.
type store interface {
	Get(ctx context.Context) (settingsjson.Stored[Settings], error)
	Set(ctx context.Context, v Settings, author string) error
}

// Limits answers each limit in force. A nil Limits answers the defaults.
type Limits struct {
	store store
	cfg   Config
}

// New is the limits over db and the configuration file; without a database
// they are the file's.
func New(db *sql.DB, cfg Config) *Limits {
	l := &Limits{cfg: cfg}
	if db != nil {
		l.store = settingsjson.New[Settings](db, Section)
	}
	return l
}

// read is the saved settings and who saved them; never saved is none set.
func (l *Limits) read(ctx context.Context) (settingsjson.Stored[Settings], error) {
	if l == nil || l.store == nil {
		return settingsjson.Stored[Settings]{}, nil
	}
	saved, err := l.store.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return settingsjson.Stored[Settings]{}, nil
	}
	if err != nil {
		return settingsjson.Stored[Settings]{}, err
	}
	return saved, nil
}

// current is every limit in force, by the settings' own fields. A settings
// read that fails is logged and answers the configuration file's.
func (l *Limits) current(ctx context.Context) Settings {
	saved, err := l.read(ctx)
	if err != nil {
		slog.WarnContext(ctx, "resources settings: reading the limits failed", "error", logsan.SanitizeForLog(err.Error()))
	}
	var cfg Config
	if l != nil {
		cfg = l.cfg
	}
	out := Settings{}
	for _, f := range fields {
		*f.saved(&out), _ = f.inForce(saved.Value, cfg)
	}
	return out
}

// ZipMaxBytes is the largest a zip may be.
func (l *Limits) ZipMaxBytes(ctx context.Context) int64 { return l.current(ctx).ZipMaxBytes }

// MaxUploadBytes is the largest file that may be uploaded.
func (l *Limits) MaxUploadBytes(ctx context.Context) int64 { return l.current(ctx).MaxUploadBytes }

// Extract is what one extraction may expand to.
func (l *Limits) Extract(ctx context.Context) unarchive.Limits {
	now := l.current(ctx)
	out := unarchive.Limits{
		MaxMembers: int(now.ExtractMaxMembers), MaxMemberBytes: now.ExtractMaxMemberBytes, MaxTotalBytes: now.ExtractMaxTotalBytes,
	}
	if l != nil {
		out.MaxRatio = l.cfg.Extract.MaxRatio
	}
	return out.Normalized()
}
