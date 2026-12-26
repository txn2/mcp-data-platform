// Package regrecord is the record of one table registration (#1536): what a
// registered table is called, the file it reads and how, and where a
// conversion of that file to Parquet stands (#3147). With it are the statements
// that make and drop the table, and the audit events of both.
package regrecord

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
)

// Source kinds a registration can be built from. They are the two things a
// person can put a file into the platform through.
const (
	// KindResource is a managed resource: a file a person uploaded.
	KindResource = "resource"
	// KindAsset is a portal asset: a file the platform wrote, typically a
	// trino_export or a script's output.
	KindAsset = "asset"
	// KindWebhook is an inbound webhook source (#1870). Its table is a view
	// over every window the source has landed, not a table over one file, and
	// it is created and removed with the source rather than through a
	// registration.
	KindWebhook = "webhook"
)

// Registration records that a source object's directory is readable as a table
// on a connection.
type Registration struct {
	ID           string            `json:"id"`
	SourceKind   string            `json:"source_kind"`
	SourceID     string            `json:"source_id"`
	Connection   string            `json:"connection"`
	Catalog      string            `json:"catalog"`
	Schema       string            `json:"schema"`
	Table        string            `json:"table"`
	Location     string            `json:"location"`
	Columns      []tablecsv.Column `json:"columns"`
	RegisteredBy string            `json:"registered_by"`
	RegisteredAt time.Time         `json:"registered_at"`
	// Follow means the registration is moved to the source's new head
	// directory when a revision or version is written (#1536). It is what a
	// registration gets unless the caller pins it: a person or an agent that
	// replaces a file expects the table over it to read the new contents.
	// Pinned -- follow off -- is the choice for a report that must keep
	// returning the rows it was registered over until somebody decides
	// otherwise.
	Follow bool `json:"follow"`
	// Repair means the registration corrects its file: a version of the source
	// carrying a defect a reader cannot see past, of a kind the platform can
	// correct, is saved corrected as the file's next version and the table is
	// moved onto that version (#1577). Off -- the default, and what a
	// registration made without asking gets -- such a version leaves the
	// registration where it was with the reason recorded on it, because nobody
	// asked for the file to be rewritten.
	//
	// It is on the record because the follow has nothing else to act on: the
	// choice was made once, at a registration, and the versions it applies to
	// arrive afterwards. It does nothing for a registration that is not
	// following, which never meets a new version at all.
	Repair bool `json:"repair"`
	// FollowError is why the last follow did not move the registration, and is
	// empty while it is where the file is. It is kept on the record because a
	// follow never fails the write that triggered it, so the listing has to be
	// able to say what is behind and why without the log of that write.
	FollowError string `json:"follow_error,omitempty"`
	// Format names the reader the table is declared with: "csv", "jsonl" for
	// a JSON-lines file, whose values come back exactly (#1820), or "parquet"
	// (#1833). It is decided by the file, not by the caller, and it is on the
	// record because the CREATE TABLE is written again at every follow and
	// when a failed follow puts a table back.
	Format string `json:"format"`
	// AllVarchar marks a JSON-lines registration made before its columns were
	// typed (#1833), when every column was declared VARCHAR. A follow keeps
	// the rule, so a query written against the table keeps working whatever
	// the next version of the file holds; registering the file again under
	// the same name makes a typed registration in its place.
	AllVarchar bool `json:"all_varchar,omitempty"`
	// Headerless means the CSV's first line is a row, not its header
	// (#3146). ColumnsGiven means the columns are the names the caller gave
	// rather than the file's, so a follow keeps them. Both are kept because
	// every follow reads the next version the way the registration did.
	Headerless   bool `json:"headerless,omitempty"`
	ColumnsGiven bool `json:"columns_given,omitempty"`
	// ConvertedKey is the Parquet file the source was converted to (#3147,
	// #3173), which the table reads; empty for a table over the file itself. It is removed
	// with the registration and replaced by each follow.
	ConvertedKey string `json:"converted_key,omitempty"`
	// Rows is how many rows the last conversion wrote; zero for a table over
	// the file itself.
	Rows int64 `json:"rows,omitempty"`
	// Asked is the columns the caller named, kept while the first conversion
	// has not finished: until then the table has none of its own (#3432).
	Asked []tablecsv.Column `json:"-"`
	// Revision counts the changes of the record. ChangedBy made the last one,
	// empty when the table followed its file.
	Revision  int       `json:"-"`
	ChangedBy string    `json:"-"`
	ChangedAt time.Time `json:"-"`
	Conversion
}

