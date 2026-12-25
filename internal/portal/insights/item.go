package insights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// ErrNotThere is for an insight that is not there, was taken back, or is
// somebody else's: the three are not told apart.
var ErrNotThere = errors.New("this insight is not here")

// Decision is one review of an insight.
type Decision struct {
	By   string     `json:"by" example:"lena@example.com"`
	At   *time.Time `json:"at,omitempty"`
	Note string     `json:"note,omitempty" example:"Since May all regions count it the same way."`
}

// Written is where an applied insight stands now.
type Written struct {
	At *time.Time `json:"at,omitempty"`
	By string     `json:"by,omitempty" example:"lena@example.com"`
	// Where are the pages, tables and terms it was written into. It is empty
	// when the caller may not open them.
	Where []changesets.Target `json:"where"`
	// Change is the change on its own page; only for who reviews.
	Change string `json:"change,omitempty" example:"4be1"`
	// Undone is how that change was undone, for an insight that came back.
	Undone *changesets.UndoneBy `json:"undone,omitempty"`
}

// May says what the caller can do with an insight now.
type May struct {
	Correct  bool `json:"correct"`
	TakeBack bool `json:"take_back"`
	Approve  bool `json:"approve"`
	Decline  bool `json:"decline"`
	Outdate  bool `json:"outdate"`
}

// Item is an insight on its own page.
type Item struct {
	Row
	Text string `json:"text" example:"Gift cards count when they are used. Not when they are sold."`
	// NameIsAll is set when the name says all of the text.
	NameIsAll bool             `json:"name_is_all"`
	Columns   []records.Column `json:"columns"`
	// Suggested are the changes that were proposed with it. Approving does not
	// make them.
	Suggested []knowledge.SuggestedAction `json:"suggested"`
	// Decision is the last review, unless it waits for a new one.
	Decision *Decision `json:"decision,omitempty"`
	// DeclinedBefore is the review that it was corrected after.
	DeclinedBefore *Decision `json:"declined_before,omitempty"`
	Written        *Written  `json:"written,omitempty"`
	// ReplacedBy says it now, for one that is outdated.
	ReplacedBy *Replacement `json:"replaced_by,omitempty"`
	// Session is the conversation it comes from; only for who found it.
	Session string `json:"session,omitempty" example:"s_81f2"`
	May     May    `json:"may"`
	// DecidedSoon is set for one that waits when most are decided within a
	// week.
	DecidedSoon bool `json:"decided_soon"`
}

// Replacement is what replaced an insight.
type Replacement struct {
	Reference string `json:"reference,omitempty" example:"mcp:knowledge_page:kp_1"`
	Kind      string `json:"kind,omitempty" example:"knowledge_page"`
	// Name is empty when it was deleted or the caller cannot open it.
	Name string `json:"name" example:"How we count a sale"`
}

// Naming names one reference for the caller.
type Naming func(ctx context.Context, reference string) Replacement

// open reads the insight when the caller may open it.
func (s *Store) open(ctx context.Context, who Reader, id string) (*records.Record, error) {
	r, err := records.One(ctx, sharedtx.Over(s.DB), id)
	if err != nil {
		return nil, err
	}
	if r == nil || !who.opens(r) {
		return nil, ErrNotThere
	}
	return r, nil
}

// opens is for the page of an insight, with its review: whoever found it and
// whoever reviews. What everybody can read of an applied one is its text.
func (who Reader) opens(r *records.Record) bool {
	return r.Insight() && !r.TakenBack() && (who.found(r) || who.Reviewer)
}

// found reports whether the insight is the reader's own. Nobody without an
// address has one.
func (who Reader) found(r *records.Record) bool { return who.Email != "" && r.By == who.Email }

