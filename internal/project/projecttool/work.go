package projecttool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool/viaportal"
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
	Start         *string `json:"start,omitempty"`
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
	return map[string]handler{
		CmdEpics: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			list, err := w.EpicsOf(ctx, a, workitem.EpicList{Project: in.Project, Open: in.Open, Attributes: workitem.AttributeFilter{JSON: in.Attributes}})
			return keyed("epics", t.linked(list), err)
		},
		CmdEpicCreate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			e, err := w.CreateEpic(ctx, a, workitem.EpicInput{
				Project: in.Project, Title: in.Title, Text: deref(in.Text), Owner: deref(in.Owner), Start: deref(in.Start), Due: deref(in.Due), Ongoing: in.Ongoing,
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
		CmdWorkGet:    t.workGet,
		CmdWorkCreate: t.workCreate,
		CmdWorkUpdate: t.workUpdate,
		CmdStanding: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			st, err := w.StandingOf(ctx, a, in.Project, firstOf(in.Epic, in.Ref))
			return t.linked(st), err
		},
		CmdMyWork: t.myWork,
		CmdSetKey: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			key, err := w.SetKey(ctx, a, in.Project, in.Key)
			return keyed("key", key, err)
		},
	}
}

// workGet reads an epic or a work item, and what was last said about it.
func (t *Tool) workGet(ctx context.Context, a project.Actor, in Input) (any, error) {
	e, it, err := t.Work.Get(ctx, a, in.Ref, in.Project)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	var page string
	if e != nil {
		out["epic"], page = t.linked(e), e.ID
	} else {
		out["work_item"], page = t.linked(it), it.ID
	}
	if t.Via != nil {
		if said := t.Via.Latest(ctx, page); said != nil {
			out["comments"] = said
		}
	}
	return out, nil
}

// mine is my_work's answer.
type mine struct {
	*workitem.MyWork
	// Mentions are the comments that wait for the caller's answer.
	Mentions *viaportal.Naming `json:"mentions,omitempty"`
}

func (t *Tool) myWork(ctx context.Context, a project.Actor, _ Input) (any, error) {
	work, err := t.Work.MyWorkOf(ctx, a)
	if err != nil {
		return nil, err
	}
	t.linked(work)
	out := mine{MyWork: work}
	if t.Via != nil {
		out.Mentions = t.Via.Mentions(ctx)
	}
	return out, nil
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
		Text: in.Text, BaseVersion: in.BaseVersion, Status: in.EpicStatus, Owner: in.Owner, Start: in.Start, Due: in.Due, SubProject: in.SubProject,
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
			Assignee: deref(e.Assignee), Start: deref(e.Start), Due: deref(e.Due), BlockedReason: deref(e.BlockedReason), BlockedBy: deref(e.BlockedBy),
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

// archiveClosed archives a project's work items that were closed before a day.
func (t *Tool) archiveClosed(ctx context.Context, in Input) (any, error) {
	if len(in.WorkItems) > 0 || in.Ref != "" {
		return nil, &project.RefusedError{Msg: "send closed_before, or ref or work_items, not both"}
	}
	if t.Via == nil {
		return nil, &project.RefusedError{Msg: "closed_before is not served here; name the work items"}
	}
	return t.Via.ArchiveClosed(ctx, in.Project, in.ClosedBefore)
}

// workMove archives or restores one work item, or each of work_items.
func (t *Tool) workMove(
	move func(ctx context.Context, a project.Actor, refs []string, in string) ([]workitem.Changed, error),
) handler {
	return func(ctx context.Context, a project.Actor, in Input) (any, error) {
		if in.Command == CmdArchive && in.ClosedBefore != "" {
			return t.archiveClosed(ctx, in)
		}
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
		Outcome: e.Outcome, Assignee: e.Assignee, Start: e.Start, Due: e.Due, Rank: e.Rank, Before: e.Before, After: e.After,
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