// Conversion is where a conversion of the file to Parquet stands (#3147). A
// conversion runs apart from the request that asked for it; until it is done
// the record says so, and a table it replaces keeps serving the copy before.
type Conversion struct {
	// State is StateConverting while one runs, StateFailed when the last one
	// stopped, and empty when the table reads what the record says.
	State string `json:"state,omitempty"`
	// ReadBytes of TotalBytes is how far it has read the stored file.
	ReadBytes  int64 `json:"read_bytes,omitempty"`
	TotalBytes int64 `json:"total_bytes,omitempty"`
	// Error is why the last one failed.
	Error string `json:"conversion_error,omitempty"`
	// At is when a running conversion last reported; one silent for longer
	// than StaleAfter stopped with the replica that ran it.
	At time.Time `json:"-"`
	// Token names the conversion the record is waiting on: a later one takes
	// its place, and the one it replaced stops at its next report.
	Token string `json:"-"`
}

// The states of a conversion.
const (
	StateConverting = "converting"
	StateFailed     = "failed"
)

// StaleAfter is how long a running conversion may go without reporting
// before it is read as stopped: it reports every few seconds while it runs.
const StaleAfter = 2 * time.Minute

// interrupted is the reason a conversion a stopped replica was running fails.
const interrupted = "The conversion stopped before it finished: the platform restarted while it ran. Register the file again."

// Now is the conversion as of now: a running one that stopped reporting
// stopped with the replica that ran it, and reads as failed.
func (c Conversion) Now(now time.Time) Conversion {
	if c.State == StateConverting && now.Sub(c.At) > StaleAfter {
		c.State, c.Error = StateFailed, interrupted
	}
	return c
}

// Sentence says, as every surface reports it, where the registration's
// conversion stands as of now: how far a running one has read and when the
// table is there, or why the last one failed. Empty when the table reads what
// the record says.
func (r Registration) Sentence(now time.Time) string {
	c := r.Now(now)
	switch {
	case c.State == StateFailed && r.Created():
		return "The conversion of the new version to Parquet failed: " + c.Error + " The table still reads the version before."
	case c.State == StateFailed:
		return "The conversion to Parquet failed: " + c.Error
	case c.State != StateConverting:
		return ""
	}
	s := "Converting the file: " + c.Progress() + "."
	if r.Created() {
		return s + " The table reads the version before until the conversion finishes."
	}
	return s + " The table appears when the conversion finishes."
}

// ConvertedBecause says why the table reads a converted copy of the file at
// headKey rather than the file, with names and types in backquotes, or is
// empty when it reads the file.
func (r Registration) ConvertedBecause(headKey string) string {
	if r.ConvertedKey == "" {
		return ""
	}
	again, also := "", "."
	if r.Follow {
		again = " The copy is made again with each new version of the file."
		also = ", and is made again with each new version of the file."
	}
	if names, types := unsignedColumns(r.Columns); len(names) > 0 {
		as := " as an unsigned integer"
		if len(names) > 1 {
			as = " as unsigned integers"
		}
		return "The file stores " + wordList(names) + as + ", which the query engine reads back wrongly. " +
			"The copy holds the same values as " + wordList(types) + also
	}
	if fileread.FormatOf("", headKey) == fileread.FormatParquet {
		// Which columns they are is recorded when the first conversion is done.
		return "The file stores unsigned integers, which the query engine reads back wrongly." + again
	}
	typed := func(c tablecsv.Column) bool { return c.Type != tablecsv.ColumnType }
	if r.ColumnsGiven && !tablecsv.IsGzipName(headKey) && slices.ContainsFunc(r.Columns, typed) {
		return "The CSV's columns were given types, and a CSV read directly has only text." + again
	}
	return "The CSV is compressed, or too large to read directly." + again
}

// maxNamed is how many columns a sentence names before it counts the rest: a
// file may hold thousands.
const maxNamed = 10

