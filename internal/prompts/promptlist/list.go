package promptlist

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// The parts of a list, as its parameter "show" names them.
const (
	// ShowMine is what the caller owns or was given.
	ShowMine = "mine"
	// ShowLibrary is the library.
	ShowLibrary = "library"
	// ShowRequests is what waits for an administrator.
	ShowRequests = "requests"
	// ShowOwnerLeft is what belongs to someone who can no longer sign in.
	ShowOwnerLeft = "owner-left"
)

// Values of the filters that are not a name or an address.
const (
	ownerPortal = "portal"

	forOwner    = "owner"
	forShared   = "shared"
	forPeople   = "people"
	forEveryone = "everyone"

	statusWaiting = "waiting"
	statusOff     = "off"

	useNever  = "never"
	useNew    = "new"
	useOld    = "old"
	useRecent = "recent"

	filterUse = "use"
)

// What a list is filtered and ordered by under one name.
const (
	fieldCollection = "collection"
	fieldOwner      = "owner"
	fieldFor        = "for"
)

const (
	day = 24 * time.Hour
	// aNewPrompt is how long a prompt that did not run is still new.
	aNewPrompt = 7 * day
	// notLately is when a prompt that ran before counts as no longer used.
	notLately = 60 * day
)

// Page is a page of a list of prompts.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// Shows is the number of prompts in each part of the list, whatever the
	// search and the filters.
	Shows map[string]int `json:"shows"`
	// UseKnown is false where runs are not recorded, so nothing says whether a
	// prompt is used.
	UseKnown bool `json:"use_known"`
	// Removed are the filters left out because the caller cannot open what they
	// name, such as a project.
	Removed []string `json:"removed_filters"`
}

// list is one of the lists for one caller.
type list struct {
	viewer   Viewer
	admin    bool
	now      time.Time
	runs     bool
	projects *linkfilter.Projects
	// parts are the parts of the list by name.
	parts map[string]func(*Row) bool
}

func newList(v Viewer, admin, runs bool, projects *linkfilter.Projects) *list {
	l := &list{viewer: v, admin: admin, now: time.Now(), runs: runs, projects: projects}
	l.parts = map[string]func(*Row) bool{
		ShowMine:    func(r *Row) bool { return r.Mine || r.SharedBy != "" },
		ShowLibrary: func(r *Row) bool { return r.Library },
	}
	if admin {
		l.parts = map[string]func(*Row) bool{
			ShowRequests:  func(r *Row) bool { return r.Request != nil },
			ShowOwnerLeft: func(r *Row) bool { return r.OwnerLeft },
		}
	}
	return l
}

func (l *list) memory(searching bool) listquery.Memory[Row] {
	m := listquery.Memory[Row]{
		Text: l.text,
		Filters: map[string]func(Row) []string{
			fieldCollection: func(r Row) []string { return []string{r.CollectionID} },
			"status":        l.status,
			fieldOwner:      owner,
			fieldFor:        l.holders,
			filterUse:       func(r Row) []string { return []string{l.use(&r)} },
			"tag":           func(r Row) []string { return orNone(r.Tags) },
			"category":      func(r Row) []string { return []string{r.Category} },
		},
		Sorts: map[string]func(a, b Row) int{
			"name":          byTitle,
			"status":        by(func(r Row) string { return r.Status }),
			"runs":          func(a, b Row) int { return cmp.Compare(ran(a), ran(b)) },
			"last_run":      func(a, b Row) int { return lastRun(a).Compare(lastRun(b)) },
			fieldOwner:      by(func(r Row) string { return strings.ToLower(cmp.Or(r.ownerName, r.Owner)) }),
			fieldFor:        by(func(r Row) string { return strings.Join(l.labels(l.holders(r)), ", ") }),
			fieldCollection: byCollection,
			"changed":       func(a, b Row) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
			"tags":          by(func(r Row) string { return strings.ToLower(strings.Join(r.Tags, ", ")) }),
			"asked":         func(a, b Row) int { return askedAt(a).Compare(askedAt(b)) },
		},
		Default: byTitle,
		Labels:  map[string]func(string) string{fieldFor: l.label, fieldOwner: l.ownerLabel},
	}
	if !l.runs {
		delete(m.Filters, filterUse)
		// Home asks for the most used before it can know that nothing counts them.
		m.Sorts["runs"] = m.Sorts["changed"]
	}
	if l.projects != nil {
		m.Filters[linkfilter.ProjectFilter] = func(r Row) []string { return l.projects.ValuesOf(r.Projects) }
		m.Labels[linkfilter.ProjectFilter] = l.projects.Label
	}
	if searching {
		m.Default = byMatch
	}
	return m
}

