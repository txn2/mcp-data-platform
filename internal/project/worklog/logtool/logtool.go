// Package logtool is the actions of manage_project for logbooks: what is recorded
// on projects, epics and work items (#3712), beside its budget (#3713), and the
// reports over it and over work items (#3714), which can be saved (#3739). It
// answers from the services the portal's routes use.
package logtool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
)

// MaxAtOnce is the most entries one call records.
const MaxAtOnce = worklog.MaxAtOnce

// The commands.
const (
	CmdLogs   = "logs"
	CmdAdd    = "log_add"
	CmdUpdate = "log_update"
	CmdRemove = "log_remove"
	CmdList   = "log_list"
	CmdReport = "report"
	CmdSaved  = "reports"
	CmdSave   = "report_save"
	CmdDrop   = "report_remove"
	CmdClose  = "log_close"
	CmdOpen   = "log_open"
)

// Commands is every command, in the order the schema lists them.
var Commands = []string{CmdLogs, CmdAdd, CmdUpdate, CmdRemove, CmdList, CmdReport, CmdSaved, CmdSave, CmdDrop, CmdClose, CmdOpen}

// Tool answers the commands.
type Tool struct {
	Entries *worklog.Service
	Reports *logreport.Service
	// Saved is the reports kept under a name.
	Saved *savedreport.Service
	// Named is the epic or work item a reference names, among those the actor
	// opens and, with one, in a project.
	Named func(ctx context.Context, actor project.Actor, ref, in string) (kind, id string, err error)
	// PortalBase is the deployment's public portal address, "" for none.
	PortalBase string
}

// Args is the commands' own arguments.
type Args struct {
	Log string `json:"log,omitempty"`
	// Entry is the one log_update and log_remove change.
	Entry string `json:"entry,omitempty"`
	// Who is the person an entry is of.
	Who    *string `json:"person,omitempty"`
	Day    *string `json:"day,omitempty"`
	Note   *string `json:"note,omitempty"`
	Values Values  `json:"values,omitempty"`
	// Entries is several entries in one call, in place of the call's own.
	Entries  Batch   `json:"entries,omitempty"`
	Again    bool    `json:"again,omitempty"`
	Show     string  `json:"show,omitempty"`
	Rows     string  `json:"rows,omitempty"`
	Columns  string  `json:"columns,omitempty"`
	Currency string  `json:"currency,omitempty"`
	Row      *string `json:"row,omitempty"`
	Column   *string `json:"column,omitempty"`
	// ReportStates is which work items a report counts. states is of work_list,
	// and names the states of the board.
	ReportStates string `json:"report_states,omitempty"`
	Dates        string `json:"dates,omitempty"`
	// Saved is a saved report, by its name or its id, and Shared who else opens
	// it: Nobody, project with SharedWith, or everyone.
	Saved      string  `json:"saved,omitempty"`
	Shared     *string `json:"shared,omitempty"`
	SharedWith string  `json:"shared_with,omitempty"`
	// Expected is the number of entries log_close was told it covers.
	Expected *int `json:"expected,omitempty"`
}

// Shared is the arguments the commands have in common with others.
type Shared struct {
	// Name is the name report_save gives, nil for none.
	Name                        *string
	Project, Ref, Key, From, To string
	Limit, Offset, BaseVersion  int
}

