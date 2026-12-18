// Package tableregister makes a file already in object storage readable as a
// table, without copying it and without giving anything a write tool.
//
// A managed resource and a portal asset are both stored as one object under a
// per-object directory. Trino's Hive connector reads CSV from an external
// location, so "make this file queryable" is a CREATE TABLE naming that
// directory: no ingestion, no copy, and the table tracks whatever the object
// holds now. One registrar serves both kinds because a registration says the
// same thing about either.
//
// What the registrar does NOT do is decide who may register. Every entry point
// -- the resources REST API, the asset REST API, the manage_table tool --
// resolves its own caller and hands one in; the registrar applies the persona
// connection boundary to that caller and refuses on anything it cannot
// establish.
package tableregister

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
)

// Source kinds a registration can be built from; see regrecord.
const (
	KindResource = regrecord.KindResource
	KindAsset    = regrecord.KindAsset
	KindWebhook  = regrecord.KindWebhook
)

// The formats a registration reads a file in; see fileread.
const (
	FormatCSV       = fileread.FormatCSV
	FormatJSONLines = fileread.FormatJSONLines
	FormatParquet   = fileread.FormatParquet
)

// Column is one column a registered table declares; see tablecsv.Column.
type Column = tablecsv.Column

// Registration records that a source object's directory is readable as a
// table on a connection; see regrecord.
type Registration = regrecord.Registration

// Conversion is where a conversion to Parquet stands; see regrecord.
type Conversion = regrecord.Conversion

// The states of a conversion; see regrecord.
const (
	StateConverting = regrecord.StateConverting
	StateFailed     = regrecord.StateFailed
)

// LocationURI renders the external location a directory in a bucket is
// addressed by.
func LocationURI(bucket, dir string) string { return regrecord.LocationURI(bucket, dir) }

// DirectoryOf returns the directory portion of an object key, with its
// trailing slash, or "" for a key with none.
func DirectoryOf(key string) string { return regrecord.DirectoryOf(key) }

// Result is one completed registration: the record, the source it was built
// over, and what a correction of that source changed.
//
// Source is not always the source that was handed in. A file that had to be
// corrected first is registered over the version the correction wrote, and a
// surface reporting on the registration -- whether it is stale, which object
// it reads -- has to be looking at that version rather than the one it asked
// about.
type Result struct {
	Registration
	Source Source `json:"-"`
	// Correction is what saving a corrected version changed, or nil when the
	// file was registered exactly as it was stored.
	//
	// It is not called Repair. The embedded Registration carries a Repair of
	// its own -- the standing choice this registration was made with (#1577) --
	// and two fields under one name at two depths is a shadow in Go and a
	// dropped field in JSON: encoding/json keeps the shallower tag and emits
	// neither the report nor the choice.
	Correction *RepairReport `json:"correction,omitempty"`
	// Siblings is what a replacing registration found about the OTHER
	// registrations on the connection after its DROP ran (#1546): one outcome
	// per table that no longer exists. Empty when every other table is still
	// there, and always empty for a registration that replaced nothing.
	Siblings []FollowOutcome `json:"siblings,omitempty"`
	// Warnings are what the registration noticed and did nothing about: a
	// first line that reads like a row when header was left out (#3146).
	Warnings []string `json:"warnings,omitempty"`
}

// RepairReport is what saving a corrected version of a file changed; see
// regrecord.
type RepairReport = regrecord.RepairReport