// One is an insight on its own page.
func (s *Store) One(ctx context.Context, who Reader, id string, name Naming) (*Item, error) {
	r, err := s.open(ctx, who, id)
	if err != nil {
		return nil, err
	}
	out := who.item(r)
	g, ctx := errgroup.WithContext(ctx)
	if change := r.Said(keyChange); change != "" {
		g.Go(func() (err error) { out.Written, err = s.written(ctx, who, r, change); return err })
	}
	if out.Status == Waiting {
		g.Go(func() (err error) { out.DecidedSoon, err = s.decidedSoon(ctx); return err })
	}
	if ref := r.ReplacedBy(); ref != "" && out.Status == Outdated {
		g.Go(func() error {
			by, err := s.replacement(ctx, who, ref, name)
			out.ReplacedBy = &by
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading an insight: %w", err)
	}
	return out, nil
}

// replacement names what replaced an insight: another insight that the caller
// may open, or what name knows.
func (s *Store) replacement(ctx context.Context, who Reader, ref string, name Naming) (Replacement, error) {
	id, insight := records.InsightID(ref)
	if !insight {
		return name(ctx, ref), nil
	}
	by, err := s.open(ctx, who, id)
	if errors.Is(err, ErrNotThere) {
		return Replacement{}, nil
	}
	if err != nil {
		return Replacement{}, err
	}
	return Replacement{Reference: ref, Kind: "insight", Name: by.Name()}, nil
}

func (who Reader) item(r *records.Record) *Item {
	out := &Item{Row: who.row(r), Text: r.Text, Columns: []records.Column{}, Suggested: []knowledge.SuggestedAction{}}
	out.of = nil
	_, rest := sentence.First(r.Text)
	out.NameIsAll = rest == ""
	for _, c := range r.Columns {
		if who.found(r) || who.Reaches(c.URN) {
			out.Columns = append(out.Columns, c)
		}
	}
	reRead(r.Meta["suggested_actions"], &out.Suggested)
	// A review before another note replaced it is not why it is outdated.
	if out.Status != Waiting && out.ReviewedBy != "" && (out.Status != Outdated || !byNote(r)) {
		out.Decision = &Decision{By: out.ReviewedBy, At: out.ReviewedAt, Note: r.Said(keyNote)}
	}
	reRead(r.Meta[keyDeclined], &out.DeclinedBefore)
	if who.found(r) {
		out.Session = r.Said(memory.MetaKeySessionID)
	}
	out.May = mayDo(out.Status, who.found(r), who.Reviewer)
	return out
}

// mayDo is what can be done with an insight by who found it and by a reviewer.
func mayDo(status string, found, reviewer bool) May {
	waits := status == Waiting
	return May{
		Correct: found && (waits || status == Declined), TakeBack: found && waits,
		Approve: reviewer && waits, Decline: reviewer && (waits || status == Approved), Outdate: reviewer && (waits || status == Applied),
	}
}

// reRead reads a value that was kept as JSON into its type, leaving into as it
// is when there is none.
func reRead(v, into any) {
	if v == nil {
		return
	}
	if raw, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(raw, into) // an older form shows nothing
	}
}

func (s *Store) written(ctx context.Context, who Reader, r *records.Record, change string) (*Written, error) {
	out := &Written{At: r.When(keyAppliedAt), By: r.Said(keyAppliedBy), Where: []changesets.Target{}}
	found, err := (&changesets.Store{DB: s.DB}).WrittenBy(ctx, changesets.Reader{Email: who.Email, All: who.All, Reaches: who.Reaches}, change)
	if err != nil || found == nil {
		return out, err
	}
	out.Where, out.Undone = found.Targets, found.Undone
	if who.Reviewer {
		out.Change = change
	}
	return out, nil
}

// TableNow is a table an insight is about, as it is now.
type TableNow struct {
	records.Table
	// State is exists, deleted, or unknown for one the catalog never had.
	State     string     `json:"state" enums:"exists,deleted,unknown" example:"exists"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	// Rows is about how many rows it has, when the engine can say.
	Rows *int64 `json:"rows,omitempty" example:"19680"`
}

// Tables is what a reviewer reads beside an insight.
type Tables struct {
	Items []TableNow `json:"items"`
	// Hidden is how many others there are, on connections the caller does not
	// reach.
	Hidden int `json:"hidden" example:"0"`
	// Different is a number of the insight that is another one now.
	Different *Different `json:"different,omitempty"`
}

// Different is a number of rows that an insight names, and the one it is now.
type Different struct {
	Table records.Table `json:"table"`
	Said  int64         `json:"said" example:"41"`
	Now   int64         `json:"now" example:"19680"`
}

// Counted reads about how many rows tables have now, for those that the engine
// can say it of.
type Counted func(ctx context.Context, refs []string) map[string]int64

// saidRows is a number of rows in a text.
var saidRows = regexp.MustCompile(`(?i)\b(\d{1,3}(?:,\d{3})+|\d{1,15})\s+(?:rows|records)\b`)

const (
	decimal   = 10
	int64Bits = 64
	// sameWithin is the part of a number, a tenth, that it may be off by: an
	// engine only estimates.
	sameWithin = 10
)

// differs finds a number of rows in text that is not about what a table has
// now.
func differs(text string, now int64) (said int64, different bool) {
	m := saidRows.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	said, err := strconv.ParseInt(strings.ReplaceAll(m[1], ",", ""), decimal, int64Bits)
	return said, err == nil && max(said-now, now-said)*sameWithin > max(said, now)
}

// Tables reads the tables of an insight as they are now.
func (s *Store) Tables(ctx context.Context, who Reader, id string, counted Counted) (*Tables, error) {
	r, err := s.open(ctx, who, id)
	if err != nil {
		return nil, err
	}
	row := who.row(r)
	out := &Tables{Items: make([]TableNow, len(row.Tables)), Hidden: row.HiddenTables}
	refs := make([]string, 0, len(row.Tables))
	for i, t := range row.Tables {
		out.Items[i] = TableNow{Table: t, State: "unknown"}
		// Whoever writes an insight can name any table in it: what is there now
		// is only for those on a connection they reach.
		if who.Reaches(t.Reference) {
			refs = append(refs, t.Reference)
		}
	}
	if len(refs) == 0 {
		return out, nil
	}
	var known map[string]*time.Time
	var now map[string]int64
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { known, err = records.TablesOf(ctx, sharedtx.Over(s.DB), refs); return err })
	if counted != nil {
		g.Go(func() error { now = counted(ctx, refs); return nil })
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the tables of an insight: %w", err)
	}
	for i := range out.Items {
		out.Items[i].is(known, now)
	}
	out.compare(r.Text)
	return out, nil
}

// compare looks for a number of rows in the text that is not the one now. With
// several tables nobody can tell which one a number is about.
func (t *Tables) compare(text string) {
	if len(t.Items)+t.Hidden != 1 || t.Items[0].Rows == nil {
		return
	}
	one := t.Items[0]
	if said, not := differs(text, *one.Rows); not {
		t.Different = &Different{Table: one.Table, Said: said, Now: *one.Rows}
	}
}

// is sets what the catalog knows of a table and how many rows it has.
func (t *TableNow) is(known map[string]*time.Time, now map[string]int64) {
	if removed, ok := known[t.Reference]; ok {
		t.State, t.DeletedAt = "exists", removed
		if removed != nil {
			t.State = "deleted"
			return
		}
	}
	if n, ok := now[t.Reference]; ok {
		t.State, t.Rows = "exists", &n
	}
}

// newTables are those of refs that r is not about yet.
func newTables(r *records.Record, refs []string) []string {
	var out []string
	for _, ref := range refs {
		if parsed, err := catalog.ParseRef(ref); err != nil || parsed.Kind != catalog.KindDataset || !slices.Contains(r.References, ref) {
			out = append(out, ref)
		}
	}
	return out
}

// shows puts the part of the page that is about the insight beside it.
func (p *RelatedPage) shows(part knowledge.PageSection) {
	heading, text, _ := strings.Cut(part.Text, "\n")
	if part.Heading == "" {
		heading, text = "", part.Text
	}
	p.Heading, p.Text, p.Cut = strings.TrimSpace(strings.TrimLeft(heading, "#")), strings.TrimSpace(text), part.Truncated
}

// related puts the part of each page beside it, and who changed the page last.
func (s *Store) related(ctx context.Context, found []knowledge.CandidatePage, sections []knowledge.PageSection) ([]RelatedPage, error) {
	out := make([]RelatedPage, len(found))
	ids := make([]string, len(found))
	for i, p := range found {
		out[i], ids[i] = RelatedPage{ID: p.ID, Title: p.Title}, p.ID
		if n := slices.IndexFunc(sections, func(part knowledge.PageSection) bool { return part.Key == p.Section }); n >= 0 && p.Section != "" {
			out[i].shows(sections[n])
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, updated_by, updated_at FROM portal_knowledge_pages WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading who changed the pages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, by string
		var at time.Time
		if err := rows.Scan(&id, &by, &at); err != nil {
			return nil, fmt.Errorf("reading who changed the pages: %w", err)
		}
		i := slices.Index(ids, id)
		out[i].ChangedBy, out[i].ChangedAt = by, at
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who changed the pages: %w", err)
	}
	return out, nil
}
