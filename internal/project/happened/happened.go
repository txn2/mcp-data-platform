// Package happened is what happened in a project, as an automation that runs for
// it is told (#3740). What is kept until then (project_handler_events) is read as
// one person: a change they may not read is not told, by the statements their own
// timeline is made of, and of one they may read in part the rest is named in
// LeftOut and in no other way.
//
// A title, a comment and a value are what somebody wrote. They leave this package
// as values of Happened and nowhere else: no error and no log line holds one.
package happened

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// Row is one row of project_handler_events: what happened, as it was written in
// the transaction of the change.
type Row struct {
	ID int64
	// Event is what the handler runs for, and Action what was done.
	Event, Action, Project string
	// Change is the change's id in the project's history, 0 for one it has not.
	Change               int64
	SubjectKind, Subject string
	// Item is the page of the epic or work item it was about, "" for the project.
	Item, From, To, Before, After string
	Actor                         string
	ByAgent                       bool
	// Run is the run of an automation that made the change, "" for none.
	Run string
	At  time.Time
}

// By is who made a change.
type By struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	// Assistant is a change that their assistant, or an automation, made for them.
	Assistant bool `json:"assistant"`
}

// Named is a thing by its key and what it is called.
type Named struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Item is what a change was about, as it is when the run starts.
type Item struct {
	// Kind is work_item, epic or project_page.
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Reference string `json:"reference,omitempty"`
	Title     string `json:"title"`
	State     string `json:"state,omitempty"`
	Assignee  string `json:"assignee,omitempty"`
	Start     string `json:"start,omitempty"`
	Due       string `json:"due,omitempty"`
	Epic      *Epic  `json:"epic,omitempty"`
	URL       string `json:"url"`
}

// Epic is the epic a work item is in.
type Epic struct {
	ID        string `json:"id"`
	Reference string `json:"reference"`
	Title     string `json:"title"`
}

// Entry is the entry of a logbook a change was about.
type Entry struct {
	ID      string `json:"id"`
	Logbook Named  `json:"logbook"`
}

// Held is what an entry of a logbook held.
type Held struct {
	Values map[string]string `json:"values"`
	Day    string            `json:"day"`
	Person string            `json:"person"`
	Note   string            `json:"note"`
}

// Budget is a budget or goal that reached a percentage.
type Budget struct {
	Logbook Named  `json:"logbook"`
	Label   string `json:"label"`
	Goal    bool   `json:"goal"`
	Percent int    `json:"percent"`
}

// Comment is what somebody wrote.
type Comment struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Text   string `json:"text"`

	cut bool
}

