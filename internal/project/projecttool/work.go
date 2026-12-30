package projecttool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worksearch"
)

// The commands of a project's epics and work items (#3259, #3261).
const (
	CmdEpics      = "epics"
	CmdEpicCreate = "epic_create"
	CmdEpicUpdate = "epic_update"
	CmdWorkList   = "work_list"
	CmdWorkCounts = "work_counts"
	CmdWorkGet    = "work_get"
	CmdWorkCreate = "work_create"
	CmdWorkUpdate = "work_update"
	CmdArchive    = "work_archive"
	CmdRestore    = "work_restore"
	CmdStanding   = "standing"
	CmdMyWork     = "my_work"
	CmdSetKey     = "set_key"
)

// workCommands is the work commands, in the order the schema lists them.
var workCommands = []string{
	CmdEpics, CmdEpicCreate, CmdEpicUpdate, CmdWorkList, CmdWorkCounts, CmdWorkGet, CmdWorkCreate, CmdWorkUpdate, CmdArchive, CmdRestore, CmdStanding,
	CmdMyWork, CmdSetKey,
}

// maxWorkBatch is how many work items one call creates, changes, archives or
// restores.
const maxWorkBatch = 50

// Work is the arguments of one epic or work item: the call's own, and each
// entry of work_items.
type Work struct {
	// Ref names an epic or a work item: WEB-42, or its id.
	Ref           string  `json:"ref,omitempty"`
	Epic          string  `json:"epic,omitempty"`
	Text          *string `json:"text,omitempty"`
	State         *string `json:"state,omitempty"`
	BlockedReason *string `json:"blocked_reason,omitempty"`
	BlockedBy     *string `json:"blocked_by,omitempty"`
	Outcome       *string `json:"outcome,omitempty"`
	Assignee      *string `json:"assignee,omitempty"`
	Owner         *string `json:"owner,omitempty"`
	Due           *string `json:"due,omitempty"`
	EpicStatus    *string `json:"epic_status,omitempty"`
	SubProject    *string `json:"sub_project,omitempty"`
	// WorkTitle is an entry's title; the call's own is title.
	WorkTitle string `json:"title,omitempty"`
	// Rank places a work item in its column; Before and After beside another.
	Rank   *float64 `json:"rank,omitempty"`
	Before string   `json:"before,omitempty"`
	After  string   `json:"after,omitempty"`
	// BaseVersion is an entry's version; the call's own is the top-level
	// base_version, which is shallower and so read first.
	BaseVersion int `json:"base_version,omitempty"`
	// Attributes is an entry's values by group and attribute (#3711); the call's
	// own is the top-level attributes.
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// WorkArgs is the work commands' own arguments.
type WorkArgs struct {
	Work
	WorkLists
	WorkItems workBatch `json:"work_items,omitempty"`
	Open      bool      `json:"open,omitempty"`
	Ongoing   bool      `json:"ongoing,omitempty"`
	Key       string    `json:"key,omitempty"`
	// Archived lists the archived items instead of the ones on the board. Both
	// are a page at a time from Offset.
	Archived bool `json:"archived,omitempty"`
	Offset   int  `json:"offset,omitempty"`
}

// workBatch is work_items as a caller sends it: an array, or a string holding
// the array as JSON.
type workBatch []Work

// UnmarshalJSON reads either.
func (b *workBatch) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		raw = []byte(s)
	}
	if err := json.Unmarshal(raw, (*[]Work)(b)); err != nil {
		return fmt.Errorf("work_items is a list of work items: %w", err)
	}
	return nil
}

