// Package script is the managed-script domain: the live script record, its
// immutable version history, the typed parameter contract, and the single edit
// funnel every mutation surface crosses.
//
// A managed script is agent-authored Starlark that the platform stores,
// versions, and governs so a solved process (a KPI report, a daily export) can
// be re-run without re-deriving it through a model. The package holds the model
// and the rules; it executes nothing and knows nothing about Starlark. The
// engine lives in internal/platform/scriptrun and the MCP surface in
// internal/platform/scriptlayer, so the domain stays free of both.
//
// The governance shape deliberately copies pkg/prompt — live row plus
// immutable per-mutation snapshots, one ApplyEdit funnel — rather than
// genericizing it. The rules are domain-tuned, and abstracting across two
// domains would fix the wrong shape.
package script

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/runexclusive"

	"github.com/txn2/mcp-data-platform/internal/testreport"
)

// Bounds on the free-text fields of a script record, matched to the equivalent
// limits on prompts and assets so tag and name input is uniformly bounded.
const (
	maxNameLength = 128
	maxTags       = 20
	maxTagLength  = 100

	// MaxSourceBytes bounds the Starlark source of one script. Scripts are glue
	// — a few hundred lines that call the platform and shape the result — and
	// heavy computation belongs in SQL, not in the interpreter. The cap keeps a
	// pathological body out of the parser, the version history, and the review
	// surface a human is expected to actually read.
	MaxSourceBytes = 256 * 1024
)

// validNamePattern matches lowercase letters, digits, hyphens, and underscores.
var validNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Status constants define the script lifecycle.
//
//   - active: in service. A saved script runs — run_script executes its latest
//     saved version and a schedule fires it. Every script starts here.
//   - deprecated: still readable and still explains past runs, but no longer
//     executed.
//   - superseded: replaced by another script, named in SupersededBy.
const (
	StatusActive     = "active"
	StatusDeprecated = "deprecated"
	StatusSuperseded = "superseded"
)

// validStatuses is the set of allowed status values.
var validStatuses = map[string]bool{
	StatusActive:     true,
	StatusDeprecated: true,
	StatusSuperseded: true,
}

// validStatusTransitions defines the allowed status transitions, following the
// validated-transition-graph pattern the prompt and knowledge-insight
// lifecycles use. A deprecated script may return to active because deprecation
// is an operational judgement an operator can reverse; nothing leaves
// superseded, which names a replacement.
var validStatusTransitions = map[string]map[string]bool{
	StatusActive:     {StatusDeprecated: true, StatusSuperseded: true},
	StatusDeprecated: {StatusActive: true, StatusSuperseded: true},
}

// ValidateName checks that a script name is well-formed.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if len(name) > maxNameLength {
		return fmt.Errorf("name must be at most %d characters", maxNameLength)
	}
	if strings.Contains(strings.TrimPrefix(name, "lib:"), "/") {
		// lib:<catalog>/<name> is an API catalog vendor's library (#2880).
		return fmt.Errorf("name %s names a vendor's library (lib:<catalog>/<name>); choose another name", name)
	}
	if !validNamePattern.MatchString(name) {
		return errors.New("name must contain only lowercase letters, digits, hyphens, and underscores")
	}
	return nil
}

// ValidateTags checks that a script's tag list is within bounds.
func ValidateTags(tags []string) error {
	if len(tags) > maxTags {
		return fmt.Errorf("too many tags: %d (max %d)", len(tags), maxTags)
	}
	for _, t := range tags {
		if utf8.RuneCountInString(t) > maxTagLength {
			return fmt.Errorf("tag exceeds %d characters", maxTagLength)
		}
	}
	return nil
}

// ValidateSource checks that Starlark source is present and within bounds. It
// is a size and presence check only; parsing is the engine's job.
func ValidateSource(src string) error {
	if src == "" {
		return errors.New("source is required")
	}
	if len(src) > MaxSourceBytes {
		return fmt.Errorf("source is %d bytes, over the %d-byte limit", len(src), MaxSourceBytes)
	}
	return nil
}

// ValidateStatus checks that a status value is recognized.
func ValidateStatus(status string) error {
	if !validStatuses[status] {
		return fmt.Errorf("invalid status %q: must be active, deprecated, or superseded", status)
	}
	return nil
}

// ValidateStatusTransition checks whether a status transition is allowed.
func ValidateStatusTransition(from, to string) error {
	allowed, ok := validStatusTransitions[from]
	if !ok || !allowed[to] {
		return fmt.Errorf("invalid status transition from %q to %q", from, to)
	}
	return nil
}

