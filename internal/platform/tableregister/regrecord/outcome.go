package regrecord

import (
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

// FollowOutcome is what a write did to one registration over the file it
// changed: the table followed, is pinned and now behind, or follows and could
// not be moved.
type FollowOutcome struct {
	RegistrationID string `json:"registration_id"`
	// Table is the qualified name a query writes, and Connection where it
	// lives; together they name the table the way every surface does.
	Table      string `json:"table"`
	Connection string `json:"connection"`
	// Followed means the table now reads the version the write produced.
	Followed bool `json:"followed"`
	// Version is the version the write produced, which a followed table now
	// reads and a table that did not follow is behind.
	Version int `json:"version"`
	// Pinned means the registration was made without follow, so it stays on
	// the version it was registered over by design.
	Pinned bool `json:"pinned,omitempty"`
	// Reason is why a following registration was not moved, or, on a pinned
	// one, why it does not read the version it was registered over alone: a
	// directory versions of the file were written into together (#1851).
	// Empty when it followed, and on a pinned one that reads its version.
	Reason string `json:"reason,omitempty"`
	// ColumnsChanged means the new version's header differs from the one the
	// table declared, so the table was rebuilt with the new columns.
	ColumnsChanged bool `json:"columns_changed,omitempty"`
	// ColumnChanges says how: the columns the new version added, the ones it
	// removed, and the ones whose type changed (#1833). A query that breaks on
	// a follow is explained by it.
	ColumnChanges string `json:"column_changes,omitempty"`
	// Missing means the table this registration names no longer exists on
	// its connection: a write that ran DROP TABLE on the connection found it
	// gone afterwards (#1546). Reason says which write. The registration is
	// kept, with the reason recorded on it, so the listing says so too.
	Missing bool `json:"missing,omitempty"`
	// Repaired is what a correction of the new version changed, when the
	// version arrived with a defect a reader cannot see past and a
	// registration carrying the repair choice had it corrected (#1577).
	//
	// It is carried by one outcome, not by every table over the file: the
	// corrected version is a fact about the file, and the registration whose
	// repair choice produced it is the one that saved it (#1583).
	Repaired string `json:"repaired,omitempty"`
	// Converting means the new version is being converted to Parquet apart
	// from the write (#3147); the table reads the version before until the
	// conversion is done.
	Converting bool `json:"converting,omitempty"`
	// Changed means somebody changed the registration while it was moved, so
	// nothing was recorded.
	Changed bool `json:"-"`
}

// Sentence renders the outcome as the write reports it: the table, what
// happened to it, what to do when something is left to do, and -- on the one
// outcome that carries it -- what a correction of the new version changed.
func (o FollowOutcome) Sentence() string {
	s := o.tableSentence()
	if o.Repaired != "" {
		s += space + o.Repaired
	}
	return s
}

// tableSentence is what happened to this one table.
func (o FollowOutcome) tableSentence() string {
	name := o.Table + " on " + o.Connection
	switch {
	case o.Followed:
		s := name + " now reads version " + strconv.Itoa(o.Version) + "."
		switch {
		case o.ColumnChanges != "":
			s += " Its columns changed with the file: " + o.ColumnChanges + "."
		case o.ColumnsChanged:
			s += " Its columns changed with the file."
		}
		return s
	case o.Converting:
		return name + " is being converted to read version " + strconv.Itoa(o.Version) +
			"; it reads the version before until the conversion is done."
	case o.Missing:
		return name + " no longer exists: " + o.Reason + " Register it again to restore it."
	case o.Pinned && o.Reason != "":
		return name + " is pinned, but it does not read the version it was registered over alone: " + o.Reason +
			" Register it again to point it at one version, with follow left on if it should keep up with the file."
	case o.Pinned:
		return name + " is pinned to the version it was registered over and is now behind this file;" +
			" register it again to move it, with follow left on if it should keep up with the file."
	default:
		return name + " follows this file but could not be moved to version " + strconv.Itoa(o.Version) +
			": " + o.Reason + " It is behind the file until it is registered again."
	}
}

// Sentences renders every outcome, in order, as the lines a write's result
// carries.
func Sentences(outcomes []FollowOutcome) []string {
	if len(outcomes) == 0 {
		return nil
	}
	out := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		out = append(out, o.Sentence())
	}
	return out
}

