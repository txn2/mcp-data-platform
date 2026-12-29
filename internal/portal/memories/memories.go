// Package memories serves the page of what a person's assistant remembers about
// them (#3341): the list, one memory with who can read it, and correcting,
// forgetting, bringing back and deleting one. Everything here is the caller's
// own; a memory of somebody else answers like one that is not there.
package memories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/memory"
)

// Where a memory stands, in the order a person looks at them.
const (
	OutOfDate = "out_of_date"
	InUse     = "in_use"
	Replaced  = "replaced"
	Forgotten = "forgotten"
)

var toCheckFirst = []string{OutOfDate, InUse, Replaced, Forgotten}

var statusWords = map[string]string{
	memory.StatusActive: InUse, memory.StatusStale: OutOfDate, memory.StatusSuperseded: Replaced, memory.StatusArchived: Forgotten,
}

// insightApplied is an insight that a page or the catalog holds now.
const insightApplied = "applied"

// insightWords are the words of the insight pages for where a review stands.
var insightWords = map[string]string{
	"pending": "waiting", "approved": "approved", insightApplied: insightApplied, "rejected": "declined", "superseded": "outdated",
}

// Row is a memory in the list.
type Row struct {
	ID string `json:"id" example:"m_71c2"`
	// Name is its first sentence.
	Name   string `json:"name" example:"I want charts with the exact number at the end of each bar"`
	Status string `json:"status" enums:"out_of_date,in_use,replaced,forgotten" example:"in_use"`
	Kind   string `json:"kind" enums:"personal_preference,episodic_event,business_knowledge,operational_rule,schema_entity" example:"personal_preference"`
	// Tables are those it is about.
	Tables []records.Table `json:"tables"`
	// Since is when the assistant noted it.
	Since time.Time `json:"since"`
	// Insight is where the review stands of one that is also an insight, and
	// taken_back for one that was forgotten.
	Insight string `json:"insight,omitempty" enums:"waiting,approved,applied,declined,outdated,taken_back" example:"waiting"`
	May     May    `json:"may"`
	Version string `json:"version" example:"5b8a0c1fd2e39a77"`

	of *records.Record
}

// May says what can be done with a memory now.
type May struct {
	Correct    bool `json:"correct"`
	StillRight bool `json:"still_right"`
	Forget     bool `json:"forget"`
	Remember   bool `json:"remember"`
	Delete     bool `json:"delete"`
}

// Readers is who can read a memory. An administrator always can.
type Readers struct {
	// Who is you, assistant for you and your assistant, reviewers when the
	// people who review insights can too, or everyone.
	Who string `json:"who" enums:"you,assistant,reviewers,everyone" example:"assistant"`
	// Persona is set when the assistants of people with this persona get it
	// too, when they use one of its tables.
	Persona string `json:"persona,omitempty" example:"analyst"`
}

// Newer is the memory that took the place of another.
type Newer struct {
	ID     string `json:"id" example:"m_81aa"`
	Name   string `json:"name" example:"I work with the stores in the East and in the North"`
	Status string `json:"status" example:"in_use"`
	// Deleted is set when it is gone, and Name is then empty.
	Deleted bool `json:"deleted"`
}

// Changed is a change that an administrator made to a memory.
type Changed struct {
	By string    `json:"by" example:"dana@example.com"`
	At time.Time `json:"at"`
}

// Item is a memory on its own page.
type Item struct {
	Row
	Text string `json:"text" example:"I want charts with the exact number at the end of each bar."`
	// NameIsAll is set when the name says all of the text.
	NameIsAll bool `json:"name_is_all"`
	// Why says which table made it doubtful.
	Why     string  `json:"why,omitempty" example:"The table sales_2024_old is marked as Outdated."`
	Newer   *Newer  `json:"newer,omitempty"`
	Readers Readers `json:"readers"`
	// Used is set when the assistant uses it. One that may be out of date is
	// left out, except when everybody finds it as an applied insight.
	Used bool `json:"used"`
	// DeletedAt is when a forgotten one is deleted by itself.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	// Kinds are those it can be given when it is corrected.
	Kinds []string `json:"kinds,omitempty" example:"personal_preference"`
	// Changed is the last change that an administrator made, left out when none
	// did.
	Changed *Changed `json:"changed,omitempty"`
}