// Script is the live record of one managed script: its identity, and the
// currently served source and parameter contract, which are what a run
// executes.
type Script struct {
	ID          string  `json:"id" example:"script_a1b2c3d4"`
	Name        string  `json:"name" example:"daily-sales-report"`
	DisplayName string  `json:"display_name" example:"Daily Sales Report"`
	Description string  `json:"description" example:"Summarize yesterday's sales by region"`
	Source      string  `json:"source" example:"rows = platform.query(connection='primary', sql='SELECT 1')"`
	Params      []Param `json:"params"`
	// OwnerEmail is the one person a script belongs to: the only caller who
	// edits, runs, and schedules it and reads its runs, administrators and
	// grantees aside. Its definition is readable by everyone signed in
	// (#1866, #2027). An administrator can move it to another owner
	// (Transfer).
	OwnerEmail string `json:"owner_email" example:"jane@example.com"`
	// Category files the script under one lowercase slug, the axis a listing
	// filters on and a reader scans. It is the same axis a resource and an
	// insight carry, written the same way (#1369).
	Category string   `json:"category,omitempty" example:"reporting"`
	Tags     []string `json:"tags" example:"sales,reporting"`
	Enabled  bool     `json:"enabled" example:"true"`
	// Exclusive is the owner's setting for runs of the script overlapping,
	// whatever started them (#1986, #2209). Under refuse the script has at
	// most one open (pending or running) run: a scheduled fire while a run is
	// open is skipped, and run_script or a portal run is refused naming the
	// open run. Under queue a second run is accepted and waits, pending, until
	// no other run of the script is running. Under off runs may overlap and
	// the state check is the only guard.
	Exclusive runexclusive.Mode `json:"exclusive"`
	// IsForm is whether the version the record carries defines form_spec(req)
	// and form_submit(req, values): an endpoint handler on it is a form
	// (#2441). The store writes it from the source on every save.
	IsForm bool `json:"-"`

	// Lifecycle.
	Status       string     `json:"status" example:"active"`
	SupersededBy string     `json:"superseded_by,omitempty" example:"daily-sales-report-v2"`
	DeprecatedAt *time.Time `json:"deprecated_at,omitempty"`

	// Version is the number of the snapshot the live row currently carries,
	// which is the version a run executes: saving a version makes it the
	// version that runs.
	Version int `json:"version" example:"3"`
	// ReleasedVersion is the version the current release of the application
	// the script belongs to pins (#2411), 0 for a script in no released
	// application. Set only by that release. While set it is the version a
	// run executes and an endpoint answers with: saving a version changes
	// nothing live until the next release. RunVersion reads the two.
	ReleasedVersion int `json:"released_version,omitempty" example:"2"`

	CreatedAt time.Time `json:"created_at" example:"2026-08-13T14:30:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-08-13T14:30:00Z"`

	// Library is true for a library: a script with no main(), pure code
	// another script loads by name and version (#1941). It is decided when the
	// script is created and does not change. Loads is the library versions
	// the current source loads, as "<name>@<version>". The store sets both
	// from the source.
	Library bool     `json:"library"`
	Loads   []string `json:"loads"`

	// ResourcePins is the version of each managed resource the source loads
	// as text with load("res:..."), keyed by module (#2113): set by the save
	// that resolved them and written with the version it creates, so every
	// run of that version reads the bytes its save read. Nil on a save that
	// carried none, which keeps the pins of the latest version with the same
	// source.
	ResourcePins map[string]ResourcePin `json:"resource_pins,omitempty"`

	// ChangeSummary is the agreed behavior change the save in progress
	// carries (#1942): what the automation now does differently, in plain
	// language, and ChangeAgreedBy who confirmed that the person it runs for
	// agreed. Both are written onto the version the save creates and never
	// read back onto a script: a version's own record is where they live.
	ChangeSummary  string `json:"-"`
	ChangeAgreedBy string `json:"-"`
	// Tests is the test report the save in progress produced (#1972),
	// written onto the version it creates like the change summary.
	Tests *testreport.Report `json:"-"`
}

// RunVersion is the version a run executes: the version its application's
// current release pins, else the newest saved version.
func (s *Script) RunVersion() int {
	if s.ReleasedVersion > 0 {
		return s.ReleasedVersion
	}
	return s.Version
}

// OwnedBy reports whether the named caller owns this script: the person who,
// with an administrator (an authority the caller applies, not this method),
// edits it, runs it, schedules it and reads its runs. Reading its definition
// takes no ownership (#1866, #2027).
//
// Both sides must be identified. A script whose owner is empty — one authored
// by a principal carrying no email, such as an API key, or one whose owner
// predates this rule — would otherwise belong to every caller the platform
// cannot name either. Such a script is nobody's until an administrator
// transfers it.
func (s *Script) OwnedBy(email string) bool {
	return s != nil && s.OwnerEmail != "" && s.OwnerEmail == email
}