// Insert is expected to fail when the name is already claimed; the registrar
// turns that into a refusal naming the holder rather than silently replacing a
// table someone else registered.
type Store interface {
	Insert(ctx context.Context, r Registration) error
	Get(ctx context.Context, id string) (*Registration, error)
	// ByName returns the registration holding a name on a connection, or nil
	// when the name is free.
	ByName(ctx context.Context, connection, catalog, schema, table string) (*Registration, error)
	// BySource returns every registration of one resource or asset.
	BySource(ctx context.Context, kind, sourceID string) ([]Registration, error)
	// ForSources returns the registrations of many sources of one kind, keyed
	// by source id. It is the read a list view and a search result set use, so
	// a page of hits costs one query rather than one per hit.
	ForSources(ctx context.Context, kind string, sourceIDs []string) (map[string][]Registration, error)
	// List returns a page of registrations across every source, newest first,
	// with the total the filter matched.
	//
	// It is the only read here that is not keyed by one source or one name,
	// which is why nothing could answer "what is registered on this platform"
	// before it: the scratch schema is shared, so a reader could query a table
	// through Trino that no surface would list (#1472).
	List(ctx context.Context, f Filter) ([]Registration, int, error)
	// Relocate moves a registration onto a new directory with the format and
	// columns the file there declares, and clears the failure of any earlier
	// follow. It is the store half of a follow (#1536): the table was already
	// moved by the DDL, and the row has to say what the table now reads.
	// With moved.Token set it writes only while the registration still waits
	// on that conversion, and is ErrNotFound once a later one took its place.
	Relocate(ctx context.Context, id string, moved Registration) error
	// ClaimConversion makes the conversion named by token the one the
	// registration waits on, at no bytes read of total; an earlier one stops
	// at its next report. ReportConversion records how far that one is, or
	// that it failed, and is false once the registration waits on it no more.
	ClaimConversion(ctx context.Context, id, token string, total int64) error
	ReportConversion(ctx context.Context, id string, c Conversion) (bool, error)
	// RecordFollowFailure keeps why a follow did not move a registration, so
	// a listing reports it behind the file with the reason.
	RecordFollowFailure(ctx context.Context, id, reason string) error
	Delete(ctx context.Context, id string) error
}

// Filter narrows a cross-source listing.
type Filter struct {
	// AllConnections lifts the connection boundary, which is what an
	// administrator gets.
	//
	// It is a flag rather than a nil Connections slice because the two states
	// it separates are opposites and both are reachable: a persona granted no
	// connection reaches nothing, and an administrator reaches everything.
	// Reading one as the other would either hide every table from an operator
	// or show every table to a persona that may query none of them.
	AllConnections bool
	// Connections is what the caller may see when AllConnections is not set.
	Connections []string
	// SourceKind limits the listing to KindResource or KindAsset. Empty spans
	// both, which is the point of the listing.
	SourceKind string
	// SourceID limits the listing to the registrations of one source; it is
	// read with SourceKind.
	SourceID string
	// Persona limits the listing to tables registered under a persona, which
	// is the prefix every such table's name carries (#2136).
	Persona string
	// Query matches the qualified name -- catalog, schema and table -- without
	// regard to case.
	Query string
	// Limit and Offset page the result. A Limit at or below zero takes
	// DefaultListLimit, and one above MaxListLimit takes that: the caller of a
	// listing does not get to ask for the whole table.
	Limit  int
	Offset int
}

// The bounds a listing page is served within.
const (
	// DefaultListLimit is the page size a caller who names none gets.
	DefaultListLimit = 50
	// MaxListLimit is the largest page the store will build, whatever was
	// asked for.
	MaxListLimit = 200
)

// EffectiveLimit is the page size a filter resolves to.
func (f Filter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultListLimit
	}
	if f.Limit > MaxListLimit {
		return MaxListLimit
	}
	return f.Limit
}

