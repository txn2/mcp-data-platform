// Package insights serves the pages of insights: a person's own (#3338), the
// ones that wait for a review and everybody's (#3339), and one insight on its
// own page. An insight is something a person's assistant noted about the data,
// which a reviewer approves before everybody can find it.
package insights

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// Which insights a list holds.
const (
	Mine     = "mine"
	Review   = "review"
	Everyone = "everyone"
)

// Where an insight stands, in the order it goes through.
const (
	Waiting  = "waiting"
	Approved = "approved"
	Applied  = "applied"
	Declined = "declined"
	Outdated = "outdated"
)

var steps = []string{Waiting, Approved, Applied, Declined, Outdated}

var statusWords = map[string]string{
	knowledge.StatusPending: Waiting, knowledge.StatusApproved: Approved, knowledge.StatusApplied: Applied,
	knowledge.StatusRejected: Declined, knowledge.StatusSuperseded: Outdated,
}

// What the platform keeps with an insight, beside what the insight store does.
const (
	keyReviewedBy = "reviewed_by"
	keyReviewedAt = "reviewed_at"
	keyNote       = "review_notes"
	keyChange     = "changeset_ref"
	keyAppliedAt  = "applied_at"
	keyAppliedBy  = "applied_by"
	// keySentAt is when a declined insight was sent again, and keyDeclined who
	// had declined it, when, and why.
	keySentAt   = memory.MetaKeySentAt
	keyDeclined = "declined_before"
)

// statusOf is where the insight stands. One that a newer note replaced while
// it waited does not wait any more.
func statusOf(r *records.Record) string {
	word := statusWords[r.ReviewStatus()]
	if (word == Waiting || word == "") && r.Status == memory.StatusSuperseded {
		return Outdated
	}
	if word == "" {
		return Waiting
	}
	return word
}

// byNote reports whether another note replaced the insight, and not a reviewer:
// the memory store keeps the plain id of the note, a review a reference.
func byNote(r *records.Record) bool {
	by := r.Said("superseded_by")
	return by != "" && by != r.ReplacedBy()
}

// since is when an insight was found, or sent again.
func since(r *records.Record) time.Time {
	if at := r.When(keySentAt); at != nil {
		return *at
	}
	return r.CreatedAt
}