// Validate checks the whole record: name, source, parameter contract,
// tags, the fields that document the script (display name, description,
// category), and status. Mutation surfaces call it on the FINAL state rather than
// field by field as arguments arrive, so a record that was valid before an edit
// and invalid after it is refused — which is the case a per-argument check
// misses, since the offending combination may involve a field the caller never
// sent.
func (s *Script) Validate() error {
	if err := ValidateName(s.Name); err != nil {
		return err
	}
	if err := ValidateSource(s.Source); err != nil {
		return err
	}
	if err := ValidateParams(s.Params); err != nil {
		return err
	}
	if err := ValidateTags(s.Tags); err != nil {
		return err
	}
	if err := validateDisplayName(s.DisplayName); err != nil {
		return err
	}
	if err := validateDescription(s.Description); err != nil {
		return err
	}
	if err := validateCategory(s.Category); err != nil {
		return err
	}
	return ValidateStatus(s.Status)
}

// PrincipalPrefix marks a user id belonging to a managed script rather than a
// person, following the apikey:<name> service-principal convention.
const PrincipalPrefix = "script:"

// Principal is the identity a platform-executed run of this script
// authenticates as.
//
// A script gets its own principal rather than borrowing its owner's so every
// gate, rate limiter, and audit row can tell the two apart: a row reading
// script:daily-sales is a governed automation, and one reading the owner's
// address is that person at a keyboard. The owner stays accountable through the
// script's owner_email, which the run also carries.
func (s *Script) Principal() string { return PrincipalPrefix + s.Name }

// ApplyStatusTransition validates and applies a status change, stamping the
// lifecycle metadata. A no-op when newStatus is empty or unchanged. now is
// passed in for testability. Returns an error on an invalid transition.
func (s *Script) ApplyStatusTransition(newStatus, supersededBy string, now time.Time) error {
	if newStatus == "" || newStatus == s.Status {
		return nil
	}
	if err := ValidateStatus(newStatus); err != nil {
		return err
	}
	if err := ValidateStatusTransition(s.Status, newStatus); err != nil {
		return err
	}
	switch newStatus {
	case StatusActive:
		s.DeprecatedAt = nil
	case StatusDeprecated:
		s.DeprecatedAt = &now
	case StatusSuperseded:
		s.SupersededBy = supersededBy
	}
	s.Status = newStatus
	return nil
}

// ListFilter controls which scripts are returned by List.
type ListFilter struct {
	// OwnerEmail narrows the listing to one person's scripts, which is the
	// whole of visibility: a caller lists their own, and an administrator
	// leaves it empty to list every script on the platform.
	OwnerEmail string
	// IDs narrows the listing to these scripts: a grantee's catalog is the
	// scripts granted to it (#1846). Nil does not narrow; an empty, non-nil
	// set matches nothing.
	IDs     []string
	Enabled *bool  // filter by enabled state
	Status  string // filter by lifecycle status; "" for all
	// Category narrows to one category slug; "" for all. Tags narrows to the
	// scripts carrying ANY of the named tags: a reader filtering by two tags is
	// asking for the union of two shelves, not for the scripts on both.
	Category string
	Tags     []string
	Search   string // free-text search on name, display_name, description
	// Library narrows to libraries when true and to the scripts that run
	// when false (#1941); nil lists both. BehindOn narrows to the scripts
	// loading the named library at a version older than its newest (#3252).
	Library  *bool
	BehindOn string
	// HandlerTypes narrows to the scripts holding a handler of any of these
	// types (endpoint, form, schedule, webhook), and "none" to the scripts
	// holding none (#2435); empty lists every script.
	HandlerTypes []string
	Limit        int // cap the number of rows returned; 0 means the store default
	// Sort names the column to order by and Desc the direction. An empty or
	// unrecognized Sort falls back to the default, most-recently-updated
	// first: a listing answers with the wrong order rather than refusing,
	// because the caller of a listing is a page of a portal and a typo in a
	// query string is not worth a blank screen.
	//
	// Ordering belongs here, and not in the reader, because Limit is applied
	// by the store: sorting a page that the cap already chose orders the 200
	// most recently updated scripts, so "A-Z" would silently mean "A-Z within
	// the most recent 200". ORDER BY moves ahead of LIMIT, in SQL.
	Sort SortColumn
	Desc bool
}

// SortColumn is a column a listing may be ordered by. It is a type rather than
// a string so the set is the type's own and a caller cannot reach a column by
// spelling it: the value that arrives over a query string is resolved through
// ParseSortColumn, which refuses everything not named here.
type SortColumn string

// The orderable columns. Last run is deliberately absent: it is attached to a
// page after the query returns, so ordering by it would order the page rather
// than the listing, which is the defect this type exists to prevent.
const (
	SortUpdatedAt   SortColumn = "updated_at"
	SortCreatedAt   SortColumn = "created_at"
	SortName        SortColumn = "name"
	SortDisplayName SortColumn = "display_name"
	SortOwnerEmail  SortColumn = "owner_email"
)