// Store reads and changes a person's memories.
type Store struct {
	DB *sql.DB
	// Own changes them.
	Own *records.Changer
	// Kept is how long a forgotten memory is kept, 0 for always.
	Kept time.Duration
}

// ErrNotThere is for a memory that is not there or is somebody else's.
var ErrNotThere = errors.New("this memory is not here")

// RefusedError is what a person did wrong, in a sentence for them.
type RefusedError struct{ Msg string }

// Error implements the error interface.
func (e *RefusedError) Error() string { return e.Msg }

// ConflictError refuses a change because of where the memory stands.
type ConflictError struct{ Msg string }

// Error implements the error interface.
func (e *ConflictError) Error() string { return e.Msg }

func rowOf(r *records.Record) Row {
	out := Row{ID: r.ID, Name: r.Name(), Status: statusWords[r.Status], Kind: r.Sink, Tables: r.Tables(), Since: r.CreatedAt, Version: r.Version(), of: r}
	if r.Insight() {
		if out.Insight = insightWords[r.ReviewStatus()]; r.TakenBack() {
			out.Insight = "taken_back"
		}
	}
	live := out.Status == InUse || out.Status == OutOfDate
	out.May = May{
		Correct: live && !r.Insight(), StillRight: out.Status == OutOfDate, Forget: live,
		// A declined insight comes back by correcting it, not by itself.
		Remember: out.Status == Forgotten && out.Insight != "declined", Delete: !live,
	}
	return out
}

// tableField is what a list is filtered and sorted by the tables with.
const tableField = "table"

var listed = listquery.Memory[Row]{
	Text: func(r Row) []string {
		out := make([]string, 0, len(r.Tables))
		out = append(out, r.of.Text)
		for _, t := range r.Tables {
			out = append(out, t.Name)
		}
		return out
	},
	Filters: map[string]func(Row) []string{
		"status": func(r Row) []string { return []string{r.Status} },
		"kind":   func(r Row) []string { return []string{r.Kind} },
		tableField: func(r Row) []string {
			out := make([]string, 0, len(r.Tables))
			for _, t := range r.Tables {
				out = append(out, t.Reference)
			}
			return out
		},
	},
	Times: map[string]func(Row) time.Time{"since": func(r Row) time.Time { return r.Since }},
	Sorts: map[string]func(a, b Row) int{
		"name":   by(func(r Row) string { return r.Name }),
		"status": func(a, b Row) int { return slices.Index(toCheckFirst, a.Status) - slices.Index(toCheckFirst, b.Status) },
		"kind":   by(func(r Row) string { return r.Kind }),
		"since":  func(a, b Row) int { return a.Since.Compare(b.Since) },
		tableField: by(func(r Row) string {
			if len(r.Tables) == 0 {
				return "\uffff" // those without a table come last
			}
			return r.Tables[0].Name
		}),
	},
	Default: func(a, b Row) int {
		if order := b.Since.Compare(a.Since); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	},
}

func by(of func(Row) string) func(a, b Row) int {
	return func(a, b Row) int { return strings.Compare(strings.ToLower(of(a)), strings.ToLower(of(b))) }
}

// Page is the answer of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
}

// List answers a request for the list of who.
func (s *Store) List(ctx context.Context, who string, req listquery.Request) (*Page, error) {
	found, err := records.Read(ctx, sharedtx.Over(s.DB), memory.WrittenBy("m.created_by", who), req.Query != "", false)
	if err != nil {
		return nil, fmt.Errorf("listing memories: %w", err)
	}
	rows, names := make([]Row, 0, len(found)), map[string]string{}
	for _, r := range found {
		row := rowOf(r)
		for _, t := range row.Tables {
			names[t.Reference] = t.Name
		}
		rows = append(rows, row)
	}
	l := listed
	l.Labels = map[string]func(string) string{tableField: func(v string) string { return names[v] }}
	out := &Page{}
	out.Items, out.Counts = l.Of(rows, req)
	return out, nil
}