// workHandlers are the work commands.
func (t *Tool) workHandlers() map[string]handler {
	w := t.Work
	ar := &workarchive.Service{DB: w.DB, Work: w}
	return map[string]handler{
		CmdEpics: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			list, err := w.EpicsOf(ctx, a, workitem.EpicList{Project: in.Project, Open: in.Open, Attributes: workitem.AttributeFilter{JSON: in.Attributes}})
			return keyed("epics", t.linked(list), err)
		},
		CmdEpicCreate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			e, err := w.CreateEpic(ctx, a, workitem.EpicInput{
				Project: in.Project, Title: in.Title, Text: deref(in.Text), Owner: deref(in.Owner), Due: deref(in.Due), Ongoing: in.Ongoing,
				Attributes: in.Attributes,
			})
			return t.linked(e), err
		},
		CmdEpicUpdate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			e, err := w.UpdateEpic(ctx, a, in.Ref, in.Project, epicChange(in))
			return t.linked(e), err
		},
		CmdWorkList:   t.workList,
		CmdWorkCounts: t.workCounts,
		CmdWorkGet: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			e, it, err := w.Get(ctx, a, in.Ref, in.Project)
			if e != nil {
				return keyed("epic", t.linked(e), err)
			}
			return keyed("work_item", t.linked(it), err)
		},
		CmdWorkCreate: t.workCreate,
		CmdWorkUpdate: t.workUpdate,
		CmdArchive:    t.workMove(ar.Archive),
		CmdRestore:    t.workMove(ar.Restore),
		CmdStanding: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			st, err := w.StandingOf(ctx, a, in.Project, firstOf(in.Epic, in.Ref))
			return t.linked(st), err
		},
		CmdMyWork: func(ctx context.Context, a project.Actor, _ Input) (any, error) {
			mine, err := w.MyWorkOf(ctx, a)
			return t.linked(mine), err
		},
		CmdSetKey: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			key, err := w.SetKey(ctx, a, in.Project, in.Key)
			return keyed("key", key, err)
		},
	}
}

// linked is v with each epic's and work item's portal address.
func (t *Tool) linked(v any) any { return worksearch.WithPortalURLs(t.PortalBase, v) }

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func epicChange(in Input) workitem.EpicChange {
	c := workitem.EpicChange{
		Text: in.Text, BaseVersion: in.BaseVersion, Status: in.EpicStatus, Owner: in.Owner, Due: in.Due, SubProject: in.SubProject,
		Attributes: in.Attributes,
	}
	if in.Title != "" {
		c.Title = &in.Title
	}
	return c
}

// entries is the work items a call names: work_items, or the call itself.
func entries(in Input) ([]Work, error) {
	if len(in.WorkItems) > maxWorkBatch {
		return nil, &project.RefusedError{Msg: fmt.Sprintf("work_items holds at most %d entries", maxWorkBatch)}
	}
	if len(in.WorkItems) > 0 {
		return in.WorkItems, nil
	}
	one := in.Work
	one.WorkTitle, one.BaseVersion, one.Attributes = in.Title, in.BaseVersion, in.Attributes
	return []Work{one}, nil
}

// batchResult is one entry of a call naming several work items.
type batchResult struct {
	Index    int              `json:"index"`
	WorkItem *workitem.Item   `json:"work_item,omitempty"`
	Error    string           `json:"error,omitempty"`
	Matches  []workitem.Match `json:"matches,omitempty"`
}

// workCreate adds one work item, or each of work_items. The caller's projects
// are read once for the call, and every entry is checked against them (#3263).
func (t *Tool) workCreate(ctx context.Context, a project.Actor, in Input) (any, error) {
	list, err := entries(in)
	if err != nil {
		return nil, err
	}
	items := make([]workitem.ItemInput, len(list))
	for i, e := range list {
		items[i] = workitem.ItemInput{
			Project: in.Project, Epic: firstOf(e.Epic, in.Epic), Title: e.WorkTitle, Text: deref(e.Text), State: deref(e.State),
			Assignee: deref(e.Assignee), Due: deref(e.Due), BlockedReason: deref(e.BlockedReason), BlockedBy: deref(e.BlockedBy),
			Outcome: deref(e.Outcome), Attributes: e.Attributes,
		}
	}
	w, err := t.Work.Writing(ctx, a)
	if err != nil {
		return t.answers(in, failed(len(list), err))
	}
	return t.answers(in, w.CreateItems(ctx, items))
}

// workUpdate changes one work item, or each of work_items.
func (t *Tool) workUpdate(ctx context.Context, a project.Actor, in Input) (any, error) {
	list, err := entries(in)
	if err != nil {
		return nil, err
	}
	w, err := t.Work.Writing(ctx, a)
	if err != nil {
		return t.answers(in, failed(len(list), err))
	}
	out := make([]workitem.Changed, len(list))
	for i, e := range list {
		out[i].Item, out[i].Err = w.UpdateItem(ctx, e.Ref, in.Project, itemChange(e))
	}
	return t.answers(in, out)
}

// archived is a page of archived work items as work_list answers it.
func archived(t *Tool, page *workitem.ArchivePage, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return t.itemsPage(page.Items, page.Total, page.Limit, page.Offset), nil
}