// sortColumns is the whitelist, keyed by the value a caller sends.
var sortColumns = map[string]SortColumn{
	string(SortUpdatedAt):   SortUpdatedAt,
	string(SortCreatedAt):   SortCreatedAt,
	string(SortName):        SortName,
	string(SortDisplayName): SortDisplayName,
	string(SortOwnerEmail):  SortOwnerEmail,
}

// ParseSortColumn resolves what a caller asked to sort by, reporting whether
// the column was one this package orders on.
//
// It reports rather than substituting, because the two cases want different
// answers: an unrecognized column must leave the filter's Sort EMPTY so the
// store's own default applies (most recently updated first), while
// substituting SortUpdatedAt would leave the direction to the caller's `dir`
// and answer ascending for a filter that named nothing valid. An unknown
// column is still not an error -- a stale link or a typo lists in the default
// order rather than failing.
func ParseSortColumn(v string) (SortColumn, bool) {
	col, ok := sortColumns[v]
	return col, ok
}

// SortColumns returns every orderable column, for the surfaces that document
// or validate the set.
func SortColumns() []SortColumn {
	return []SortColumn{SortName, SortDisplayName, SortOwnerEmail, SortCreatedAt, SortUpdatedAt}
}

// ErrNotFound is what a store write reports when no script bears the ID it was
// given. A delete is the surface that acts on it: the script's page and the
// tool both read the script before removing it, so a delete that finds nothing
// means somebody removed it in between, which is a not-found for the caller
// rather than a failure of the platform.
var ErrNotFound = errors.New("script not found")

// errLibraryNotRun is why a library is never run or scheduled: it has no
// main(), and the scripts that load it do the running (#1941).
var errLibraryNotRun = errors.New("the script is a library, which other scripts load as " +
	"load(\"lib:<name>@<version>\", ...) and which is never run or scheduled itself; run its tests with manage_script command=test")

// Store defines the interface for script persistence. A script name is unique
// within its owner and nowhere else, so every lookup by name names an owner
// too: two analysts may each keep their own "daily-sales".
type Store interface {
	// Create persists a new script and its first version, assigning ID when
	// empty. The author is recorded on that version along with the authority
	// they held, which is what a run of that version presents.
	Create(ctx context.Context, s *Script, author Author) error

	// GetByName retrieves one owner's script by name. Returns nil, nil if not
	// found.
	GetByName(ctx context.Context, ownerEmail, name string) (*Script, error)

	// GetByID retrieves a script by ID. Returns nil, nil if not found.
	GetByID(ctx context.Context, id string) (*Script, error)

	// Update modifies an existing script.
	Update(ctx context.Context, s *Script) error

	// Delete removes a script by ID, and everything that cascades from it: the
	// version history, the schedule, the run history and the carried state. It
	// returns an error wrapping ErrNotFound when no script bears the ID, which
	// is what lets a caller tell "somebody removed it first" from a failure of
	// the platform's own.
	//
	// It reports which of those the script actually had, read in the same
	// transaction as the removal, so the account a surface gives its caller
	// names what went rather than what could have gone (#1593). The report is
	// zero when the delete failed.
	Delete(ctx context.Context, id string) (Removed, error)

	// List returns scripts matching the filter, in the order the filter asks
	// for and most recently updated first when it asks for none.
	List(ctx context.Context, filter ListFilter) ([]Script, error)

	// Count returns how many scripts match the filter, ignoring its Limit.
	//
	// It exists so a listing can say what it truncated. Reporting len(rows)
	// as the total made a deployment past the page cap read its own cap back
	// as the number of scripts it had, with nothing on the page saying so
	// (#1795), and it is what the counts above the listing are computed from.
	Count(ctx context.Context, filter ListFilter) (int, error)

	// CountScheduled returns how many scripts matching the filter carry a
	// cadence, ignoring its Limit. It answers the "scheduled" half of the
	// health line above the listing, which was counted in the browser over
	// the page the cap returned (#1795).
	CountScheduled(ctx context.Context, filter ListFilter) (int, error)

	// Transfer moves a script to a new owner and records the move as a version
	// authored by the administrator making it, whose roles the new version
	// carries: a run presents the authority captured on the version it
	// executes, so a transfer that left the old authority in place would keep
	// running the script as the person who no longer owns it.
	//
	// When the request asks for it, the assets and collections the script's
	// runs created move with it, in the same transaction, and the receipt
	// counts them (#1588).
	Transfer(ctx context.Context, req TransferRequest, author Author) (Transferred, error)
}

// ResourcePin is the version of one managed resource a script version loads
// (#2113).
type ResourcePin struct {
	ResourceID string `json:"resource_id"`
	Version    int    `json:"version"`
}