// earlierReason is what earlier releases kept for every doubtful memory.
const earlierReason = "entity changed or deprecated"

// One is a memory on its own page.
func (s *Store) One(ctx context.Context, who, id string) (*Item, error) {
	r, err := records.One(ctx, sharedtx.Over(s.DB), id)
	if err != nil {
		return nil, err
	}
	if r == nil || !r.WrittenBy(who) {
		return nil, ErrNotThere
	}
	_, rest := sentence.First(r.Text)
	out := &Item{Row: rowOf(r), Text: r.Text, NameIsAll: rest == "", Readers: readersOf(r)}
	out.of = nil
	out.Used = out.Status == InUse || out.Status == OutOfDate && out.Insight == insightApplied
	if out.May.Correct {
		out.Kinds = kindsFor(r)
	}
	if by, at, ok := r.AdminChange(); ok {
		out.Changed = &Changed{By: by, At: at}
	}
	return out, s.explain(ctx, who, r, out)
}

// explain says why a memory is out of date, when a forgotten one is deleted,
// and what replaced a replaced one.
func (s *Store) explain(ctx context.Context, who string, r *records.Record, out *Item) (err error) {
	by := newerID(r)
	switch {
	case out.Status == OutOfDate:
		if out.Why = r.StaleReason; out.Why == "" || out.Why == earlierReason {
			out.Why = "A related table was marked as Outdated."
		}
	case out.Status == Forgotten && s.Kept > 0:
		at := r.UpdatedAt.Add(s.Kept)
		out.DeletedAt = &at
	case out.Status == Replaced && by != "":
		out.Newer, err = s.newer(ctx, who, by)
	}
	return err
}

func readersOf(r *records.Record) Readers {
	who := r.Audience()
	return Readers{Who: who.Who, Persona: who.Persona}
}

// newerID is the memory that took the place of another, empty for none. A page
// that replaced an insight is named on the insight.
func newerID(r *records.Record) string {
	by := strings.TrimPrefix(strings.TrimPrefix(r.Said("superseded_by"), refscheme.Insight), refscheme.Memory)
	if strings.HasPrefix(by, refscheme.Prefix) {
		return ""
	}
	return by
}

func (s *Store) newer(ctx context.Context, who, by string) (*Newer, error) {
	r, err := records.One(ctx, sharedtx.Over(s.DB), by)
	if err != nil {
		return nil, err
	}
	if r == nil || !r.WrittenBy(who) {
		return &Newer{Deleted: true}, nil
	}
	return &Newer{ID: r.ID, Name: r.Name(), Status: statusWords[r.Status]}, nil
}

func kindsFor(r *records.Record) []string {
	out := []string{memory.SinkPersonalPreference, memory.SinkEpisodicEvent}
	if !slices.Contains(out, r.Sink) {
		out = append(out, r.Sink)
	}
	return out
}

// Correction is what a person puts in the place of a memory. A part that is
// left out stays as it is.
type Correction struct {
	Text *string `json:"text,omitempty" example:"I want charts without numbers."`
	Kind *string `json:"kind,omitempty" enums:"personal_preference,episodic_event,business_knowledge,operational_rule,schema_entity" example:"personal_preference"`
}

func (in *Correction) check() error {
	if in.Text == nil {
		return nil
	}
	*in.Text = records.Trimmed(*in.Text)
	switch n := utf8.RuneCountInString(*in.Text); {
	case n == 0:
		return &RefusedError{"Enter what your assistant should remember."}
	case n < memory.MinContentLen:
		return &RefusedError{"Enter at least 10 characters."}
	case n > memory.MaxContentLen:
		return &RefusedError{"A memory can have up to 4,000 characters."}
	}
	return nil
}

// change makes one change to one memory of who.
func (s *Store) change(ctx context.Context, who, id string, do func(ctx context.Context, r *records.Record) error) (*records.Changed, error) {
	done, err := s.Own.Change(ctx, who, []string{id}, func(ctx context.Context, db sharedtx.DB, r *records.Record) (string, error) {
		if !r.WrittenBy(who) {
			return bulkroute.ReasonHidden, nil
		}
		by, at := r.LastChange()
		if err := basedon.Check(ctx, r.Version(), by, at); err != nil {
			return "", err
		}
		if err := do(ctx, r); err != nil {
			return "", err
		}
		r.UpdatedAt = time.Now()
		return "", records.Save(ctx, db, r)
	})
	if err == nil && len(done.Skipped) > 0 {
		return nil, ErrNotThere
	}
	return done, err
}

