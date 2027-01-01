//go:build integration

package projecttool

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestWorkAcrossProjectsRealDB (#3709): work_list with no project answers the
// items of every project the caller is on, narrowed and paged as in one, and
// work_counts how much each person and each project has.
func TestWorkAcrossProjectsRealDB(t *testing.T) {
	const dana, sam = "dana@example.com", "sam@example.com"
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	tool := &Tool{Service: svc, Actor: actorFrom, Work: &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }}}
	for _, p := range []project.Project{{ID: "prj_a", Name: "Store opening"}, {ID: "prj_a1", Name: "Signs", ParentID: "prj_a"}, {ID: "prj_b", Name: "Website"}, {ID: "prj_x", Name: "Payroll"}} {
		p.Status = project.StatusActive
		who := dana
		if p.ID == "prj_x" {
			who = sam
		}
		require.NoError(t, store.Insert(ctx, &p, project.Member{Email: who, Role: project.RoleLead, AddedBy: who}))
	}
	add := func(who string, in workitem.ItemInput) {
		t.Helper()
		_, err := tool.Work.CreateItem(ctx, project.Actor{Email: who}, in)
		require.NoError(t, err)
	}
	add(dana, workitem.ItemInput{Project: "prj_a", Title: "Rent a van", State: "todo", Assignee: dana, Due: "2020-01-02"})
	add(dana, workitem.ItemInput{Project: "prj_a1", Title: "Print the signs", State: "blocked", BlockedReason: "The printer is shut", Assignee: sam, Start: "2020-01-01"})
	add(dana, workitem.ItemInput{Project: "prj_b", Title: "Write the copy", Assignee: dana, Due: "2099-01-01"})
	add(dana, workitem.ItemInput{Project: "prj_b", Title: "Pick a font"})
	add(dana, workitem.ItemInput{Project: "prj_b", Title: "Choose a host", State: "closed", Outcome: "done", Assignee: sam})
	add(sam, workitem.ItemInput{Project: "prj_x", Title: "Pay everyone", State: "todo", Assignee: dana})

	ask := func(args map[string]any) (out struct {
		Items []workitem.Item `json:"work_items"`
		Total any             `json:"total"`
		Rows  []struct {
			Key, Name                                  string
			Open, Backlog, Todo, Blocked, Late, Closed int
		} `json:"rows"`
	},
	) {
		t.Helper()
		if args["command"] == nil {
			args["command"] = CmdWorkList
		}
		text, isErr := callWork(t, tool, args)
		require.False(t, isErr, text)
		require.NoError(t, json.Unmarshal([]byte(text), &out))
		return out
	}
	titles := func(args map[string]any) []string {
		t.Helper()
		out := []string{}
		for _, it := range ask(args).Items {
			out = append(out, it.Title)
		}
		return out
	}
	assert.Equal(t, []string{"Rent a van", "Write the copy", "Print the signs", "Pick a font", "Choose a host"}, titles(map[string]any{}), "none of Payroll")
	first := ask(map[string]any{"limit": 2, "offset": 1})
	assert.Equal(t, []any{2, 5.0, "Write the copy"}, []any{len(first.Items), first.Total, first.Items[0].Title})
	for name, tc := range map[string]struct {
		args map[string]any
		want []string
	}{
		"mine":                       {map[string]any{"assignee": "me"}, []string{"Rent a van", "Write the copy"}},
		"one person and nobody":      {map[string]any{"assignees": []any{sam, "none"}, "states": "blocked"}, []string{"Print the signs"}},
		"people as a string of JSON": {map[string]any{"assignees": `["none"]`}, []string{"Pick a font"}},
		"a project":                  {map[string]any{"project": "prj_a"}, []string{"Rent a van"}},
		"a project and those below":  {map[string]any{"project": "prj_a", "include_sub_projects": true}, []string{"Print the signs", "Rent a van"}},
		"two projects":               {map[string]any{"projects": []any{"prj_a1", "prj_x"}}, []string{"Print the signs"}},
		"overdue":                    {map[string]any{"late": true}, []string{"Rent a van"}},
		"no dates at all, open":      {map[string]any{"due_when": "undated"}, []string{"Pick a font"}},
		"no due date, open":          {map[string]any{"due_when": "none", "states": []any{"backlog", "todo", "blocked"}}, []string{"Print the signs", "Pick a font"}},
		"words":                      {map[string]any{"query": "website copy"}, []string{"Write the copy"}},
		"an epic":                    {map[string]any{"epic": "WEB-1", "project": "prj_b", "states": "closed"}, []string{"Choose a host"}},
	} {
		assert.Equal(t, tc.want, titles(tc.args), name)
	}

	people := ask(map[string]any{"command": CmdWorkCounts}).Rows
	require.Len(t, people, 3)
	assert.Equal(t, []any{dana, 2, 1, 1}, []any{people[0].Key, people[0].Open, people[0].Todo, people[0].Late})
	assert.Equal(t, []any{sam, 1, 1, 1}, []any{people[1].Key, people[1].Open, people[1].Blocked, people[1].Closed})
	assert.Equal(t, []any{"", 1, 1}, []any{people[2].Key, people[2].Open, people[2].Backlog})
	places := ask(map[string]any{"command": CmdWorkCounts, "by": "project", "assignee": "me", "closed_days": 7}).Rows
	require.Len(t, places, 2)
	assert.Equal(t, []string{"Store opening", "Website"}, []string{places[0].Name, places[1].Name})

	for want, args := range map[string]map[string]any{
		"a state is one of backlog": {"states": `["doing"]`},
		"no epic or work item":      {"epic": "PAY-1"},
	} {
		for _, command := range []string{CmdWorkList, CmdWorkCounts} {
			args["command"] = command
			text, isErr := callWork(t, tool, args)
			assert.True(t, isErr, text)
			assert.Contains(t, text, want)
		}
	}
}