// workMove archives or restores one work item, or each of work_items.
func (t *Tool) workMove(
	move func(ctx context.Context, a project.Actor, refs []string, in string) ([]workitem.Changed, error),
) handler {
	return func(ctx context.Context, a project.Actor, in Input) (any, error) {
		list, err := entries(in)
		if err != nil {
			return nil, err
		}
		refs := make([]string, len(list))
		for i, e := range list {
			refs[i] = e.Ref
		}
		out, err := move(ctx, a, refs, in.Project)
		if err != nil {
			return nil, err
		}
		return t.answers(in, out)
	}
}

// itemChange is what one entry of work_update changes.
func itemChange(e Work) workitem.ItemChange {
	c := workitem.ItemChange{
		Text: e.Text, BaseVersion: e.BaseVersion, State: e.State, BlockedReason: e.BlockedReason, BlockedBy: e.BlockedBy,
		Outcome: e.Outcome, Assignee: e.Assignee, Due: e.Due, Rank: e.Rank, Before: e.Before, After: e.After,
		Attributes: e.Attributes,
	}
	if e.WorkTitle != "" {
		c.Title = &e.WorkTitle
	}
	if e.Epic != "" {
		c.Epic = &e.Epic
	}
	return c
}

// failed is err as the result of each of n entries.
func failed(n int, err error) []workitem.Changed {
	out := make([]workitem.Changed, n)
	for i := range out {
		out[i].Err = err
	}
	return out
}

// answers is what each entry came to: one entry answers as its own call,
// several answer each entry's result or the reason it was refused.
func (t *Tool) answers(in Input, list []workitem.Changed) (any, error) {
	if len(in.WorkItems) == 0 {
		return keyed("work_item", t.linked(list[0].Item), list[0].Err)
	}
	out := make([]batchResult, 0, len(list))
	for i, c := range list {
		r := batchResult{Index: i, WorkItem: c.Item}
		if c.Err != nil {
			r.WorkItem, r.Error = nil, Message(c.Err, in.Project)
			if amb, ok := errors.AsType[*workitem.AmbiguousError](c.Err); ok {
				r.Matches = amb.Matches
			}
		}
		t.linked(r.WorkItem)
		out = append(out, r)
	}
	return map[string]any{"results": out}, nil
}

// workMessage is the sentence a caller is shown for a work error, "" for one
// that is not.
func workMessage(err error) string {
	var refusal *workitem.RefusedError
	var missing *workitem.NotFoundError
	var amb *workitem.AmbiguousError
	var stale *workitem.ConflictError
	var list *worklist.RefusedError
	switch {
	case errors.As(err, &refusal):
		return refusal.Msg
	case errors.As(err, &list):
		return list.Msg
	case errors.As(err, &stale):
		return stale.Msg
	case errors.As(err, &missing), errors.As(err, &amb):
		return err.Error()
	case errors.Is(err, workitem.ErrNotAllowed):
		return err.Error()
	}
	return ""
}