// One is an entry of a call that records several. What it leaves out is the
// call's own.
type One struct {
	Log     string `json:"log,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Project string `json:"project,omitempty"`
	Person  string `json:"person,omitempty"`
	Day     string `json:"day,omitempty"`
	Note    string `json:"note,omitempty"`
	Values  Values `json:"values,omitempty"`
	Key     string `json:"key,omitempty"`
}

// Values is what an entry holds by the field's key, as a caller sends it: an
// object, or a string of the object as JSON.
type Values map[string]json.RawMessage

// UnmarshalJSON reads either.
func (v *Values) UnmarshalJSON(raw []byte) error {
	return unpack(raw, (*map[string]json.RawMessage)(v), "values is an object of values by the field's key")
}

// Batch is entries as a caller sends it: an array, or a string of the array as
// JSON.
type Batch []One

// UnmarshalJSON reads either.
func (b *Batch) UnmarshalJSON(raw []byte) error {
	return unpack(raw, (*[]One)(b), "entries is a list of entries")
}

func unpack(raw []byte, into any, want string) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		raw = []byte(s)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		// The error of the decoder would repeat what was sent.
		return errors.New(want)
	}
	return nil
}

// Run answers a command.
func (t *Tool) Run(ctx context.Context, actor project.Actor, command string, in Args, with Shared) (any, error) {
	switch command {
	case CmdLogs:
		return t.logs(ctx, actor, with)
	case CmdAdd:
		return t.add(ctx, actor, in, with)
	case CmdUpdate:
		return t.update(ctx, actor, in, with)
	case CmdRemove:
		if _, err := t.Entries.Remove(ctx, actor, in.Entry); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case CmdList:
		return t.list(ctx, actor, in, with)
	case CmdSaved:
		return t.saved(ctx, actor)
	case CmdSave:
		return t.save(ctx, actor, in, with)
	case CmdDrop:
		return t.drop(ctx, actor, in)
	case CmdClose:
		return t.close(ctx, actor, in, with)
	case CmdOpen:
		return t.shown(t.Entries.Open(ctx, actor, with.Project, in.Log))
	}
	return t.report(ctx, actor, in, with)
}

// on is what a call names: an epic or a work item by its reference, or else a
// project, which ref may name too.
func (t *Tool) on(ctx context.Context, actor project.Actor, ref, in string) (kind, id string, err error) {
	if ref == "" || ref == in {
		return attribute.KindProject, in, nil
	}
	return t.Named(ctx, actor, ref, in)
}

// Logs is logs' answer.
type Logs struct {
	Logs []logdef.Log `json:"logs"`
	// On is what is recorded on the project, epic or work item that was named.
	On *worklog.LoggedOn `json:"on,omitempty"`
}

func (t *Tool) logs(ctx context.Context, actor project.Actor, with Shared) (any, error) {
	list, err := t.Entries.List(ctx, actor)
	if err != nil || with.Ref == "" && with.Project == "" {
		return Logs{Logs: list}, err
	}
	kind, id, err := t.on(ctx, actor, with.Ref, with.Project)
	if err != nil {
		return nil, err
	}
	at, err := t.Entries.Logged(ctx, actor, kind, id)
	return Logs{Logs: list, On: at}, err
}

// Total is what is recorded on one item now, with everything beneath it.
type Total struct {
	Kind      string           `json:"kind"`
	ID        string           `json:"id"`
	Reference string           `json:"reference,omitempty"`
	Title     string           `json:"title"`
	Logged    []logview.Logged `json:"logged"`
}

// Added is log_add's answer: the entries, those that were there already, and
// the new totals of what they are on.
type Added struct {
	Entries  []worklog.Entry `json:"entries"`
	Existing []worklog.Entry `json:"existing,omitempty"`
	Notice   string          `json:"notice,omitempty"`
	Totals   []Total         `json:"totals"`
}

func (t *Tool) add(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	list := in.Entries
	if len(list) == 0 {
		list = Batch{{Values: in.Values, Key: with.Key}}
	}
	if len(list) > MaxAtOnce {
		return nil, &worklog.RefusedError{Msg: fmt.Sprintf("send 1 to %d entries at once", MaxAtOnce), Entry: -1}
	}
	sent := make([]worklog.NewEntry, 0, len(list))
	for i, e := range list {
		n := worklog.NewEntry{
			Log: or(e.Log, in.Log), Person: or(e.Person, text(in.Who)), Day: or(e.Day, text(in.Day)), Note: or(e.Note, text(in.Note)), Values: e.Values, Key: e.Key,
		}
		ref := e.Ref
		if ref == "" && e.Project == "" {
			ref = with.Ref
		}
		var err error
		if n.Kind, n.ID, err = t.on(ctx, actor, ref, or(e.Project, with.Project)); err != nil {
			return nil, numbered(err, i, len(list))
		}
		sent = append(sent, n)
	}
	made, err := t.Entries.Add(ctx, actor, sent, in.Again)
	if err != nil {
		return nil, err
	}
	out := Added{Entries: t.linked(made.Entries), Existing: t.linked(made.Existing)}
	if len(made.Existing) > 0 {
		out.Notice = "The entries in existing were there already and were not recorded again. Send again=true to record an equal entry on purpose."
	}
	out.Totals, err = t.totals(ctx, actor, append(made.Entries, made.Existing...))
	return out, err
}

// numbered says which of several entries an error is about.
func numbered(err error, i, of int) error {
	if of == 1 {
		return err
	}
	return fmt.Errorf("entry %d: %w", i+1, err)
}

func (t *Tool) totals(ctx context.Context, actor project.Actor, list []worklog.Entry) ([]Total, error) {
	out, seen := []Total{}, map[string]bool{}
	for _, e := range list {
		if seen[e.On.ID] {
			continue
		}
		seen[e.On.ID] = true
		at, err := t.Entries.Logged(ctx, actor, e.On.Kind, e.On.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Total{Kind: e.On.Kind, ID: e.On.ID, Reference: e.On.Reference, Title: e.On.Title, Logged: at.Logs})
	}
	return out, nil
}

func (t *Tool) update(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	p := worklog.Patch{Project: with.Project, Person: in.Who, Day: in.Day, Note: in.Note, Values: in.Values, Version: with.BaseVersion}
	if with.Ref != "" {
		kind, id, err := t.on(ctx, actor, with.Ref, with.Project)
		if err != nil {
			return nil, err
		}
		p.Kind, p.ID = &kind, &id
	}
	e, err := t.Entries.Update(ctx, actor, in.Entry, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entry": t.linked([]worklog.Entry{*e})[0]}, nil
}

func (t *Tool) list(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	want := worklog.Wanted{Under: true, Log: in.Log, Person: text(in.Who), From: with.From, To: with.To}
	if with.Ref != "" || with.Project != "" {
		var err error
		if want.Kind, want.ID, err = t.on(ctx, actor, with.Ref, with.Project); err != nil {
			return nil, err
		}
	}
	page, err := t.Entries.Find(ctx, actor, want, worklog.Part{Offset: with.Offset, Limit: with.Limit})
	if err == nil {
		t.linked(page.Entries)
	}
	return page, err
}

// report is a report, or what one of its figures counts when a row or a column is
// named. Of a saved one, what the call names takes the place of what it holds.
func (t *Tool) report(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	var look savedreport.Look
	var of *savedreport.Report
	if in.Saved != "" {
		var err error
		if of, err = t.Saved.Find(ctx, actor, in.Saved); err != nil {
			return nil, err
		}
		look = of.Look
	}
	look = chosen(look, in, with)
	a, err := look.Asked(t.Saved.Today())
	if err != nil {
		return nil, err
	}
	if with.From != "" || with.To != "" {
		a.From, a.To = with.From, with.To
	}
	if in.Row != nil || in.Column != nil {
		return t.behind(ctx, actor, a, in, with)
	}
	r, err := t.Reports.Read(ctx, actor, a)
	if err != nil || of == nil {
		return r, err
	}
	return Opened{Saved: t.at(*of), Report: r}, nil
}

func (t *Tool) behind(ctx context.Context, actor project.Actor, a logreport.Asked, in Args, with Shared) (any, error) {
	page, err := t.Reports.Behind(ctx, actor, a, logreport.Behind{Row: in.Row, Column: in.Column}, worklog.Part{Offset: with.Offset, Limit: with.Limit})
	if err == nil {
		t.linked(page.Entries)
	}
	return page, err
}

// Closing is log_close's answer to a call that does not say yet how many
// entries it covers.
type Closing struct {
	*worklog.Closing
	Day    string `json:"day"`
	Notice string `json:"notice"`
}

// close closes the days of a logbook. Without expected it changes nothing and
// answers what the close would cover, as the portal's dialog says it.
func (t *Tool) close(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	if in.Expected != nil {
		return t.shown(t.Entries.Close(ctx, actor, with.Project, in.Log, worklog.Close{UpTo: text(in.Day), Expected: in.Expected}))
	}
	held, err := t.Entries.Closing(ctx, actor, with.Project, in.Log, text(in.Day))
	if err != nil {
		return nil, err
	}
	return Closing{Closing: held, Day: text(in.Day), Notice: fmt.Sprintf(
		"Nothing is closed yet. Send the same with expected=%d to close these entries: nobody can then add, change, delete or restore one up to that day until a Lead opens the days again.", held.Entries)}, nil
}

// shown is every logbook of a project after its days were closed or opened.
func (*Tool) shown(list []worklog.ProjectLog, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"logs": list}, nil
}

// linked gives each entry the address a person opens what it is on at.
func (t *Tool) linked(list []worklog.Entry) []worklog.Entry {
	for i := range list {
		list[i].On.URL = strings.TrimRight(t.PortalBase, "/") + list[i].On.URL
	}
	return list
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Message is the sentence a caller is shown for an error of a logbook, "" for one
// that is not.
func Message(err error) string {
	var no *worklog.RefusedError
	var counted *worklog.RecountedError
	var unread *logreport.RefusedError
	var stale *basedon.StaleError
	var unsaved *savedreport.RefusedError
	switch {
	case errors.As(err, &no) && no.Entry >= 0:
		return fmt.Sprintf("entry %d: %s; nothing was recorded", no.Entry+1, no.Msg)
	case errors.As(err, &no):
		return no.Msg
	case errors.As(err, &counted):
		return counted.Error()
	case errors.As(err, &unread) && len(unread.Currencies) > 0:
		return unread.Msg + " currency is one of " + strings.Join(unread.Currencies, ", ")
	case errors.As(err, &unread) && unread.Missing:
		return unread.Msg + " (" + unread.Part + ")"
	case errors.As(err, &unread):
		return unread.Msg
	case errors.As(err, &unsaved):
		return unsaved.Msg
	case errors.Is(err, savedreport.ErrNotFound):
		return "no such report that you can open; reports lists them"
	case errors.As(err, &stale):
		return stale.Error() + "; read it again with log_list"
	case errors.Is(err, worklog.ErrNotFound):
		return "no such project, epic, work item or entry that you can open"
	case errors.Is(err, worklog.ErrNotAllowed):
		return err.Error()
	}
	return ""
}
