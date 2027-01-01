package workitem

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Projects is the projects a person opens and their role on each.
type Projects interface {
	List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
}

// Scanner finds credentials in text.
type Scanner interface {
	Scan(ctx context.Context, fields []secretscan.Field) ([]secretscan.Finding, error)
}

// Service reads and changes a project's epics and work items.
type Service struct {
	DB       *sql.DB
	Projects Projects
	// Secrets refuses a credential in a title, text or reason; nil checks
	// nothing.
	Secrets Scanner
	// Team reports whether the person with an address can open a project,
	// judged as that person would be if they signed in now. An assignee and an
	// owner must; nil admits no one but the caller.
	Team func(ctx context.Context, projectID, email string) bool
	Now  func() time.Time
	// Attributes is what an administrator adds to epics and work items (#3711);
	// nil has none.
	Attributes *workattr.Service
	// Assigned is told, before a change begins, who may become the assignee of its
	// items, and gives back what tells them in the transaction of the change
	// (#3756); nil tells nobody.
	Assigned func(ctx context.Context, by string, people []string) (Told, error)
	// NewID is a new page's id; nil is knowledgepage.NewID.
	NewID func() string
}

// Told is given the events of a change in its transaction.
type Told = func(ctx context.Context, tx *sql.Tx, events []projectevent.Event) error

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	return knowledgepage.NewID()
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// found is what a reference names among the projects a reader opens.
type found struct {
	id, kind, project string
}

// locate finds the epic or work item ref names (WEB-42 or its page id) among
// the projects r opens, within one project when in names it. Nothing there,
// and something in a project the reader does not open, answer alike.
func (s *Service) locate(ctx context.Context, r *reader, ref, in string) (*found, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, refused("name the epic or work item, as WEB-42 or by its id")
	}
	key, n, isRef := workref.Split(ref)
	if len(r.ids) == 0 || (in != "" && !r.opens(in)) {
		return nil, &NotFoundError{Ref: ref}
	}
	st := &worksql.Statement{Args: []any{pq.Array(r.ids)}}
	if isRef {
		st.Where("pr.work_key = ", key, "")
		st.Where("w.number = ", n, "")
	} else {
		st.Where("w.page_id = ", ref, "")
	}
	if in != "" {
		st.Where("w.project_id = ", in, "")
	}
	out, matches, err := s.matching(ctx, ref, st)
	if err != nil {
		return nil, err
	}
	switch len(out) {
	case 0:
		return nil, &NotFoundError{Ref: ref}
	case 1:
		return &out[0], nil
	}
	return nil, &AmbiguousError{Ref: ref, Matches: matches}
}

// matching is what the statement finds, as found rows and as the matches an
// ambiguous reference lists.
func (s *Service) matching(ctx context.Context, ref string, st *worksql.Statement) ([]found, []Match, error) {
	rows, err := s.DB.QueryContext(ctx, worksql.MatchingSQL(st), st.Args...)
	if err != nil {
		return nil, nil, fmt.Errorf("find %s: %w", workref.Quoted(ref), err)
	}
	defer func() { _ = rows.Close() }()
	var out []found
	var matches []Match
	for rows.Next() {
		var f found
		var m Match
		var k string
		var num int
		if err := rows.Scan(&f.id, &f.kind, &f.project, &m.ProjectName, &k, &num, &m.Title); err != nil {
			return nil, nil, fmt.Errorf("find work: %w", err)
		}
		m.ID, m.Project, m.Reference = f.id, f.project, workref.New(k, num)
		out, matches = append(out, f), append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("find work: %w", err)
	}
	return out, matches, nil
}

// refIn is a reference and the project it is read in, "" for any.
type refIn struct{ ref, in string }

// epicAt is the epic n names; a work item is refused with wrongKind after
// the reference.
func (s *Service) epicAt(ctx context.Context, r *reader, n refIn, wrongKind string, body bool) (*Epic, error) {
	f, err := s.locate(ctx, r, n.ref, n.in)
	if err != nil {
		return nil, err
	}
	if f.kind != KindEpic {
		return nil, refused(workref.Quoted(n.ref) + wrongKind)
	}
	return s.epic(ctx, r, f.id, body)
}

// writer is the reader of a project actor changes work in: a project they do
// not open is not found, and one they only read refuses the change.
func (s *Service) writer(ctx context.Context, actor project.Actor, projectID string) (*reader, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.opens(projectID) {
		return nil, project.ErrNotFound
	}
	if !r.writes(projectID) {
		return nil, viewerRefusal(r.projects[projectID].Name)
	}
	return r, nil
}