// Row is an insight in a list.
type Row struct {
	ID string `json:"id" example:"c4f1"`
	// Name is its first sentence.
	Name   string `json:"name" example:"Gift cards count when they are used"`
	Status string `json:"status" enums:"waiting,approved,applied,declined,outdated" example:"waiting"`
	// Kind is what sort of a finding it is.
	Kind string `json:"kind" enums:"correction,business_context,data_quality,usage_guidance,relationship,enhancement,general" example:"correction"`
	Sure string `json:"sure" enums:"high,medium,low" example:"high"`
	// Tables are those it is about that the caller reaches, and HiddenTables
	// how many others there are.
	Tables       []records.Table `json:"tables"`
	HiddenTables int             `json:"hidden_tables" example:"0"`
	FoundBy      string          `json:"found_by" example:"priya@example.com"`
	FoundAt      time.Time       `json:"found_at"`
	// Since is when it was found or, after it was declined, sent again: how
	// long it waits is counted from there.
	Since      time.Time  `json:"since"`
	ReviewedBy string     `json:"reviewed_by,omitempty" example:"lena@example.com"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
	// CameBack is set for one that waits again because the change made from it
	// was undone.
	CameBack bool   `json:"came_back"`
	Version  string `json:"version" example:"5b8a0c1fd2e39a77"`

	of *records.Record
}

// Queue says how much waits for a review.
type Queue struct {
	Count int `json:"count" example:"7"`
	// OldestAt is since when the oldest waits.
	OldestAt *time.Time `json:"oldest_at,omitempty"`
	// Over30Days is how many wait for more than 30 days.
	Over30Days int `json:"over_30_days" example:"3"`
}

// Page is the answer of a list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// Waiting is all that waits for a review; only for who reviews.
	Waiting *Queue `json:"waiting,omitempty"`
}

// Reader is who asks.
type Reader struct {
	Email string
	// Reviewer is whoever holds apply_knowledge.
	Reviewer bool
	// All reads the changes of every project and connection.
	All bool
	// Reaches reports whether a table is on a connection of theirs.
	Reaches func(reference string) bool
}

// Store reads insights.
type Store struct{ DB *sql.DB }

const longWait = 30 * 24 * time.Hour

// shortWait is the wait that people are told of when most reviews take less.
const shortWait = 7 * 24 * time.Hour

func (who Reader) row(r *records.Record) Row {
	out := Row{
		ID: r.ID, Name: r.Name(), Status: statusOf(r), Kind: r.Category, Sure: r.Confidence, Tables: []records.Table{},
		FoundBy: r.By, FoundAt: r.CreatedAt, Since: since(r), ReviewedBy: r.Said(keyReviewedBy), ReviewedAt: r.When(keyReviewedAt),
		Version: r.Version(), of: r,
	}
	out.CameBack = out.Status == Waiting && out.ReviewedAt != nil
	if out.CameBack {
		out.ReviewedBy, out.ReviewedAt = "", nil // its last review was before it came back
	}
	for _, t := range r.Tables() {
		if who.found(r) || who.Reaches(t.Reference) {
			out.Tables = append(out.Tables, t)
		} else {
			out.HiddenTables++
		}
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
		"status":      func(r Row) []string { return []string{r.Status} },
		"kind":        func(r Row) []string { return []string{r.Kind} },
		"sure":        func(r Row) []string { return []string{r.Sure} },
		"found_by":    func(r Row) []string { return []string{r.FoundBy} },
		"reviewed_by": func(r Row) []string { return []string{r.ReviewedBy} },
		tableField: func(r Row) []string {
			out := make([]string, 0, len(r.Tables))
			for _, t := range r.Tables {
				out = append(out, t.Reference)
			}
			return out
		},
		"came_back": func(r Row) []string {
			if r.CameBack {
				return []string{"yes"}
			}
			return nil
		},
	},
	Times: map[string]func(Row) time.Time{"found": func(r Row) time.Time { return r.FoundAt }},
	Sorts: map[string]func(a, b Row) int{
		"name":   by(func(r Row) string { return r.Name }),
		"status": func(a, b Row) int { return slices.Index(steps, a.Status) - slices.Index(steps, b.Status) },
		"kind":   by(func(r Row) string { return r.Kind }),
		"sure": func(a, b Row) int {
			levels := []string{memory.ConfidenceHigh, memory.ConfidenceMedium, memory.ConfidenceLow}
			return slices.Index(levels, a.Sure) - slices.Index(levels, b.Sure)
		},
		"found":       func(a, b Row) int { return a.Since.Compare(b.Since) },
		"found_by":    by(func(r Row) string { return r.of.ByName }),
		"reviewed_by": by(func(r Row) string { return r.of.ReviewerName }),
		tableField: by(func(r Row) string {
			if len(r.Tables) == 0 {
				return "\uffff" // those without a table come last
			}
			return r.Tables[0].Name
		}),
	},
}

func by(of func(Row) string) func(a, b Row) int {
	return func(a, b Row) int { return strings.Compare(strings.ToLower(of(a)), strings.ToLower(of(b))) }
}

// ordered is the list in its own order: what waits for a review with the
// longest wait first, and everything else with the newest first.
func ordered(of string) listquery.Memory[Row] {
	l := listed
	l.Default = func(a, b Row) int {
		order := a.Since.Compare(b.Since)
		if of != Review {
			order = -order
		}
		if order == 0 {
			return strings.Compare(a.ID, b.ID)
		}
		return order
	}
	return l
}

// rows are the insights of a list, and the numbers of what waits.
func (s *Store) rows(ctx context.Context, who Reader, of string, searching bool) ([]Row, *Queue, error) {
	where := sq.And{sq.Eq{"m.dimension": memory.DimensionKnowledge}}
	switch of {
	case Mine:
		where = append(where, sq.Eq{"m.created_by": who.Email}, sq.NotEq{"m.created_by": ""})
	case Review:
		where = append(where, sq.Eq{"m.status": []string{memory.StatusActive, memory.StatusStale}})
	}
	found, err := records.Read(ctx, sharedtx.Over(s.DB), where, searching, false)
	if err != nil {
		return nil, nil, fmt.Errorf("listing insights: %w", err)
	}
	out, queue := make([]Row, 0, len(found)), &Queue{}
	for _, r := range found {
		if r.TakenBack() {
			continue
		}
		row := who.row(r)
		if row.Status == Waiting {
			queue.add(row.Since)
		}
		if of != Review || row.Status == Waiting {
			out = append(out, row)
		}
	}
	return out, queue, nil
}

func (q *Queue) add(since time.Time) {
	q.Count++
	if q.OldestAt == nil || since.Before(*q.OldestAt) {
		q.OldestAt = &since
	}
	if time.Since(since) > longWait {
		q.Over30Days++
	}
}

// List answers a request for a list.
func (s *Store) List(ctx context.Context, who Reader, of string, req listquery.Request) (*Page, error) {
	rows, queue, err := s.rows(ctx, who, of, req.Query != "")
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, r := range rows {
		for _, t := range r.Tables {
			names[t.Reference] = t.Name
		}
	}
	l := ordered(of)
	l.Labels = map[string]func(string) string{tableField: func(v string) string { return names[v] }}
	out := &Page{}
	out.Items, out.Counts = l.Of(rows, req)
	if of != Mine {
		out.Waiting = queue
	}
	return out, nil
}

// Place is where an insight stands in a list.
func (s *Store) Place(ctx context.Context, who Reader, of string, req listquery.Request, id string) (listquery.Place, error) {
	rows, _, err := s.rows(ctx, who, of, req.Query != "")
	if err != nil {
		return listquery.Place{}, err
	}
	return ordered(of).Place(rows, req, func(r Row) string { return r.ID }, id), nil
}

// decidedSoon reports whether most insights were reviewed within a week, which
// is said to whoever waits only when it is so.
func (s *Store) decidedSoon(ctx context.Context) (bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.metadata->>'reviewed_at', COALESCE(m.metadata->>'sent_at', ''), m.created_at
		FROM memory_records m WHERE m.dimension = 'knowledge' AND COALESCE(m.metadata->>'reviewed_at', '') <> ''
		ORDER BY m.updated_at DESC LIMIT 200`)
	if err != nil {
		return false, fmt.Errorf("reading how long a review takes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	all, soon := 0, 0
	for rows.Next() {
		var reviewed, sent string
		var since time.Time
		if err := rows.Scan(&reviewed, &sent, &since); err != nil {
			return false, fmt.Errorf("reading how long a review takes: %w", err)
		}
		at, err := time.Parse(time.RFC3339Nano, reviewed)
		if err != nil {
			continue
		}
		if again, err := time.Parse(time.RFC3339Nano, sent); err == nil {
			since = again
		}
		all++
		if at.Sub(since) < shortWait {
			soon++
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("reading how long a review takes: %w", err)
	}
	return all > 2 && soon*2 > all, nil
}
