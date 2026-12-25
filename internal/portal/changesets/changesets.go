package changesets

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Where a change stands now.
const (
	InPlace      = "in_place"
	ChangedLater = "changed_later"
	Deleted      = "deleted"
	Undone       = "undone"
)

// The reasons that a change that is in place cannot be undone by the portal.
const (
	madePrompt = "prompt"
	oldCatalog = "old_catalog"
	readOnly   = "read_only"
)

const addPrompt = "add_prompt"

// ErrNotThere is for a change that was never made or that the caller may not
// open, which are not told apart.
var ErrNotThere = errors.New("this change is not here")

// BlockedError refuses to undo a change, and says why.
type BlockedError struct{ Block Block }

// Error implements the error interface.
func (e *BlockedError) Error() string { return "nothing was undone: " + e.Block.sentence() }

// Block is why a change cannot be undone.
type Block struct {
	Why string `json:"why" enums:"deleted,changed_later,prompt,old_catalog,read_only" example:"changed_later"`
	// By and At are who changed it again and when, or when it was deleted.
	By string     `json:"by,omitempty" example:"zoe@example.com"`
	At *time.Time `json:"at,omitempty"`
	// Change is the newer change, when it came from an insight too, and
	// ChangeUndone is set when that one was undone since.
	Change       string `json:"change,omitempty" example:"9f1c"`
	ChangeUndone bool   `json:"change_undone,omitempty"`
	// Prompt is the prompt that the change also made.
	Prompt string `json:"prompt,omitempty" example:"Check a table"`
}

func (b Block) sentence() string {
	switch b.Why {
	case Deleted:
		return "what it changed was deleted since"
	case madePrompt:
		return "it also made a prompt, and a prompt is not taken back with it"
	case readOnly:
		return "you can read the project of this page and not change it"
	case oldCatalog:
		return "it was written into the catalog that was used before this one"
	}
	if b.By == "" {
		return "it was changed again since"
	}
	return b.By + " changed it again since"
}