// Correct changes the text or the kind, after which the assistant uses it.
func (s *Store) Correct(ctx context.Context, who, id string, in Correction) (*records.Changed, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	return s.change(ctx, who, id, func(_ context.Context, r *records.Record) error {
		if !rowOf(r).May.Correct {
			if r.Insight() {
				return &ConflictError{"This memory is also an insight. Edit the insight instead."}
			}
			return &ConflictError{"It is not in use and cannot be edited."}
		}
		if in.Text != nil {
			r.Text = *in.Text
		}
		if in.Kind != nil && *in.Kind != r.Sink {
			if !slices.Contains(kindsFor(r), *in.Kind) {
				return &RefusedError{"The type must be a preference or an event."}
			}
			r.Sink, r.Dimension = *in.Kind, memory.SinkClassDimension(*in.Kind)
		}
		confirm(r)
		return nil
	})
}

// confirm notes that a memory is right as it is, about its tables too.
func confirm(r *records.Record) {
	if r.Status == memory.StatusStale {
		r.Meta[memory.MetaKeyStillRight] = r.References
	}
	now := time.Now()
	r.Status, r.StaleReason, r.StaleAt, r.Verified = memory.StatusActive, "", nil, &now
}

// StillRight notes that a doubtful memory is right.
func (s *Store) StillRight(ctx context.Context, who, id string) (*records.Changed, error) {
	return s.change(ctx, who, id, func(_ context.Context, r *records.Record) error {
		if !rowOf(r).May.StillRight {
			return &ConflictError{"It is no longer marked as outdated."}
		}
		confirm(r)
		return nil
	})
}

// Remember brings a forgotten memory back. An insight that waited for a review
// waits again.
func (s *Store) Remember(ctx context.Context, who, id string) (*records.Changed, error) {
	return s.change(ctx, who, id, func(_ context.Context, r *records.Record) error {
		if !rowOf(r).May.Remember {
			if r.Status == memory.StatusArchived {
				return &ConflictError{"A reviewer declined it. Edit the insight and submit it again."}
			}
			return &ConflictError{"It has not been removed."}
		}
		r.Status, r.StaleReason, r.StaleAt = memory.StatusActive, "", nil
		return nil
	})
}

// Forget puts memories away: the assistant does not use them, and they can come
// back. One that is not in use is left as it is.
func (s *Store) Forget(ctx context.Context, who string, ids []string) (*records.Changed, error) {
	return s.Own.Change(ctx, who, ids, func(ctx context.Context, db sharedtx.DB, r *records.Record) (string, error) {
		switch {
		case !r.WrittenBy(who):
			return bulkroute.ReasonHidden, nil
		case !rowOf(r).May.Forget:
			return "It was not in use.", nil
		}
		r.Status, r.UpdatedAt = memory.StatusArchived, time.Now()
		return "", records.Save(ctx, db, r)
	})
}

// Delete removes a memory for good that is not in use, and the insight it is.
func (s *Store) Delete(ctx context.Context, who, id string) error {
	err := sharedtx.Run(ctx, s.DB, func(ctx context.Context) error {
		db := sharedtx.Over(s.DB)
		found, err := records.Read(ctx, db, sq.Eq{"m.id": id}, true, true)
		switch {
		case err != nil:
			return err
		case len(found) == 0 || !found[0].WrittenBy(who):
			return ErrNotThere
		case !rowOf(found[0]).May.Delete:
			return &ConflictError{"Your assistant still uses it. Remove it first."}
		}
		by, at := found[0].LastChange()
		if err := basedon.Check(ctx, found[0].Version(), by, at); err != nil {
			return err
		}
		return records.Remove(ctx, db, id)
	})
	if err != nil {
		return fmt.Errorf("deleting a memory: %w", err)
	}
	return nil
}