// changedText is a title and a text after a change, checked when the change
// edits either.
func (s *Service) changedText(ctx context.Context, title, text string, newTitle, newText *string) (changedTitle, changedText string, err error) {
	apply(&title, newTitle)
	apply(&text, newText)
	if newTitle == nil && newText == nil {
		return title, text, nil
	}
	return s.checkText(ctx, title, text, true)
}

// KindOf is what a reference names, KindEpic or KindItem, with its page id,
// among the projects actor opens; a reference nobody opens is ErrNotFound.
func (s *Service) KindOf(ctx context.Context, actor project.Actor, ref, in string) (kind, id string, err error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return "", "", err
	}
	f, err := s.locate(ctx, r, ref, in)
	if err != nil {
		return "", "", err
	}
	return f.kind, f.id, nil
}

// Get is the epic or the work item ref names, with its text: one of the two
// is nil.
func (s *Service) Get(ctx context.Context, actor project.Actor, ref, in string) (*Epic, *Item, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.locate(ctx, r, ref, in)
	if err != nil {
		return nil, nil, err
	}
	history, err := s.history(ctx, r, f)
	if err != nil {
		return nil, nil, err
	}
	if f.kind == KindEpic {
		e, err := s.wholeEpic(ctx, r, f.id)
		if e != nil {
			e.History = history
		}
		return e, nil, err
	}
	it, err := s.wholeItem(ctx, r, f.id)
	if err != nil {
		return nil, nil, err
	}
	it.History = history
	one := []Item{*it}
	s.markOffTeam(ctx, one)
	*it = one[0]
	it.Waiting, err = s.waiting(ctx, r, it.ID)
	return nil, it, err
}

// markOffTeam marks each item whose assignee can no longer open its project:
// it stays on the board, marked, until someone reassigns it.
func (s *Service) markOffTeam(ctx context.Context, items []Item) {
	if s.Team == nil {
		return
	}
	judged := map[[2]string]bool{}
	for i := range items {
		it := &items[i]
		if it.Assignee == "" {
			continue
		}
		k := [2]string{it.Project, it.Assignee}
		on, seen := judged[k]
		if !seen {
			on = s.Team(ctx, it.Project, it.Assignee)
			judged[k] = on
		}
		it.AssigneeOffTeam = !on
	}
}