// workProperties are the work commands' arguments in the schema.
func workProperties(str func(string) map[string]any) map[string]any {
	entry := map[string]any{
		"ref":            str("work_get, work_update, work_archive, work_restore, epic_update, standing: the epic or work item, as WEB-42 or by its id. A reference two of your projects share lists both; name the project too."),
		"epic":           str("work_create: the epic it goes in (the project's Ongoing work when omitted). work_update: moves the item to this epic of its project. work_list, work_counts, standing: only this epic."),
		"text":           str("epic_create, epic_update, work_create, work_update: the markdown text."),
		"state":          map[string]any{kType: tString, kEnum: workitem.States, kDescription: "work_create, work_update: the state (backlog when created without one). Blocked needs blocked_reason or blocked_by; closed needs outcome."},
		"blocked_reason": str("work_create, work_update: what a blocked item waits on, one line."),
		"blocked_by":     str("work_create, work_update: the work item of the same project a blocked item waits on, as WEB-41."),
		"outcome":        map[string]any{kType: tString, kEnum: []string{workitem.OutcomeDone, workitem.OutcomeDropped}, kDescription: "work_create, work_update: how a closed item ended."},
		"assignee":       str("work_create, work_update: the person assigned, by email, who must be able to open the project; \"\" unassigns. work_list, work_counts: only this person's items, \"me\" for yours, \"none\" for unassigned."),
		"owner":          str("epic_create, epic_update: the epic's owner, by email (you when omitted on create)."),
		"due":            str("epic_create, epic_update, work_create, work_update: the due date, YYYY-MM-DD; \"\" clears it. An ongoing epic has none."),
		"epic_status":    map[string]any{kType: tString, kEnum: []string{workitem.EpicOpen, workitem.EpicClosed, workitem.EpicActive, workitem.EpicArchived}, kDescription: "epic_update: open or closed for a dated epic (it closes with no open work in it); active or archived for an ongoing one, which is never closed."},
		"sub_project":    str("epic_update: the id of the sub-project the epic led to; \"\" clears it."),
		"title":          str("add_page, epic_create, work_create: the title. epic_update, work_update: a new title."),
		"rank":           map[string]any{kType: "number", kDescription: "work_update: the item's place in its board column, lowest first."},
		"before":         str("work_update: place the item just before this work item of its project in its column, as WEB-40."),
		"after":          str("work_update: place the item just after this work item of its project in its column, as WEB-40."),
	}
	inEntry := map[string]any{"attributes": map[string]any{
		kType:        []string{tObject, tString},
		kDescription: "work_create, work_update: this entry's values by group and attribute, as the call's own attributes take them.",
	}, "base_version": map[string]any{kType: tInteger, kDescription: "This entry's version as you read it; a change since is refused, naming who made it."}}
	maps.Copy(inEntry, entry)
	item := map[string]any{kType: tObject, kProperties: inEntry}
	props := map[string]any{
		"work_items": map[string]any{
			kType: []string{tArray, tString}, "maxItems": maxWorkBatch, kItems: item,
			kDescription: "work_create, work_update, work_archive, work_restore: several work items in one call, each with its own arguments (ref for any but a create); " +
				"a list, or the list as a string of JSON. Each is checked and applied as its own call would be, and the answer lists each result or its reason.",
		},
		"archived": map[string]any{kType: tBoolean, kDescription: "work_list: the archived work items instead of the ones on the board, the last archived first, " +
			"50 a page unless limit says otherwise (200 at most); total is how many there are."},
		"offset":  map[string]any{kType: tInteger, kDescription: "work_list: how many of the list to pass over, for the next page."},
		"open":    map[string]any{kType: tBoolean, kDescription: "epics: leave out closed and archived epics."},
		"ongoing": map[string]any{kType: tBoolean, kDescription: "epic_create: an ongoing epic, active with no due date and never closed, as Ongoing work is."},
		"key":     str("set_key: the key the project's references start with, as WEB (1 to 10 capital letters and digits). Lead."),
	}
	maps.Copy(props, entry)
	maps.Copy(props, listProperties())
	return props
}

// workDescription is what the description says of work.
const workDescription = "Work: a project's epics hold its work items. Each is referenced by the project's key and a number, as WEB-42 " +
	"(the key is suggested from the name; set_key changes it; two projects may share one). Every project starts with the ongoing epic " +
	"\"Ongoing work\", which has no due date and is never closed. A work item is backlog, todo, blocked (with a reason) or closed " +
	"(done or dropped), and has an assignee and a due date; it is late past its due date. epics lists a project's epics with how their " +
	"work stands; work_list lists items of one project, or without project of every project you are on, each with its project, blocked reason and due " +
	"date, a page at a time with total (assignee=\"me\" for yours, assignees for several people, projects, include_sub_projects, states, epic, " +
	"due_when and query narrow it); work_counts takes the same filters and answers how much each person has, or with by=project each project, by state: " +
	"open, backlog, todo, blocked, late and closed in the last closed_days; work_get reads one by reference; work_create and work_update add and " +
	"change them, one or many with work_items; work_archive takes closed and backlog items off the board, one or many, and work_restore " +
	"puts them back at the end of their column (Lead). An archived item keeps its reference and is only read until it is restored; " +
	"work_list with archived=true lists them, and search with sources=[\"work\"] finds them with archived=true. standing says how a project or an epic is going (late, blocked, due after its epic, closed " +
	"lately); my_work is the work assigned to you across your projects. " +
	"Epics and work items hold the attributes their project has on: work_get and epics return them, epic_create, epic_update, work_create and " +
	"work_update set them with attributes, and work_list and epics filter by them. Viewers read; members and leads change work. "