func (l *list) text(r Row) []string {
	out := append([]string{r.Name, r.DisplayName, r.Description}, r.Tags...)
	if l.admin {
		out = append(out, r.Owner, r.ownerName, r.Collection, r.Status)
		out = append(out, l.labels(l.holders(r))...)
	}
	return out
}

func (l *list) status(r Row) []string {
	out := []string{r.Status}
	if r.Request != nil && !l.admin {
		out = append(out, statusWaiting)
	}
	if !r.Enabled && l.admin {
		out = append(out, statusOff)
	}
	return out
}

func owner(r Row) []string {
	if r.System {
		return []string{ownerPortal}
	}
	return []string{strings.ToLower(r.Owner)}
}

func (l *list) holders(r Row) []string {
	switch {
	case r.Scope == prompt.ScopeGlobal:
		return []string{forEveryone}
	case r.Scope == prompt.ScopePersona:
		return orNone(r.Personas)
	case r.SharedBy != "" && !l.admin:
		return []string{forShared}
	case len(r.SharedWith)+len(r.SharedWithPersonas) > 0 && l.admin:
		return []string{forPeople}
	}
	return []string{forOwner}
}

func (l *list) label(v string) string {
	switch v {
	case forEveryone:
		return "Everyone"
	case forShared:
		return "Shared with you"
	case forPeople:
		return "Specific people"
	case forOwner:
		if l.admin {
			return "Only the owner"
		}
		return "Only you"
	}
	if l.viewer.PersonaName != nil {
		return cmp.Or(l.viewer.PersonaName(v), v)
	}
	return v
}

func (l *list) labels(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, l.label(v))
	}
	return out
}

func (l *list) ownerLabel(v string) string {
	switch {
	case v == ownerPortal:
		return "Built-in"
	case strings.EqualFold(v, l.viewer.Email) && !l.admin:
		return "You"
	}
	return ""
}

func (l *list) use(r *Row) string {
	switch {
	case ran(*r) == 0 && l.now.Sub(r.CreatedAt) <= aNewPrompt:
		return useNew
	case ran(*r) == 0:
		return useNever
	case l.now.Sub(lastRun(*r)) > notLately:
		return useOld
	}
	return useRecent
}

func ran(r Row) int64 {
	if r.Runs == nil {
		return 0
	}
	return *r.Runs
}

func lastRun(r Row) time.Time {
	if r.LastRunAt == nil {
		return time.Time{}
	}
	return *r.LastRunAt
}

func askedAt(r Row) time.Time {
	if r.Request == nil {
		return time.Time{}
	}
	return r.Request.AskedAt
}

func orNone(values []string) []string {
	if len(values) == 0 {
		return []string{""}
	}
	return values
}

func by(of func(Row) string) func(a, b Row) int {
	return func(a, b Row) int { return strings.Compare(of(a), of(b)) }
}

func title(r Row) string { return strings.ToLower(cmp.Or(r.DisplayName, r.Name)) }

func byTitle(a, b Row) int {
	return cmp.Or(strings.Compare(title(a), title(b)), strings.Compare(a.ID, b.ID))
}

// byMatch puts the prompt that fits the words best first.
func byMatch(a, b Row) int { return cmp.Or(cmp.Compare(b.rank, a.rank), byTitle(a, b)) }

// byCollection puts the prompts of no collection last.
func byCollection(a, b Row) int {
	return cmp.Or(boolCompare(a.CollectionID == "", b.CollectionID == ""),
		strings.Compare(strings.ToLower(a.Collection), strings.ToLower(b.Collection)), strings.Compare(a.CollectionID, b.CollectionID))
}