// Errors the registrar returns. Every surface renders these, so the wording a
// person sees comes from one place.
var (
	// ErrNameTaken is returned when the unique index on the table name
	// rejects an insert. The registrar checks for a holder before it writes;
	// this is the race between that check and the store's write, and it must
	// not surface as a bare constraint violation.
	ErrNameTaken = errors.New("that table name was registered by someone else while this registration was being made")

	// ErrNotFound is returned for a registration id that does not exist.
	ErrNotFound = errors.New("registration not found")

	// ErrNoScratchTarget means the connection has no scratch: block, so
	// nothing can be registered on it.
	ErrNoScratchTarget = errors.New("this connection has no scratch catalog and schema configured, so a table cannot be registered on it")

	// ErrConnectionReadOnly means the connection names a scratch target but
	// will not run the statement that creates the table.
	//
	// It is the sibling of ErrNoScratchTarget and is answered the same way: a
	// fact about the connection, knowable before the request, that no retry
	// and no different table name changes. Without it the refusal arrived from
	// the Trino interceptor as an unclassified error, which the HTTP surface
	// could only report as a 500 "the registration could not be completed" --
	// a configuration fact rendered as a platform outage, with the one word
	// that explains it ("read-only") dropped on the way out.
	ErrConnectionReadOnly = errors.New("this connection is read-only, so a table cannot be created on it; ask an administrator for a connection that accepts writes")

	// ErrConnectionDenied means the caller's persona is not granted the
	// connection. It is the same boundary a tool call meets.
	ErrConnectionDenied = errors.New("your persona is not granted this connection")

	// ErrNotTabular means the source object is not a CSV, a JSON-lines or a
	// Parquet file, the formats a registration can be built from.
	ErrNotTabular = errors.New("only a CSV, a JSON-lines or a Parquet file can be registered as a table")

	// ErrEmptyHeader means the object had no header row to take columns from.
	ErrEmptyHeader = tablecsv.ErrEmptyHeader

	// ErrNoIdentity means the call carried no identity to register under.
	// Registration records who made it and decides replacement on that, so an
	// anonymous registration would be one nobody owns and anyone could take
	// over.
	ErrNoIdentity = errors.New("registering a table needs a signed-in identity")

	// ErrBadReference means the reference a caller passed is not one this
	// platform issues, or names something that is not a stored file. It is
	// separate from ErrNoSuchFile because the caller can see the difference
	// themselves: the string they sent is malformed, so telling them so
	// discloses nothing they did not already have.
	ErrBadReference = errors.New("not a reference to a stored file")

	// ErrNoSuchFile is the one answer to a reference that resolves to a record
	// this caller may not register: one that does not exist, one that was
	// deleted, and one that exists but belongs to somebody else are answered
	// identically, so the surface never confirms the existence of a record the
	// caller cannot act on. It is what `fetch` does with a reference outside
	// the caller's reach, held to here for the same reason.
	ErrNoSuchFile = errors.New("that reference names no stored file you can register")

	// ErrNeedsRepair marks the refusal of a file that cannot be read as a
	// table the way it is stored but could be if a corrected version of it
	// were saved first. Both surfaces match on it to offer that correction,
	// rather than leaving a person with a refusal and nothing to do about it.
	ErrNeedsRepair = errors.New("this file needs correcting before it can be read as a table")

	// ErrRefused marks a refusal the caller can act on -- a name already
	// taken, a sibling object in the way -- as opposed to a failure of the
	// platform. Every such refusal wraps it, so a surface can answer with a
	// status that says "your request was understood and declined" rather than
	// reporting a store outage as a conflict, or the reverse.
	ErrRefused = errors.New("registration refused")
)

// refusedf builds a caller-actionable refusal carrying ErrRefused.
//
// The sentinel's own text is dropped from the rendering: it exists for
// errors.Is, and prefixing every message with "registration refused:" would
// put a label in front of the sentence that already says what to do.
func refusedf(format string, args ...any) error {
	return &refusal{reason: fmt.Sprintf(format, args...)}
}

// needsRepairf builds a refusal of a file the platform could register if it
// saved a corrected version of it first. It answers to ErrNeedsRepair as well
// as to ErrRefused, which is how a surface knows to offer the correction.
func needsRepairf(format string, args ...any) error {
	return &refusal{reason: fmt.Sprintf(format, args...), repairable: true}
}

// failedf wraps a failure of the PLATFORM -- a store that stopped answering, a
// coordinator that would not run a statement -- with the stage of the
// registration it happened at.
//
// The wrapped text is unchanged, so the log line and the audit event carry the
// whole error as before. The stage is the half a caller can be told: it names
// where the registration stopped without the store or driver text that says
// so, which may carry topology they should not see. A 500 whose detail was
// "the registration could not be completed" gave a person nothing to act on
// and support nothing to triage from (#1775).
func failedf(stage string, err error) error {
	return &failure{stage: stage, err: err}
}

// failure is a platform failure that knows which stage it happened at.
type failure struct {
	stage string
	err   error
}

func (e *failure) Error() string { return e.stage + ": " + e.err.Error() }
func (e *failure) Unwrap() error { return e.err }

// StageOf names the stage a platform failure stopped at, or "" for an error
// that is not one. A surface renders it to a caller; the wrapped error is not
// rendered anywhere a caller reads.
func StageOf(err error) string {
	var f *failure
	if errors.As(err, &f) {
		return f.stage
	}
	return ""
}

// refusal is a caller-actionable refusal that reads as its own sentence and
// still answers to ErrRefused.
type refusal struct {
	reason string
	// repairable marks the subset the platform can offer a correction for.
	repairable bool
}

func (e *refusal) Error() string { return e.reason }

// Is reports the sentinels a surface matches on.
func (e *refusal) Is(target error) bool {
	return target == ErrRefused || (e.repairable && target == ErrNeedsRepair)
}
