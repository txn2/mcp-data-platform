//go:build integration

// Package logtest is a small deployment for the tests of logs: three projects,
// a Lead, two Members and a Viewer, with the services as the server puts them
// together.
package logtest

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// The people: Dana leads the project Website, where Mia and Noor are Members and
// Vic a Viewer. Olu is on none of it.
var (
	Admin = project.Actor{Email: "admin@example.com", Admin: true}
	Dana  = project.Actor{Email: "dana@example.com"}
	Mia   = project.Actor{Email: "mia@example.com"}
	Noor  = project.Actor{Email: "noor@example.com"}
	Vic   = project.Actor{Email: "vic@example.com"}
	Olu   = project.Actor{Email: "olu@example.com"}
)

// The projects: Shop is under Website, and Harbor is Olu's own.
const (
	Website = "prj_website"
	Shop    = "prj_shop"
	Harbor  = "prj_harbor"
)

// Today is the day it always is.
const Today = "2027-01-20"

// World is the deployment.
type World struct {
	T          *testing.T
	DB         *sql.DB
	Projects   *project.Service
	Attributes *attribute.Service
	Work       *workitem.Service
	Defs       *logdef.Service
	Logs       *worklog.Service
	Steps      *undo.Steps
	// Records is what was kept in the audit log.
	Records []map[string]any
	// Hidden is the projects a person does not open whatever their team says.
	Hidden map[string][]string
	// Stops fails chosen statements of the logs' own database.
	Stops *testdb.Stops
	// Caller is who a request to undo is made by.
	Caller project.Actor
}

// New is a deployment on a database of its own.
func New(t *testing.T) *World {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	logs, stops := testdb.Stopping(t, dsn)
	w := &World{T: t, DB: db, Stops: stops, Hidden: map[string][]string{}, Steps: undo.New(logs)}
	store := projectstore.New(db)
	w.Projects = &project.Service{Repo: store}
	ctx := context.Background()
	for _, p := range []struct{ id, name, parent, lead string }{{Website, "Website", "", Dana.Email}, {Shop, "Shop", Website, Dana.Email}, {Harbor, "Harbor", "", Olu.Email}} {
		w.must(store.Insert(ctx, &project.Project{ID: p.id, Name: p.name, ParentID: p.parent, Status: project.StatusActive},
			project.Member{Email: p.lead, Role: project.RoleLead, AddedBy: p.lead}))
	}
	for who, role := range map[string]string{Mia.Email: project.RoleMember, Noor.Email: project.RoleMember, Vic.Email: project.RoleViewer} {
		_, err := w.Projects.SetMember(ctx, Dana, Website, project.MemberInput{Email: who, Role: role}, nil)
		w.must(err)
	}
	w.Attributes = &attribute.Service{Repo: attrstore.New(db), Access: access{w}, History: workHistory}
	w.Projects.Attributes = w.Attributes
	w.Work = &workitem.Service{DB: db, Projects: w, Team: w.team, Attributes: &workattr.Service{Attributes: w.Attributes}}
	var one sync.Mutex // a test may change two entries at once
	record := func(action string, detail map[string]any) {
		kept := map[string]any{"did": action}
		for k, v := range detail {
			kept[k] = v
		}
		one.Lock()
		defer one.Unlock()
		w.Records = append(w.Records, kept)
	}
	w.Defs = &logdef.Service{DB: logs, Record: func(_ context.Context, _ attribute.Who, action string, d map[string]any) { record(action, d) }}
	w.Logs = &worklog.Service{
		DB: logs, Projects: w, Logs: w.Defs, Attributes: w.Attributes, Team: w.team,
		Fields: &attribute.Service{Repo: attrstore.Logs(logs), Logs: true, Person: func(_ context.Context, email string) (bool, error) { return email != "nobody@example.com", nil }},
		Names: func(_ context.Context, emails []string) (map[string]string, error) {
			out := map[string]string{}
			for _, e := range emails {
				if e == Mia.Email {
					out[e] = "Mia Chen"
				}
			}
			return out, nil
		},
		Record: func(_ context.Context, _ project.Actor, action string, d map[string]any) { record(action, d) },
		Now:    noon,
	}
	w.Logs.RegisterUndo(w.Steps, func(context.Context) (project.Actor, bool) { return w.Caller, w.Caller.Email != "" })
	return w
}

func workHistory(who attribute.Who, c attribute.Changed) func(ctx context.Context, tx *sql.Tx) error {
	if c.Kind != attribute.KindEpic && c.Kind != attribute.KindWorkItem {
		return nil
	}
	return workattr.History(who, c)
}

func (w *World) must(err error) {
	w.T.Helper()
	require.NoError(w.T, err)
}