// unsignedColumns lists the columns a file stores as unsigned integers, the
// first maxNamed of them by name, and the types the copy holds them as.
func unsignedColumns(cols []tablecsv.Column) (names, types []string) {
	for _, c := range cols {
		if c.StoredAs == "" {
			continue
		}
		names = append(names, "`"+c.Name+"`")
		if t := "`" + c.Type + "`"; !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if more := len(names) - maxNamed; more > 0 {
		names = append(names[:maxNamed], strconv.Itoa(more)+" more")
	}
	return names, types
}

// wordList joins names the way a sentence lists them.
func wordList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// percent is a whole, the unit a progress is read in.
const percent = 100

// Progress is how far a running conversion has read, as a person reads it:
// "38% (812 MB of 2.1 GB)", or "started" before its first report.
func (c Conversion) Progress() string {
	if c.TotalBytes <= 0 {
		return "started"
	}
	pct := min(c.ReadBytes*percent/c.TotalBytes, percent)
	return strconv.FormatInt(pct, decimal) + "% (" + Bytes(c.ReadBytes) + " of " + Bytes(c.TotalBytes) + ")"
}

// The forms a size is written in.
const (
	decimal = 10
	bitSize = 64
	// wholeAbove is the size past which a size is written with no decimal;
	// under it, a kilobyte size keeps none either and the rest keep one.
	wholeAbove = 100
	units      = "kMGTPE"
	space      = " "
)

// Bytes renders a size in the unit a person reads it in.
func Bytes(n int64) string {
	const unit = 1000
	if n < unit {
		return strconv.FormatInt(n, decimal) + space + "B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	value := float64(n) / float64(div)
	suffix := space + units[exp:exp+1] + "B"
	if value >= wholeAbove || exp == 0 && value >= decimal {
		return strconv.FormatFloat(value, 'f', 0, bitSize) + suffix
	}
	return strconv.FormatFloat(value, 'f', 1, bitSize) + suffix
}

// Created reports whether the registration's table was ever created. Only
// one written waiting on its first conversion was not: it carries a
// conversion state and no columns yet, where every table declares at least
// one.
func (r Registration) Created() bool {
	return r.State == "" || len(r.Columns) > 0
}

// FormatOrDefault is the registration's format, reading a record written
// before formats existed as the CSV it was.
func (r Registration) FormatOrDefault() string {
	return formatOrDefault(r.Format)
}

// formatOrDefault reads an unset format as FormatCSV.
func formatOrDefault(format string) string {
	if format == "" {
		return fileread.FormatCSV
	}
	return format
}

// QualifiedName is the table as a query names it.
func (r Registration) QualifiedName() string {
	return r.Catalog + "." + r.Schema + "." + r.Table
}

// IsStale reports whether the registration still points at the source's
// current content.
//
// A resource revision and an asset version both write a new object under a new
// directory and move the head key to it. The table keeps serving the directory
// it was registered against, which is the revision that was current then --
// correct SQL over the wrong bytes, and nothing about the table says so. This
// compares the recorded location against the directory of the head key the
// source carries now; re-registering targets the current head.
//
// An overwrite in place is not staleness: replacing the object at the same key
// changes what the table returns on the next query, with no re-registration,
// which is what makes a repeating vendor drop a re-upload rather than a chore.
func (r Registration) IsStale(bucket, currentHeadKey string) bool {
	if r.SourceKind == KindWebhook {
		return false
	}
	dir := DirectoryOf(currentHeadKey)
	if dir == "" {
		return true
	}
	current := LocationURI(bucket, dir)
	return r.Location != current && !fileread.IsConvertedLocation(r.Location, current)
}

// LocationURI renders the external location a directory in a bucket is
// addressed by.
func LocationURI(bucket, dir string) string {
	return "s3://" + bucket + "/" + dir
}

// DirectoryOf returns the directory portion of an object key, with its
// trailing slash. A key with no directory yields the empty string, which no
// registration can be built on.
func DirectoryOf(key string) string {
	idx := strings.LastIndex(key, "/")
	if idx < 0 {
		return ""
	}
	return key[:idx+1]
}

// Store persists registrations.
//