// history is the recorded changes of what f names, in a project its reader
// opens.
func (s *Service) history(ctx context.Context, r *reader, f *found) ([]Change, error) {
	rows, err := s.DB.QueryContext(ctx, worksql.HistorySQL, f.project, f.id, r.leads(f.project))
	if err != nil {
		return nil, fmt.Errorf("read work history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Change{}
	for rows.Next() {
		var c Change
		if err := rows.Scan(&c.Action, &c.Actor, &c.Agent, &c.From, &c.To, &c.At, &c.Entry, &c.Before, &c.After); err != nil {
			return nil, fmt.Errorf("read work history: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read work history: %w", err)
	}
	return out, nil
}

// wholeItem is a work item with its text and its attributes, as a caller that
// asked for it or changed it is answered.
func (s *Service) wholeItem(ctx context.Context, r *reader, id string) (*Item, error) {
	it, err := s.item(ctx, r, id, true)
	if err != nil {
		return nil, err
	}
	of, err := s.Attributes.Of(ctx, r.actor, KindItem, []string{id})
	it.Groups = of[id]
	return it, err
}

// wholeEpic is an epic with its text and its attributes.
func (s *Service) wholeEpic(ctx context.Context, r *reader, id string) (*Epic, error) {
	e, err := s.epic(ctx, r, id, true)
	if err != nil {
		return nil, err
	}
	of, err := s.Attributes.Of(ctx, r.actor, KindEpic, []string{id})
	e.Groups = of[id]
	return e, err
}

// held fills in the values each item holds, for a tool's list.
func (s *Service) held(ctx context.Context, r *reader, items []Item) error {
	of, err := s.Attributes.Of(ctx, r.actor, KindItem, idsOf(items))
	for i := range items {
		items[i].Groups = attribute.Held(of[items[i].ID])
	}
	return err
}

// shown fills in what a list of the portal has a column for.
func (s *Service) shown(ctx context.Context, r *reader, items []Item) error {
	of, err := s.Attributes.Shown(ctx, r.actor, KindItem, idsOf(items))
	if err != nil {
		return err
	}
	logged, err := s.Attributes.Recorded(ctx, r.actor, KindItem, idsOf(items))
	for i := range items {
		items[i].Shown, items[i].Logged = of[items[i].ID], logged[items[i].ID]
	}
	return err
}

// recorded fills in what is recorded on epics and beneath them.
func (s *Service) recorded(ctx context.Context, r *reader, epics []Epic) error {
	ids := make([]string, 0, len(epics))
	for _, e := range epics {
		ids = append(ids, e.ID)
	}
	logged, err := s.Attributes.Recorded(ctx, r.actor, KindEpic, ids)
	for i := range epics {
		epics[i].Logged = logged[epics[i].ID]
	}
	return err
}

func idsOf(items []Item) []string {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

// item reads one work item r opens.
func (s *Service) item(ctx context.Context, r *reader, id string, body bool) (*Item, error) {
	list, err := s.items(ctx, r, ItemFilter{IDs: []string{id}, Body: body})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, &NotFoundError{Ref: id}
	}
	return &list[0], nil
}

// epic reads one epic r opens.
func (s *Service) epic(ctx context.Context, r *reader, id string, body bool) (*Epic, error) {
	list, err := s.epicList(ctx, r, EpicFilter{IDs: []string{id}, Body: body})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, &NotFoundError{Ref: id}
	}
	return &list[0], nil
}

// List is the work items f keeps, of the projects actor opens.
func (s *Service) List(ctx context.Context, actor project.Actor, f ItemFilter) ([]Item, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	if f, err = s.listFilter(ctx, r, f, ""); err != nil {
		return nil, err
	}
	items, err := s.items(ctx, r, f)
	if err != nil {
		return nil, err
	}
	return items, s.held(ctx, r, items)
}

// listFilter is f with its states checked, its epic resolved among the projects
// r opens, within one when in names it, "me" read as the reader, and what its
// attributes find read.
func (s *Service) listFilter(ctx context.Context, r *reader, f ItemFilter, in string) (ItemFilter, error) {
	if err := checkStates(f.States); err != nil {
		return f, err
	}
	f.Assignee = me(r.actor, f.Assignee)
	if in != "" {
		f.Projects = []string{in}
	}
	var err error
	if f.Found, err = s.Attributes.Find(ctx, r.actor, r.listOf(KindItem, f.Projects), f.Attributes); err != nil {
		return f, err
	}
	if f.Epic == "" {
		return f, nil
	}
	e, err := s.locate(ctx, r, f.Epic, in)
	if err != nil {
		return f, err
	}
	f.Epic = e.id
	return f, nil
}

// listOf is a list of kind over the projects named, as a filter by attribute
// reads it.
func (r *reader) listOf(kind string, projects []string) workattr.List {
	if len(projects) != 1 {
		return workattr.List{Kind: kind}
	}
	return workattr.List{Kind: kind, Project: projects[0], Leads: r.leads(projects[0])}
}

// me reads "me" as the caller's address.
func me(actor project.Actor, who string) string {
	if strings.EqualFold(strings.TrimSpace(who), "me") {
		return actor.Email
	}
	return who
}

// Board is one project's work items and its epics, as its Work tab shows them.
type Board struct {
	Project string `json:"project"`
	Key     string `json:"key" example:"WEB"`
	// CanWrite is whether the reader changes work here: Member or Lead.
	CanWrite bool `json:"can_write"`
	// CanArchive is whether the reader archives work items here: Lead.
	CanArchive bool   `json:"can_archive"`
	Epics      []Epic `json:"epics"`
	Items      []Item `json:"items"`
	// PollSeconds is how often the board reads again.
	PollSeconds int `json:"poll_seconds" example:"15"`
	// ClosedHidden is how many items the filters would show that closed
	// before the last 14 days; 0 when every closed item is asked for.
	ClosedHidden int `json:"closed_hidden"`
	// Hidden is how many of the board's items the filters leave out.
	Hidden int `json:"hidden"`
}

// PollSeconds is how often an open board reads again (decision 6).
const PollSeconds = 15

// BoardOf is a project's board: its closed items only those closed lately,
// unless f asks for every closed one, with how many the filters and the
// window leave out.
func (s *Service) BoardOf(ctx context.Context, actor project.Actor, projectID string, f ItemFilter) (*Board, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	if f, err = s.boardFilter(ctx, r, projectID, f); err != nil {
		return nil, err
	}
	items, err := s.items(ctx, r, f)
	if err != nil {
		return nil, err
	}
	s.markOffTeam(ctx, items)
	if err := s.shown(ctx, r, items); err != nil {
		return nil, err
	}
	b := &Board{Project: projectID, CanWrite: r.writes(projectID), CanArchive: r.leads(projectID), Items: items, PollSeconds: PollSeconds}
	if err := s.hiddenOf(ctx, r, f, b); err != nil {
		return nil, err
	}
	if b.Epics, err = s.epicList(ctx, r, EpicFilter{Projects: []string{projectID}}); err != nil {
		return nil, err
	}
	if err := s.recorded(ctx, r, b.Epics); err != nil {
		return nil, err
	}
	if b.Key, err = s.key(ctx, projectID); err != nil {
		return nil, err
	}
	return b, nil
}

// boardFilter is f for one project's board: its epic resolved and, unless
// every closed item is asked for, only those closed lately.
func (s *Service) boardFilter(ctx context.Context, r *reader, projectID string, f ItemFilter) (ItemFilter, error) {
	if !r.opens(projectID) {
		return f, project.ErrNotFound
	}
	if f.ClosedSince.IsZero() && !f.AllClosed {
		f.ClosedSince = s.now().Add(-LatelyDays * 24 * time.Hour)
	}
	return s.listFilter(ctx, r, f, projectID)
}

// hiddenOf counts what the board leaves out: the items the filters leave out
// of its window, and the older closed items the filters would show.
func (s *Service) hiddenOf(ctx context.Context, r *reader, f ItemFilter, b *Board) error {
	window, err := s.countItems(ctx, r, ItemFilter{Projects: f.Projects, ClosedSince: f.ClosedSince})
	if err != nil {
		return err
	}
	b.Hidden = max(window-len(b.Items), 0)
	if f.ClosedSince.IsZero() {
		return nil
	}
	every := f
	every.ClosedSince, every.Limit = time.Time{}, 0
	all, err := s.countItems(ctx, r, every)
	if err != nil {
		return err
	}
	b.ClosedHidden = max(all-len(b.Items), 0)
	return nil
}

// EpicList is which epics to list: of one project or, with none, of every one
// the caller opens.
type EpicList struct {
	Project string
	// Open leaves out closed and archived epics.
	Open       bool
	Attributes workattr.Filter
}

// Epics is the epics of a project actor opens, or of every one they open.
func (s *Service) Epics(ctx context.Context, actor project.Actor, projectID string, open bool) ([]Epic, error) {
	return s.EpicsOf(ctx, actor, EpicList{Project: projectID, Open: open})
}

// EpicsOf is the epics of a list with the attributes that hold a value.
func (s *Service) EpicsOf(ctx context.Context, actor project.Actor, l EpicList) ([]Epic, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	projectID := l.Project
	f := EpicFilter{Open: l.Open}
	if projectID != "" {
		if !r.opens(projectID) {
			return nil, project.ErrNotFound
		}
		f.Projects = []string{projectID}
	}
	if f.Found, err = s.Attributes.Find(ctx, r.actor, r.listOf(KindEpic, f.Projects), l.Attributes); err != nil {
		return nil, err
	}
	list, err := s.epicList(ctx, r, f)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(list))
	for _, e := range list {
		ids = append(ids, e.ID)
	}
	of, err := s.Attributes.Of(ctx, actor, KindEpic, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Groups = attribute.Held(of[list[i].ID])
	}
	return list, s.recorded(ctx, r, list)
}

// key is a project's work key.
func (s *Service) key(ctx context.Context, projectID string) (string, error) {
	var k string
	err := s.DB.QueryRowContext(ctx, `SELECT work_key FROM projects WHERE id = $1`, projectID).Scan(&k)
	if errors.Is(err, sql.ErrNoRows) {
		return "", project.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read work key: %w", err)
	}
	return k, nil
}

// Keys is the work key of each project of ids, by project.
func (s *Service) Keys(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	rows, err := s.DB.QueryContext(ctx, `SELECT id, work_key FROM projects WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("read work keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, fmt.Errorf("read work keys: %w", err)
		}
		out[id] = key
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read work keys: %w", err)
	}
	return out, nil
}

// scan refuses a credential in any of fields.
func (s *Service) scan(ctx context.Context, fields ...secretscan.Field) error {
	if s.Secrets == nil {
		return nil
	}
	found, err := s.Secrets.Scan(ctx, fields)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return refused(fmt.Sprintf("the %s contains %s; store credentials in the project's secrets instead", found[0].Field, found[0].Kind))
	}
	return nil
}

// canHold reports whether a person may be assigned work in, or own an epic of,
// a project: they can open it, judged as themselves. The refusal does not say
// whether the address belongs to anyone.
func (s *Service) canHold(ctx context.Context, r *reader, projectID, email string) error {
	if email == "" || strings.EqualFold(email, r.actor.Email) && r.opens(projectID) {
		return nil
	}
	k := [2]string{projectID, email}
	on, judged := r.team[k]
	if !judged {
		on = s.Team != nil && s.Team(ctx, projectID, email)
		r.team[k] = on
	}
	if on {
		return nil
	}
	return refused(email + " is not on this project's team; add them to the team first")
}