// List is the projects actor opens.
func (w *World) List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error) {
	list, err := w.Projects.List(ctx, actor, f)
	out := []project.Summary{}
	for _, p := range list {
		if !contains(w.Hidden[actor.Email], p.ID) {
			out = append(out, p)
		}
	}
	return out, err
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (w *World) team(ctx context.Context, projectID, email string) bool {
	return w.Projects.Opens(ctx, project.Actor{Email: email}, projectID)
}

// access is what a person may do with attributes: what their role on the project
// says, which an epic and a work item have from theirs.
type access struct{ w *World }

func (a access) Levels(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string]attribute.Level, error) {
	of := map[string]string{}
	for _, id := range ids {
		of[id] = id
		if kind != attribute.KindProject {
			var in string
			if err := a.w.DB.QueryRowContext(ctx, `SELECT project_id FROM project_work WHERE page_id = $1`, id).Scan(&in); err != nil {
				return nil, err
			}
			of[id] = in
		}
	}
	out := map[string]attribute.Level{}
	for id, in := range of {
		levels, err := a.w.Projects.AttributeLevels(ctx, project.Actor(who), []string{in})
		if err != nil {
			return nil, err
		}
		out[id] = levels[in]
	}
	return out, nil
}

func (a access) Every(ctx context.Context, _ string) ([]string, error) {
	return a.w.Projects.EveryID(ctx)
}

// Field is a field of a log as an administrator sends it.
func Field(label, typ string) logdef.Field {
	return logdef.Field{Attribute: attribute.Attribute{Label: label, Type: typ}}
}

// ForLeads makes a field one for Leads only.
func ForLeads(f logdef.Field) logdef.Field { f.Visibility = attribute.Managers; return f }

// Everything is what a log can be recorded on.
var Everything = []string{attribute.KindProject, attribute.KindEpic, attribute.KindWorkItem}

// Define saves a log.
func (w *World) Define(in logdef.Input) *logdef.Log {
	w.T.Helper()
	if in.On == nil {
		in.On = Everything
	}
	l, err := w.Defs.Save(context.Background(), attribute.Who(Admin), "", in, true)
	w.must(err)
	return l
}

// Time is a log of hours, with what they are paid for Leads only.
func (w *World) Time() *logdef.Log {
	w.T.Helper()
	kind := Field("Kind", attribute.TypeChoice)
	kind.Options = []attribute.Option{{Label: "Build"}, {Label: "Travel"}}
	hours := Field("Hours", attribute.TypeDuration)
	hours.Required = true
	return w.Define(logdef.Input{Label: "Time", EveryProject: true, Fields: []logdef.Field{hours, kind, ForLeads(Field("Rate", attribute.TypeMoney))}})
}

// Group adds a group of attributes to projects, epics and work items.
func (w *World) Group(label string, fields ...attribute.Attribute) {
	w.T.Helper()
	ctx, who := context.Background(), attribute.Who(Admin)
	g, err := w.Attributes.SaveGroup(ctx, who, attribute.Group{Label: label, Kinds: Everything, EveryProject: true, EveryEpic: true, EveryWorkItem: true}, true)
	w.must(err)
	for _, a := range fields {
		_, err := w.Attributes.SaveConfirmed(ctx, who, g.Key, a, nil)
		w.must(err)
	}
}

// Set gives an item values of attributes, as JSON.
func (w *World) Set(kind, id, values string) {
	w.T.Helper()
	w.must(w.Attributes.Set(context.Background(), attribute.Who(Dana), kind, id, attribute.Edit{Attributes: json.RawMessage(values)}))
}

// Epic adds an epic to a project.
func (w *World) Epic(in, title string) *workitem.Epic {
	w.T.Helper()
	e, err := w.Work.CreateEpic(context.Background(), Admin, workitem.EpicInput{Project: in, Title: title})
	w.must(err)
	return e
}

// Item adds a work item to a project, in an epic when one is named.
func (w *World) Item(in, epic, title string) *workitem.Item {
	w.T.Helper()
	it, err := w.Work.CreateItem(context.Background(), Admin, workitem.ItemInput{Project: in, Epic: epic, Title: title, State: "todo"})
	w.must(err)
	return it
}

// Values is what an entry is sent with.
func Values(raw string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		panic(err)
	}
	return out
}

// Add records one entry.
func (w *World) Add(who project.Actor, n worklog.NewEntry) worklog.Entry {
	w.T.Helper()
	got, err := w.Logs.Add(context.Background(), who, []worklog.NewEntry{n}, true)
	w.must(err)
	require.Len(w.T, got.Entries, 1)
	return got.Entries[0]
}

func noon() time.Time { return time.Date(2027, time.January, 20, 12, 0, 0, 0, time.UTC) }