func boolCompare(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// Asked is one request for a list.
type Asked struct {
	listquery.Request
	// Show is a part of the list; empty is all of it.
	Show string
	// Grouped puts the prompts of one collection together, in the order asked
	// for within each.
	Grouped bool
	// Usable keeps the prompts the caller has for use today.
	Usable bool
	// IDs keeps the prompts that hold what the filters by attribute name, when
	// Narrows.
	IDs     []string
	Narrows bool
}

// ReadAsked reads a request for the caller's list, or the administrator's.
func ReadAsked(r *http.Request, admin, runs bool) (Asked, error) {
	l := newList(Viewer{}, admin, runs, &linkfilter.Projects{})
	req, err := listquery.Read(r, l.memory(false).Fields())
	if err != nil {
		return Asked{}, err
	}
	in := Asked{Request: req, Show: r.URL.Query().Get("show"), Grouped: r.URL.Query().Get("group") == fieldCollection}
	if _, ok := l.parts[in.Show]; !ok && in.Show != "" {
		return in, &listquery.RefusedError{Msg: "this list has no part " + in.Show + ": use " + strings.Join(l.shows(), ", ")}
	}
	switch usable := r.URL.Query().Get("usable"); usable {
	case "":
	case "true":
		in.Usable = true
	default:
		return in, &listquery.RefusedError{Msg: "usable is true"}
	}
	in.IDs, in.Narrows, err = linkfilter.AttributedIDs(r.Context(), r, linkfilter.KindPrompt)
	return in, err
}

func (l *list) shows() []string {
	out := make([]string, 0, len(l.parts))
	for name := range l.parts {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// List answers a request of v. admin is the list of the administration, which
// v must be allowed to see.
func (s *Store) List(ctx context.Context, v Viewer, admin bool, in Asked) (*Page, error) {
	var rows []Row
	var projects *linkfilter.Projects
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { rows, err = s.Rows(gctx, v, in.Query); return err })
	g.Go(func() (err error) {
		projects, err = linkfilter.ProjectsOf(gctx, linkfilter.KindPrompt, "p.id::text")
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing prompts: %w", err)
	}
	if err := withProjects(ctx, rows); err != nil {
		return nil, err
	}
	return newList(v, admin, s.Runs, projects).page(rows, in), nil
}

// withProjects fills in the projects and the attributes of each row, as far as
// the caller on ctx sees them.
func withProjects(ctx context.Context, rows []Row) error {
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	held, err := linkfilter.Rows(ctx, linkfilter.KindPrompt, ids)
	if err != nil {
		return err
	}
	for i := range rows {
		if h, ok := held[rows[i].ID]; ok {
			rows[i].Projects = append(rows[i].Projects, h.Projects...)
			rows[i].Attributes = append(rows[i].Attributes, h.Attributes...)
		}
	}
	return nil
}

func (l *list) page(rows []Row, in Asked) *Page {
	out := &Page{Shows: map[string]int{"all": len(rows)}, UseKnown: l.runs, Removed: []string{}}
	for name, has := range l.parts {
		for i := range rows {
			if has(&rows[i]) {
				out.Shows[name]++
			}
		}
		out.Shows[name] += 0
	}
	if l.projects.Keep(&in.Request) {
		out.Removed = append(out.Removed, linkfilter.ProjectFilter)
	}
	kept := l.within(rows, in)
	m := l.memory(in.Query != "")
	m.Text = func(r Row) []string {
		if r.found { // the words are in the text of the prompt
			return []string{in.Query}
		}
		return l.text(r)
	}
	if in.Grouped {
		m = grouped(m, &in.Request)
	}
	out.Items, out.Counts = m.Of(kept, in.Request)
	for i, v := range out.Filters[fieldCollection] {
		out.Filters[fieldCollection][i].Label = collectionName(rows, v.Value)
	}
	return out
}

// usable is whether the caller has the prompt for use today: their own, shared
// with them or in the library, on, not replaced or outdated, and not one of
// their own that waits for an administrator to put it in the library. One of
// the library whose new text waits is used with the old one, and one somebody
// shared is used whatever its owner asked for. An administrator sees every
// prompt, and has no more of them for use than anyone else.
func usable(r *Row) bool {
	has := r.Mine || r.SharedBy != "" || r.Library
	waits := r.Mine && r.Request != nil && r.Request.Kind != AskText
	past := r.Status == prompt.StatusDeprecated || r.Status == prompt.StatusSuperseded
	return has && r.Enabled && !waits && !past
}

// within keeps the rows of the part of the list that was asked for and that
// hold the attributes that were chosen.
func (l *list) within(rows []Row, in Asked) []Row {
	part, chosen := l.parts[in.Show]
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		if chosen && !part(&r) || in.Usable && !usable(&r) || in.Narrows && !slices.Contains(in.IDs, r.ID) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// grouped is m with the prompts of one collection together, in the order that
// was chosen within each.
func grouped(m listquery.Memory[Row], req *listquery.Request) listquery.Memory[Row] {
	inside := m.Default
	if chosen, ok := m.Sorts[req.Sort]; ok {
		desc, last := req.Desc, m.Default
		inside = func(a, b Row) int {
			n := chosen(a, b)
			if desc {
				n = -n
			}
			return cmp.Or(n, last(a, b))
		}
	}
	m.Default = func(a, b Row) int { return cmp.Or(byCollection(a, b), inside(a, b)) }
	req.Sort, req.Desc = "", false
	return m
}

func collectionName(rows []Row, id string) string {
	if id == "" {
		return "Not in a collection"
	}
	for i := range rows {
		if rows[i].CollectionID == id {
			return rows[i].Collection
		}
	}
	return ""
}