// Target is something a change wrote.
type Target struct {
	Reference string `json:"reference,omitempty" example:"mcp:knowledge_page:kp_1"`
	Kind      string `json:"kind" enums:"page,table,term,tag,domain,data_product,instructions,other" example:"page"`
	Name      string `json:"name" example:"How we count a sale"`
	// State is empty, trash for a page that can be restored from there, or
	// deleted.
	State     string     `json:"state,omitempty" enums:"trash,deleted"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Row is one change in the list.
type Row struct {
	ID string `json:"id" example:"4be1"`
	// Name and Kind are of the first thing it changed, and More how many others
	// it changed.
	Name       string    `json:"name" example:"How we count a sale"`
	Kind       string    `json:"kind" example:"page"`
	More       int       `json:"more" example:"0"`
	How        string    `json:"how" example:"Text changed"`
	At         time.Time `json:"at"`
	ChangedBy  string    `json:"changed_by" example:"lena@example.com"`
	ApprovedBy string    `json:"approved_by" example:"alex@example.com"`
	Status     string    `json:"status" enums:"in_place,changed_later,deleted,undone" example:"in_place"`
	// Cannot is why it cannot be undone, empty when it can or was.
	Cannot  string   `json:"cannot,omitempty" enums:"deleted,changed_later,prompt,old_catalog,read_only"`
	Targets []Target `json:"targets"`

	of   *change
	seek []string
}

// UndoneBy is how a change was undone.
type UndoneBy struct {
	By     string     `json:"by" example:"alex@example.com"`
	At     *time.Time `json:"at,omitempty"`
	Reason string     `json:"reason,omitempty" example:"The rule is only for one region."`
}

// Change is one change on its own page.
type Change struct {
	Row
	Insights []Insight `json:"insights"`
	Block    *Block    `json:"block,omitempty"`
	Undone   *UndoneBy `json:"undone,omitempty"`
	// Undoing is what undoing it does, or did: a new page goes to Trash, and
	// anything else is put back to what it was.
	Undoing string `json:"undoing" enums:"trash,restore" example:"restore"`
	// Parts are the first differences, and PartsTotal how many there are: the
	// others are read at /parts.
	Parts      []Part `json:"parts"`
	PartsTotal int    `json:"parts_total" example:"2"`

	all []Part
}

// Page is the answer of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
}

func (c *change) row() Row {
	r := Row{ID: c.id, How: c.how(), At: c.at, ChangedBy: c.by, ApprovedBy: c.approvedBy, Targets: []Target{}, of: c}
	for i := range c.places {
		r.Targets = append(r.Targets, c.places[i].target())
	}
	if len(r.Targets) > 0 {
		r.Name, r.Kind, r.More = r.Targets[0].Name, r.Targets[0].Kind, len(r.Targets)-1
	}
	var block *Block
	r.Status, block = c.standing()
	if block != nil {
		r.Cannot = block.Why
	}
	r.seek = append(r.seek, r.How)
	for _, t := range r.Targets {
		r.seek = append(r.seek, t.Name)
	}
	for _, in := range c.insights {
		r.seek = append(r.seek, in.Name)
	}
	return r
}

func (p *place) name() string {
	switch {
	case p.page != nil:
		return p.page.title
	case p.isPage():
		return cmp.Or(text(p.next, titleField), text(p.prev, titleField), strings.TrimPrefix(p.urn, pagePrefix))
	case p.rules != nil:
		return strings.TrimPrefix(p.urn, rulesPrefix)
	case p.entity != nil:
		return p.entity.name
	case len(p.writes) > 0:
		return p.writes[0].entity.name
	}
	if ref, err := catalog.ParseRef(p.urn); err == nil {
		if n := len(ref.Path); n > 0 {
			return ref.Path[n-1]
		}
		return ref.Key
	}
	for _, a := range p.asked() {
		if a.kind == addPrompt {
			return a.target
		}
	}
	return p.urn
}

const kindTerm = "term"

var kindNames = map[catalog.Kind]string{
	catalog.KindDataset: "table", catalog.KindColumn: "table", catalog.KindGlossaryTerm: kindTerm, catalog.KindGlossaryNode: kindTerm,
	catalog.KindTag: "tag", catalog.KindDomain: "domain", catalog.KindDataProduct: "data_product",
}

func (p *place) target() Target {
	t := Target{Kind: "other", Name: p.name(), Reference: p.urn}
	switch {
	case p.isPage():
		return p.pageTarget(t)
	case p.rules != nil:
		t.Kind, t.Reference = "instructions", ""
		return t
	}
	e := p.entity
	if e == nil && len(p.writes) > 0 {
		e = &p.writes[0].entity
	}
	if e != nil {
		t.Kind, t.Reference = cmp.Or(kindNames[e.kind], t.Kind), e.reference
		if t.DeletedAt = e.removedAt; t.DeletedAt != nil {
			t.State = Deleted
		}
		return t
	}
	if ref, err := catalog.ParseRef(p.urn); err == nil {
		t.Kind = cmp.Or(kindNames[ref.Kind], t.Kind)
		if p.recorded() > 0 {
			t.State = Deleted
		}
	} else {
		t.Reference = ""
	}
	return t
}

func (p *place) pageTarget(t Target) Target {
	t.Kind, t.Reference, t.State = "page", "", Deleted
	if p.page != nil {
		t.Reference, t.State = refscheme.KnowledgePage+p.page.id, ""
		if t.DeletedAt = p.page.deletedAt; t.DeletedAt != nil {
			t.State = "trash"
		}
	}
	return t
}

// recorded is how many writes to the catalog the change says it made.
func (p *place) recorded() int { return len(list(p.next, "catalog_changes")) }

// standing is where a change stands, and why it cannot be undone, nil when it
// can be or was.
func (c *change) standing() (string, *Block) {
	if c.undone {
		return Undone, nil
	}
	var later, never *Block
	for i := range c.places {
		p := &c.places[i]
		if gone := p.gone(); gone != nil {
			return Deleted, gone
		}
		if later == nil {
			later = p.later()
		}
		if never == nil {
			never = p.never()
		}
	}
	if later != nil {
		return ChangedLater, later
	}
	return InPlace, never
}

func (p *place) gone() *Block {
	t := p.target()
	if t.State != "" || len(p.writes) < p.recorded() {
		return &Block{Why: Deleted, At: t.DeletedAt}
	}
	return nil
}

// written is one part of an entry of the catalog.
type written struct {
	reference, column string
	aspect            catalog.AspectName
}

func (p *place) later() *Block {
	switch {
	case p.page != nil:
		if made, _ := p.next["version"].(float64); int(made) != p.page.version {
			return &Block{Why: ChangedLater, By: p.page.updatedBy, At: &p.page.updatedAt}
		}
	case p.rules != nil:
		if p.rules.different {
			return &Block{Why: ChangedLater, By: p.rules.updatedBy, At: when(p.rules.updatedAt)}
		}
	}
	// A change may write one part of an entry twice: only its last counts.
	last := map[written]*write{}
	for i := range p.writes {
		w := &p.writes[i]
		last[written{w.entity.reference, w.column, w.aspect}] = w
	}
	for i := range p.writes {
		w := &p.writes[i]
		if last[written{w.entity.reference, w.column, w.aspect}] == w && w.latest != w.version {
			return &Block{Why: ChangedLater, By: w.latestBy, At: when(w.latestAt)}
		}
	}
	return nil
}

func when(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (p *place) never() *Block {
	if p.page != nil && p.page.fixed {
		return &Block{Why: readOnly}
	}
	for _, a := range p.asked() {
		if a.kind == addPrompt {
			return &Block{Why: madePrompt, Prompt: a.target}
		}
	}
	if _, kept := p.next["catalog_changes"]; !kept && !p.isPage() && p.rules == nil {
		return &Block{Why: oldCatalog}
	}
	return nil
}

var listed = listquery.Memory[Row]{
	Text: func(r Row) []string { return r.seek },
	Filters: map[string]func(Row) []string{
		"on": func(r Row) []string {
			out := make([]string, 0, len(r.Targets))
			for _, t := range r.Targets {
				out = append(out, t.key())
			}
			return out
		},
		"kind": func(r Row) []string {
			var out []string
			for _, t := range r.Targets {
				if !slices.Contains(out, t.Kind) {
					out = append(out, t.Kind)
				}
			}
			return out
		},
		"changed_by":  func(r Row) []string { return []string{r.ChangedBy} },
		"approved_by": func(r Row) []string { return []string{r.ApprovedBy} },
		"status":      func(r Row) []string { return []string{r.Status} },
	},
	Times: map[string]func(Row) time.Time{"at": func(r Row) time.Time { return r.At }},
	Sorts: map[string]func(a, b Row) int{
		"name":        by(func(r Row) string { return r.Name }),
		"how":         by(func(r Row) string { return r.How }),
		"kind":        by(func(r Row) string { return r.Kind }),
		"changed_by":  by(func(r Row) string { return r.of.byName }),
		"approved_by": by(func(r Row) string { return r.of.approvedName }),
		"at":          func(a, b Row) int { return a.At.Compare(b.At) },
		"status":      func(a, b Row) int { return rank(a.Status) - rank(b.Status) },
	},
	Default: func(a, b Row) int { return b.At.Compare(a.At) },
}

func (t Target) key() string { return cmp.Or(t.Reference, t.Kind+":"+t.Name) }

func by(of func(Row) string) func(a, b Row) int {
	return func(a, b Row) int { return strings.Compare(strings.ToLower(of(a)), strings.ToLower(of(b))) }
}

func rank(status string) int {
	return slices.Index([]string{InPlace, ChangedLater, Deleted, Undone}, status)
}

// List is the changes the caller may open, narrowed and in order.
func (s *Store) List(ctx context.Context, who Reader, req listquery.Request) (*Page, error) {
	all, err := s.load(ctx, who, "")
	if err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(all))
	names := map[string]string{}
	for _, c := range all {
		r := c.row()
		for _, t := range r.Targets {
			names[t.key()] = t.Name
		}
		rows = append(rows, r)
	}
	narrowed := listed
	narrowed.Labels = map[string]func(string) string{"on": func(v string) string { return names[v] }}
	items, counts := narrowed.Of(rows, req)
	return &Page{Items: items, Counts: counts}, nil
}

// Written is what became of the change an insight was applied by.
type Written struct {
	Targets []Target
	Undone  *UndoneBy
}

// Shown are the ids of the changes the caller may open: of all, or of the one
// with the id.
func (s *Store) Shown(ctx context.Context, who Reader, id string) ([]string, error) {
	all, err := s.load(ctx, who, id)
	if err != nil {
		return nil, fmt.Errorf("reading which changes somebody may open: %w", err)
	}
	out := make([]string, 0, len(all))
	for _, c := range all {
		out = append(out, c.id)
	}
	return out, nil
}

// WrittenBy reads what a change wrote, nil when the caller may not open it.
func (s *Store) WrittenBy(ctx context.Context, who Reader, id string) (*Written, error) {
	found, err := s.load(ctx, who, id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &Written{Targets: found[0].row().Targets, Undone: found[0].undoing()}, nil
}

func (c *change) undoing() *UndoneBy {
	if !c.undone {
		return nil
	}
	return &UndoneBy{By: c.undoneBy, At: c.undoneAt, Reason: c.undoneWhy}
}

// firstParts is how many differences come with a change.
const firstParts = 5

// One is one change, with what is different.
func (s *Store) One(ctx context.Context, who Reader, id string) (*Change, error) {
	found, err := s.load(ctx, who, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotThere
	}
	c := found[0]
	out := &Change{Row: c.row(), Insights: c.insights, Undoing: "restore", all: c.parts()}
	if out.Insights == nil {
		out.Insights = []Insight{}
	}
	out.of = nil
	for i := range c.places {
		if c.places[i].kind == "create_page" {
			out.Undoing = "trash"
		}
	}
	out.Undone = c.undoing()
	out.PartsTotal, out.Parts = len(out.all), out.all[:min(firstParts, len(out.all))]
	if _, out.Block = c.standing(); out.Block != nil && out.Block.Why == ChangedLater {
		err = s.newer(ctx, c, out.Block)
	}
	return out, err
}

// newer finds the change that came after c on the same thing.
func (s *Store) newer(ctx context.Context, c *change, b *Block) error {
	urns := make([]string, 0, len(c.places))
	for i := range c.places {
		urns = append(urns, c.places[i].urn)
	}
	err := s.DB.QueryRowContext(ctx, `SELECT id, rolled_back FROM knowledge_changesets
		WHERE created_at > $1 AND id <> $2 AND (target_urn = ANY($3) OR target_urns && $3) ORDER BY created_at DESC LIMIT 1`,
		c.at, c.id, pq.Array(urns)).Scan(&b.Change, &b.ChangeUndone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("looking for the newer change: %w", err)
	}
	return nil
}