// Member is who joined or left.
type Member struct {
	// Kind is person or persona.
	Kind string `json:"kind"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// Linked is what was linked to the project.
type Linked struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Happened is one change as the script reads it, an element of
// run.project_event.changes.
type Happened struct {
	Event   string      `json:"event"`
	Action  string      `json:"action"`
	At      time.Time   `json:"at"`
	By      By          `json:"by"`
	Project project.Ref `json:"project"`
	Item    *Item       `json:"item"`
	// Before and After are a value each, null for a change without one. An
	// entry's is a Held.
	Before    any      `json:"before"`
	After     any      `json:"after"`
	Attribute *Named   `json:"attribute,omitempty"`
	Entry     *Entry   `json:"entry,omitempty"`
	Budget    *Budget  `json:"budget,omitempty"`
	Comment   *Comment `json:"comment,omitempty"`
	Member    *Member  `json:"member,omitempty"`
	Linked    *Linked  `json:"linked,omitempty"`
	// LeftOut is what of the change is not here, because the author of the
	// automation may not read it, or, for a comment, because it is long:
	// "attribute", "values", "budget" and "comment". The name of what they may not
	// read is nowhere, nor are its values.
	LeftOut []string `json:"left_out"`

	run, priority string
	logbook       Named
	names         map[string]string
}

// Run is the run that made the change, "" for a person or their assistant.
func (h *Happened) Run() string { return h.run }

// Projects is what one person reads of projects (*project.Service).
type Projects interface {
	List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
}

// Reader tells what happened.
type Reader struct {
	DB       *sql.DB
	Projects Projects
	// Items opens linked work by each kind's own rule.
	Items project.Items
	// Discusses is who reads comments, and who of them only shared ones. nil is
	// nobody.
	Discusses func(actor project.Actor) (reads, sharedOnly bool)
	Logs      func(ctx context.Context) ([]logdef.Log, error)
	Names     func(ctx context.Context, emails []string) (map[string]string, error)
	// Base is the address of the portal.
	Base string
}

// telling is what one person reads of rows.
type telling struct {
	*Reader
	actor   project.Actor
	rows    []Row
	opens   map[string]string
	manages map[string]bool
	// seen is the changes their timeline has, with the titles of the epics a
	// work item went between.
	seen     map[int64][2]string
	items    map[string]*Item
	comments map[string]*Comment
	attrs    map[string]attr
	linked   map[string]project.Item
	logs     []logdef.Log
	names    map[string]string
	priority map[string]string
}

// Opens is the projects among ids that actor opens, by name.
func (r *Reader) Opens(ctx context.Context, actor project.Actor) (opens map[string]string, manages map[string]bool, err error) {
	all, err := r.Projects.List(ctx, actor, project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, nil, fmt.Errorf("read the projects the automation's author opens: %w", err)
	}
	opens, manages = map[string]string{}, map[string]bool{}
	for i := range all {
		opens[all[i].ID] = all[i].Name
		manages[all[i].ID] = actor.Admin || all[i].Role == project.RoleLead
	}
	return opens, manages, nil
}

// Tell is rows as actor reads them, in their order. One about a project, an
// item, a discussion or linked work that they do not open is left out whole.
func (r *Reader) Tell(ctx context.Context, actor project.Actor, rows []Row) ([]Happened, error) {
	t := &telling{Reader: r, actor: actor}
	var err error
	if t.opens, t.manages, err = r.Opens(ctx, actor); err != nil {
		return nil, err
	}
	t.rows = slices.DeleteFunc(slices.Clone(rows), func(w Row) bool { _, ok := t.opens[w.Project]; return !ok })
	if len(t.rows) == 0 {
		return nil, nil
	}
	// The linked work comes first: the timeline is asked for what is linked and open.
	for _, read := range []func(context.Context) error{t.readLinked, t.readSeen, t.readItems, t.readComments, t.readAttributes, t.readLogs, t.readPriority, t.readNames} {
		if err := read(ctx); err != nil {
			return nil, err
		}
	}
	out := make([]Happened, 0, len(t.rows))
	for i := range t.rows {
		if h, ok := t.one(&t.rows[i]); ok {
			out = append(out, h)
		}
	}
	return out, nil
}

// one is a row as the actor reads it, ok false for one they do not.
func (t *telling) one(w *Row) (h Happened, ok bool) {
	h = Happened{
		Event: w.Event, Action: w.did(), At: w.At.UTC(), By: By{Email: w.Actor, Name: t.nameOf(w.Actor), Assistant: w.ByAgent},
		Project: project.Ref{ID: w.Project, Name: t.opens[w.Project]}, LeftOut: []string{}, run: w.Run, names: t.names,
	}
	if w.Item != "" {
		if h.Item = t.items[w.Item]; h.Item == nil && w.Event != projectevent.OnComment {
			return h, false
		}
		h.priority = t.priority[w.Item]
	}
	if w.Change != 0 && w.Event != projectevent.OnAttribute {
		if _, seen := t.seen[w.Change]; !seen {
			return h, false
		}
	}
	reads := t.say(w, &h)
	return h, reads
}

// say adds what the kind of change has, and reports whether the actor reads it.
func (t *telling) say(w *Row, h *Happened) bool {
	switch w.Event {
	case projectevent.OnState, projectevent.OnAssigned, projectevent.OnArchived:
		h.Before, h.After = valueOf(w.From), valueOf(w.To)
	case projectevent.OnDue:
		h.Before, h.After = valueOf(w.due(w.From)), valueOf(w.due(w.To))
	case projectevent.OnLate:
		h.After = valueOf(w.To)
	case projectevent.OnMoved:
		h.Before, h.After = valueOf(t.seen[w.Change][0]), valueOf(t.seen[w.Change][1])
	case projectevent.OnAttribute:
		t.sayAttribute(w, h)
	case projectevent.OnEntry:
		return t.sayEntry(w, h)
	case projectevent.OnBudget:
		return t.sayBudget(w, h)
	case projectevent.OnMember:
		h.Member = &Member{Kind: w.SubjectKind, Name: w.Subject, Role: w.To}
	case projectevent.OnComment:
		return t.sayComment(w, h)
	case projectevent.OnLinked:
		it := t.linked[w.SubjectKind+"/"+w.Subject]
		h.Linked = &Linked{Kind: w.SubjectKind, ID: w.Subject, Name: it.Name, URL: t.address(it.Path)}
	}
	return true
}

// The words for what an actor may not read.
const (
	leftAttribute = "attribute"
	leftValues    = "values"
	leftBudget    = "budget"
	leftComment   = "comment"
)

func (t *telling) sayAttribute(w *Row, h *Happened) {
	a, named := t.attrs[w.Subject]
	if _, seen := t.seen[w.Change]; !seen || !named {
		h.LeftOut = append(h.LeftOut, leftAttribute)
		return
	}
	h.Attribute = &a.Named
	if a.connection {
		h.LeftOut = append(h.LeftOut, leftValues)
		return
	}
	h.Before, h.After = valueOf(w.Before), valueOf(w.After)
}

func (t *telling) sayEntry(w *Row, h *Happened) bool {
	l := t.log(w.To)
	if l == nil {
		return false
	}
	h.logbook = Named{Key: l.Key, Label: l.Label}
	h.Entry = &Entry{ID: w.Subject, Logbook: h.logbook}
	var before, after bool
	h.Before, before = t.held(l, w.Project, w.Before)
	h.After, after = t.held(l, w.Project, w.After)
	if before || after {
		h.LeftOut = append(h.LeftOut, leftValues)
	}
	return true
}

func (t *telling) sayBudget(w *Row, h *Happened) bool {
	l := t.log(w.Subject)
	percent, err := strconv.Atoi(w.To)
	if l == nil || l.Budget == nil || err != nil {
		return false
	}
	h.logbook = Named{Key: l.Key, Label: l.Label}
	if (logdef.ForLeads(l.Budget.Of) || leadsField(l)) && !t.manages[w.Project] {
		h.LeftOut = append(h.LeftOut, leftBudget)
		return true
	}
	h.Budget = &Budget{Logbook: h.logbook, Percent: percent, Goal: l.Budget.Goal(), Label: l.Budget.Label}
	return true
}

func leadsField(l *logdef.Log) bool {
	f := l.Field(l.Budget.Field)
	return f != nil && logdef.ForLeads(f)
}

func (t *telling) sayComment(w *Row, h *Happened) bool {
	h.Comment = t.comments[w.Subject]
	if h.Comment == nil {
		return false
	}
	if h.Comment.cut {
		h.LeftOut = append(h.LeftOut, leftComment)
	}
	h.Item = t.items[w.Item]
	return h.Item != nil
}

func (t *telling) log(id string) *logdef.Log {
	for i := range t.logs {
		if t.logs[i].ID == id {
			return &t.logs[i]
		}
	}
	return nil
}

func (t *telling) nameOf(email string) string { return nameIn(t.names, email) }

// nameIn is what a person is called, their address when nothing says.
func nameIn(names map[string]string, email string) string {
	if n := names[strings.ToLower(email)]; n != "" {
		return n
	}
	return email
}

func (t *telling) address(path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimRight(t.Base, "/") + path
}

// valueOf is a value a change has, null for none.
func valueOf(v string) any {
	if v == "" {
		return nil
	}
	return v
}

const (
	didArchive = "archived"
	didRestore = "restored"
	didAdd     = "added"
	didRemove  = "removed"
	didReach   = "reached"
)

// dids is what was done, by the action that says so.
var dids = map[string]string{
	projectevent.WorkCreated: "created", projectevent.EpicCreated: "created",
	projectevent.WorkArchived: didArchive, projectevent.WorkRestored: didRestore, projectevent.WorkMoved: "moved",
	projectevent.LogEntryAdded: didAdd, projectevent.MemberAdded: didAdd, projectevent.Commented: didAdd, projectevent.Linked: didAdd,
	projectevent.LogEntryRemoved: didRemove, projectevent.MemberGone: didRemove,
	projectevent.BecameLate: didReach, projectevent.BudgetReached: didReach,
}

// due is the due date a value of the change holds, which has the start beside it
// when both dates changed.
func (w *Row) due(value string) string {
	if w.Action == projectevent.WorkDates || w.Action == projectevent.EpicDates {
		_, value = projectevent.SplitDates(value)
	}
	return value
}

// did is what was done, in a word of its own where one event has several.
func (w *Row) did() string {
	if w.Action == projectevent.EpicStatus {
		switch projectevent.StatusArchived {
		case w.To:
			return didArchive
		case w.From:
			return didRestore
		}
	}
	return cmp.Or(dids[w.Action], "changed")
}

// args is what the timeline's statements read as for the actor.
func (t *telling) args() *change.Args {
	r := change.Reader{Opens: t.openedWork}
	for id := range t.opens {
		if t.manages[id] {
			r.Managed = append(r.Managed, id)
		}
	}
	for i := range t.rows {
		if !slices.Contains(r.Projects, t.rows[i].Project) {
			r.Projects = append(r.Projects, t.rows[i].Project)
		}
	}
	if t.Discusses != nil {
		r.Discusses, r.SharedOnly = t.Discusses(t.actor)
	}
	return &change.Args{Reader: r}
}