// SameColumns reports whether two column lists declare the same table. What a
// file stores a column as before it is converted is not part of that.
func SameColumns(a, b []tablecsv.Column) bool {
	return slices.EqualFunc(a, b, func(x, y tablecsv.Column) bool { return x.Name == y.Name && x.Type == y.Type })
}

// OutcomeOf is the outcome of a write for one registration, before anything
// happened to it.
func OutcomeOf(reg Registration, version int) FollowOutcome {
	return FollowOutcome{RegistrationID: reg.ID, Table: reg.QualifiedName(), Connection: reg.Connection, Version: version}
}

// RepairReport is what saving a corrected version of a file changed, which
// version it was saved as, and what that version did to the other tables
// registered over the file.
type RepairReport struct {
	tablecsv.NormalizeReport
	Version int `json:"version"`
	// Followed is what writing the corrected version did to every OTHER
	// registration over the file (#1536): a following one was moved onto it,
	// a pinned one is now behind it. The registration the correction was made
	// for is not among them, being current by construction.
	Followed []FollowOutcome `json:"followed,omitempty"`
}

// Summary renders the correction as the sentence a person whose file changed
// is told, in both surfaces, followed by what it did to the other tables over
// the file.
func (r *RepairReport) Summary() string {
	if r == nil {
		return ""
	}
	s := "Saved version " + strconv.Itoa(r.Version) + " of this file, which " + RepairSummary(r.NormalizeReport) +
		". The file as it was uploaded is still there as the version before it."
	if lines := Sentences(r.Followed); len(lines) > 0 {
		s += space + strings.Join(lines, space)
	}
	return s
}

// RepairSummary says what a correction did, in the terms the person who
// uploaded the file would use. It is also the change summary the version trail
// records, so the version panel and the registration message agree.
func RepairSummary(report tablecsv.NormalizeReport) string {
	parts := make([]string, 0, 3)
	if report.FromLineEndings != "" {
		parts = append(parts, "rewrote the "+report.FromLineEndings+" line endings as newlines")
	}
	if report.RowsRepaired > 0 {
		parts = append(parts, "put "+plural(report.RowsRepaired, "row", "rows")+" back onto one line")
	}
	if report.FromEncoding != "" {
		parts = append(parts, "converted the text from "+report.FromEncoding+" to UTF-8")
	}
	if len(parts) == 0 {
		return "rewrote it as a plain UTF-8 CSV"
	}
	return tablecsv.JoinAnd(parts)
}

// plural renders a count with the form it reads with ("1 row", "2 rows").
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + space + many
}

// RepairRegistrant is the registration a correction of a defective new version
// is made for: the oldest following one carrying the repair choice. Nil means
// no registration over this file asked for it to be corrected, and a defective
// version then leaves every table where it was, exactly as it does today.
//
// One registration answers for the whole file, because the correction is a new
// version of the file rather than something each table gets its own copy of.
// Its registrant is who that version is written under, which is the identity a
// follow already acts and is audited under.
//
// Which one is chosen here rather than taken from the order the rows arrived
// in. A person's file must not be rewritten under a different name depending
// on how a query sorted, and the store's own order is newest first -- so
// taking the first row would attribute the correction to whoever registered
// most recently. The oldest is the standing choice: the registration that has
// been asking for this file to be corrected the longest.
func RepairRegistrant(regs []Registration, exceptID string) *Registration {
	var oldest *Registration
	for i := range regs {
		reg := &regs[i]
		if reg.ID == exceptID || !reg.Follow || !reg.Repair {
			continue
		}
		if oldest == nil || registeredBefore(*reg, *oldest) {
			oldest = reg
		}
	}
	return oldest
}

// registeredBefore orders two registrations by when they were made, with the
// id breaking a tie so two made in the same instant still resolve the same way
// on every read.
func registeredBefore(a, b Registration) bool {
	if !a.RegisteredAt.Equal(b.RegisteredAt) {
		return a.RegisteredAt.Before(b.RegisteredAt)
	}
	return a.ID < b.ID
}
