//go:build integration

package savedreport_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

var ctx = context.Background()

// guest is a person of an external persona who is on a team all the same.
var guest = project.Actor{Email: "guest@example.org", External: true}

// kept is the saved reports of a deployment.
type kept struct {
	*savedreport.Service
	t *testing.T
	w *logtest.World
}

func keep(t *testing.T) *kept {
	t.Helper()
	w := logtest.New(t)
	k := &kept{&savedreport.Service{Entries: w.Logs}, t, w}
	k.RegisterUndo(w.Steps, func(context.Context) (project.Actor, bool) { return w.Caller, w.Caller.Email != "" })
	return k
}

const hours = `{"log":"time","dates":"month"}`

func input(name, look, shared, with string) savedreport.Input {
	in := savedreport.Input{Name: &name, Shared: &shared, Project: with}
	if look != "" {
		in.Look = json.RawMessage(look)
	}
	return in
}

func (k *kept) save(who project.Actor, name, shared, with string) *savedreport.Report {
	k.t.Helper()
	r, err := k.Create(ctx, who, input(name, hours, shared, with))
	require.NoError(k.t, err)
	return r
}

func (k *kept) names(who project.Actor) []string {
	k.t.Helper()
	list, err := k.List(ctx, who)
	require.NoError(k.t, err)
	out := []string{}
	for _, r := range list {
		out = append(out, r.Name)
	}
	return out
}

// refusal is how a request was refused, and its words.
func refusal(t *testing.T, err error) (kind, words string) {
	t.Helper()
	if errors.Is(err, savedreport.ErrNotFound) {
		return "not found", err.Error()
	}
	var no *savedreport.RefusedError
	require.ErrorAs(t, err, &no)
	switch {
	case no.Conflict:
		return "conflict", no.Msg
	case no.NotAllowed:
		return "not allowed", no.Msg
	}
	return "bad", no.Msg
}

func TestAReportIsKeptRealDB(t *testing.T) {
	k := keep(t)
	look := `{"log":"work_items","show":"count","rows":"attribute:planning.department","columns":"state","dates":"all","project":"prj_website","currency":"usd","states":"open"}`
	made, err := k.Create(ctx, project.Actor{Email: "Mia@Example.com"}, input("  Open work by department ", look, "", ""))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(made.ID, "rep_"))
	assert.Equal(t, savedreport.Report{
		ID: made.ID, Name: "Open work by department", Owner: savedreport.Person{Email: "mia@example.com", Name: "Mia Chen"}, CanChange: true, CanDelete: true,
		Look: savedreport.Look{Log: "work_items", Show: "count", Rows: "attribute:planning.department", Columns: "state", Dates: "all", Project: "prj_website", Currency: "USD", States: "open"},
	}, *made)

	// What is stored is the choices and nothing else.
	var stored string
	require.NoError(t, k.w.DB.QueryRowContext(ctx, `SELECT to_jsonb(r) - 'created_at' - 'updated_at' FROM project_reports r`).Scan(&stored))
	assert.JSONEq(t, `{"id":"`+made.ID+`","owner":"mia@example.com","name":"Open work by department","shared":"","shared_project":null,
		"look":{"log":"work_items","show":"count","rows":"attribute:planning.department","columns":"state","dates":"all","project":"prj_website","currency":"USD","states":"open"}}`, stored)

	renamed := "Work by department"
	got, err := k.Change(ctx, logtest.Mia, made.ID, savedreport.Input{Name: &renamed})
	require.NoError(t, err)
	assert.Equal(t, []any{renamed, made.Look}, []any{got.Name, got.Look}, "what is left out stays")
	got, err = k.Change(ctx, logtest.Mia, made.ID, savedreport.Input{Look: json.RawMessage(hours)})
	require.NoError(t, err)
	assert.Equal(t, []any{renamed, savedreport.Look{Log: "time", Dates: "month"}}, []any{got.Name, got.Look})
	got, err = k.Change(ctx, logtest.Mia, made.ID, savedreport.Input{Name: &renamed})
	require.NoError(t, err, "its own name is not taken")
	assert.Equal(t, renamed, got.Name)

	k.save(logtest.Mia, "a second", "", "")
	assert.Equal(t, []string{"a second", renamed}, k.names(logtest.Mia), "in the order of their names")
	for _, name := range []string{renamed, "WORK by department", " a second "} {
		_, err = k.Create(ctx, logtest.Mia, input(name, hours, "", ""))
		kind, words := refusal(t, err)
		assert.Equal(t, []string{"conflict", "You already have a report by that name"}, []string{kind, words}, name)
	}
	second := "A Second"
	_, err = k.Change(ctx, logtest.Mia, made.ID, savedreport.Input{Name: &second})
	kind, _ := refusal(t, err)
	assert.Equal(t, "conflict", kind)
	k.save(logtest.Noor, renamed, "", "") // somebody else's name is their own

	// The audit log has what was done, and not what the report is called.
	require.NotEmpty(t, k.w.Records)
	assert.Equal(t, map[string]any{"did": "report_save", "report": made.ID, "owner": "mia@example.com", "shared": "", "project": ""}, k.w.Records[0])
	assert.NotContains(t, fmt.Sprint(k.w.Records), "department")
}

func TestWhatAReportIsRefusedForRealDB(t *testing.T) {
	k := keep(t)
	for name, c := range map[string]struct{ name, look, says string }{
		"no name":             {" ", hours, "one line of 1 to 100"},
		"a long name":         {strings.Repeat("ä", 101), hours, "one line of 1 to 100"},
		"two lines":           {"One\ntwo", hours, "one line of 1 to 100"},
		"a credential":        {"token ghp_" + strings.Repeat("a1B2", 9), hours, "a report's name is not a place for a credential"},
		"no choices":          {"A", "", "needs name and look"},
		"nothing chosen":      {"A", "null", "look is an object"},
		"a list":              {"A", `[]`, "look is an object"},
		"a figure":            {"A", `{"log":"time","dates":"all","total":42}`, "look is an object"},
		"which saved report":  {"A", `{"log":"time","dates":"all","saved":"rep_1"}`, "look is an object"},
		"a number for a text": {"A", `{"log":7,"dates":"all"}`, "look is an object"},
		"too much":            {"A", `{"log":"time","dates":"all","show":"` + strings.Repeat("a", 5000) + `"}`, "at most 4 KB"},
		"no log":              {"A", `{"dates":"all"}`, "log is a log's key"},
		"a log by its label":  {"A", `{"log":"Time spent","dates":"all"}`, "log is a log's key"},
		"no dates":            {"A", `{"log":"time"}`, "dates is week"},
		"other dates":         {"A", `{"log":"time","dates":"2027"}`, "dates is week"},
		"a text to show":      {"A", `{"log":"time","dates":"all","show":"our secret plan"}`, "show is a field"},
		"rows of nothing":     {"A", `{"log":"time","dates":"all","rows":"field:"}`, "rows is one of the dimensions"},
		"columns of a text":   {"A", `{"log":"time","dates":"all","columns":"<b>person</b>"}`, "columns is one of the dimensions"},
		"a project by name":   {"A", `{"log":"time","dates":"all","project":"Harbor Street"}`, "project is a project's id"},
		"no such currency":    {"A", `{"log":"time","dates":"all","currency":"dollars"}`, "currency is three letters"},
		"other states":        {"A", `{"log":"work_items","dates":"all","states":"todo"}`, "states is open"},
		"states of a log":     {"A", `{"log":"time","dates":"all","states":"open"}`, "states is of a report over work_items"},
		"a long key":          {"A", `{"log":"` + strings.Repeat("a", 201) + `","dates":"all"}`, "log is a log's key"},
	} {
		_, err := k.Create(ctx, logtest.Mia, input(c.name, c.look, "", ""))
		kind, words := refusal(t, err)
		assert.Equal(t, "bad", kind, name)
		assert.Contains(t, words, c.says, name)
		assert.NotContains(t, words, "ghp_", name)
	}
	_, err := k.Create(ctx, logtest.Mia, input("A", hours, "friends", ""))
	kind, _ := refusal(t, err)
	assert.Equal(t, "bad", kind)
	assert.Empty(t, k.names(logtest.Mia))

	// A log and a field that are not there are not looked up: the report says so
	// when it is read, in the same words for one its owner may not know of.
	_, err = k.Create(ctx, logtest.Mia, input("Of nothing", `{"log":"never-was","show":"rate","dates":"all"}`, "", ""))
	require.NoError(t, err)

	_, err = k.w.DB.ExecContext(ctx, `INSERT INTO project_reports (id, owner, name, look) SELECT 'rep_' || n, $1, 'Report ' || n, '{}' FROM generate_series(1, 49) n`, logtest.Mia.Email)
	require.NoError(t, err)
	_, err = k.Create(ctx, logtest.Mia, input("One more", hours, "", ""))
	kind, words := refusal(t, err)
	assert.Equal(t, "conflict", kind)
	assert.Contains(t, words, "you have 50 saved reports")
	k.save(logtest.Noor, "Somebody else's", "", "")
}

// TestWhoOpensASavedReportRealDB: who reads, changes and deletes a report, by who
// it is shared with.
func TestWhoOpensASavedReportRealDB(t *testing.T) {
	k := keep(t)
	k.save(logtest.Mia, "alone", "", "")
	team := k.save(logtest.Mia, "team", "project", logtest.Website)
	all := k.save(logtest.Mia, "everyone", "everyone", "")
	assert.Equal(t, &project.Ref{ID: logtest.Website, Name: "Website"}, team.SharedWith)
	for _, c := range []struct {
		who  project.Actor
		sees []string
	}{
		{logtest.Mia, []string{"alone", "everyone", "team"}},
		{logtest.Dana, []string{"everyone", "team"}},
		{logtest.Vic, []string{"everyone", "team"}},
		{logtest.Olu, []string{"everyone"}},
		{logtest.Admin, []string{"everyone", "team"}},
		{guest, []string{}},
		{project.Actor{}, []string{"everyone"}},
	} {
		assert.Equal(t, c.sees, k.names(c.who), c.who.Email)
	}
	list, err := k.List(ctx, logtest.Vic)
	require.NoError(t, err)
	assert.Equal(t, []savedreport.Report{
		{ID: all.ID, Name: "everyone", Look: all.Look, Owner: all.Owner, Shared: "everyone"},
		{ID: team.ID, Name: "team", Look: team.Look, Owner: team.Owner, Shared: "project", SharedWith: team.SharedWith},
	}, withoutKept(list))

	mine := "mine"
	for name, c := range map[string]struct {
		who             project.Actor
		id              string
		changes, delete string
	}{
		"a Lead of the project":           {logtest.Dana, team.ID, "not allowed", "not allowed"},
		"a Viewer of it":                  {logtest.Vic, team.ID, "not allowed", "not allowed"},
		"somebody who is not on the team": {logtest.Olu, team.ID, "not found", "not found"},
		"a guest":                         {guest, all.ID, "not found", "not found"},
		"nobody's report":                 {logtest.Mia, "rep_none", "not found", "not found"},
		"an administrator changes none":   {logtest.Admin, all.ID, "not allowed", ""},
	} {
		_, err := k.Change(ctx, c.who, c.id, savedreport.Input{Name: &mine})
		kind, _ := refusal(t, err)
		assert.Equal(t, c.changes, kind, name)
		if c.delete == "" {
			continue
		}
		_, err = k.Remove(ctx, c.who, c.id)
		kind, _ = refusal(t, err)
		assert.Equal(t, c.delete, kind, name)
	}
	alone, err := k.Find(ctx, logtest.Mia, "alone")
	require.NoError(t, err)
	_, err = k.Remove(ctx, logtest.Admin, alone.ID)
	kind, _ := refusal(t, err)
	assert.Equal(t, "not found", kind, "one that is not shared is not even an administrator's")
	_, err = k.Remove(ctx, logtest.Admin, all.ID)
	require.NoError(t, err, "one that is shared is")
	assert.Equal(t, []string{"alone", "team"}, k.names(logtest.Mia))
}

// withoutKept drops what a test cannot name from outside the package.
func withoutKept(list []savedreport.Report) []savedreport.Report {
	raw, err := json.Marshal(list)
	if err != nil {
		panic(err)
	}
	var out []savedreport.Report
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}

// TestWhoSharesAReportRealDB: sharing with a team takes a role that adds to the
// project, and sharing at all a persona that lets its people share (#2241).
func TestWhoSharesAReportRealDB(t *testing.T) {
	k := keep(t)
	none := "no project by that id that you are on the team of"
	for name, c := range map[string]struct {
		who          project.Actor
		shared, with string
		kind, says   string
	}{
		"a Viewer with the team":         {logtest.Vic, "project", logtest.Website, "not allowed", "needs Member or Lead"},
		"with a project they do not see": {logtest.Olu, "project", logtest.Website, "bad", none},
		"with one that is not there":     {logtest.Olu, "project", "prj_none", "bad", none},
		"with no project":                {logtest.Dana, "project", "", "bad", "name the project"},
		"a guest":                        {guest, "", "", "not allowed", "guests cannot save reports"},
		"somebody without an address":    {project.Actor{Personas: []string{"analyst"}}, "", "", "not allowed", "no email address"},
	} {
		_, err := k.Create(ctx, c.who, input("A", hours, c.shared, c.with))
		kind, words := refusal(t, err)
		assert.Equal(t, c.kind, kind, name)
		assert.Contains(t, words, c.says, name)
	}
	viewers := k.save(logtest.Vic, "a Viewer's", "everyone", "")

	k.MayShare = func(project.Actor) bool { return false }
	everyone, nobody, renamed := "everyone", "", "still theirs"
	for name, who := range map[string]project.Actor{"with everyone": logtest.Mia, "with a team": logtest.Dana} {
		in := input("A", hours, "everyone", "")
		if name == "with a team" {
			in = input("A", hours, "project", logtest.Website)
		}
		_, err := k.Create(ctx, who, in)
		kind, words := refusal(t, err)
		assert.Equal(t, []string{"not allowed", "your persona cannot share items"}, []string{kind, words}, name)
	}
	own := k.save(logtest.Mia, "her own", "", "")
	_, err := k.Change(ctx, logtest.Mia, own.ID, savedreport.Input{Shared: &everyone})
	kind, _ := refusal(t, err)
	assert.Equal(t, "not allowed", kind)
	_, err = k.Change(ctx, logtest.Vic, viewers.ID, savedreport.Input{Name: &renamed, Shared: &everyone})
	require.NoError(t, err, "what is shared already is not shared again")
	_, err = k.Change(ctx, logtest.Vic, viewers.ID, savedreport.Input{Shared: &nobody})
	require.NoError(t, err, "and is taken back")
	k.save(logtest.Admin, "an administrator's", "everyone", "")
	assert.Equal(t, []string{"an administrator's", "her own"}, k.names(logtest.Mia))
}

// TestAReportOfATeamItsOwnerLeftRealDB: the team keeps it, its owner reads no
// project's name in it and changes nothing the team opens, and can still take it
// back or delete it.
func TestAReportOfATeamItsOwnerLeftRealDB(t *testing.T) {
	k := keep(t)
	r := k.save(logtest.Mia, "Hours", "project", logtest.Website)
	require.NoError(t, k.w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Mia.Email, ""))
	assert.Equal(t, []string{"Hours"}, k.names(logtest.Dana))
	list, err := k.List(ctx, logtest.Mia)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, []any{"project", (*project.Ref)(nil), true}, []any{list[0].Shared, list[0].SharedWith, list[0].CanChange})
	assert.NotContains(t, fmt.Sprintf("%+v", withoutKept(list)), "ebsite")

	renamed, team, nobody := "Other hours", "project", ""
	for name, in := range map[string]savedreport.Input{
		"a new name":           {Name: &renamed},
		"other choices":        {Look: json.RawMessage(hours)},
		"shared with it again": {Shared: &team, Project: logtest.Website},
	} {
		_, err := k.Change(ctx, logtest.Mia, r.ID, in)
		kind, words := refusal(t, err)
		assert.Equal(t, []string{"not allowed", "you are not on the team this report is shared with; choose again who can open it"}, []string{kind, words}, name)
	}
	_, err = k.Change(ctx, logtest.Mia, r.ID, savedreport.Input{Name: &renamed, Shared: &nobody})
	require.NoError(t, err)
	assert.Equal(t, []string{renamed}, k.names(logtest.Mia))
	assert.Empty(t, k.names(logtest.Dana))

	// Somebody taken off the team opens none of its reports.
	k.save(logtest.Dana, "The team's", "project", logtest.Website)
	assert.Equal(t, []string{"The team's"}, k.names(logtest.Noor))
	require.NoError(t, k.w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Noor.Email, ""))
	assert.Empty(t, k.names(logtest.Noor))

	// One shared with a project that is deleted is its owner's alone.
	k.save(logtest.Olu, "Harbor", "project", logtest.Harbor)
	assert.Contains(t, k.names(logtest.Admin), "Harbor")
	require.NoError(t, k.w.Projects.Delete(ctx, logtest.Olu, logtest.Harbor))
	list, err = k.List(ctx, logtest.Olu)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Empty(t, list[0].Shared)
	assert.NotContains(t, k.names(logtest.Admin), "Harbor")
}

func TestAReportIsFoundByNameRealDB(t *testing.T) {
	k := keep(t)
	k.save(logtest.Dana, "Hours", "everyone", "")
	noors := k.save(logtest.Noor, "hours", "project", logtest.Website)
	for _, named := range []string{noors.ID, " HOURS "} {
		got, err := k.Find(ctx, logtest.Noor, named)
		require.NoError(t, err)
		assert.Equal(t, noors.ID, got.ID, "her own comes first")
	}
	got, err := k.Find(ctx, logtest.Olu, "Hours")
	require.NoError(t, err)
	assert.Equal(t, "dana@example.com", got.Owner.Email, "the one he opens")
	_, err = k.Find(ctx, logtest.Olu, noors.ID)
	kind, _ := refusal(t, err)
	assert.Equal(t, "not found", kind)
	_, err = k.Find(ctx, logtest.Vic, "Hours")
	kind, words := refusal(t, err)
	assert.Equal(t, "bad", kind)
	assert.Contains(t, words, "name one by its id")
	assert.Contains(t, words, noors.ID+" by noor@example.com")
	for _, named := range []string{"", "Hour"} {
		_, err = k.Find(ctx, logtest.Vic, named)
		kind, _ = refusal(t, err)
		assert.Equal(t, "not found", kind)
	}
}

func TestADeletedReportIsPutBackRealDB(t *testing.T) {
	k := keep(t)
	back := func(who project.Actor, id string) error {
		k.w.Caller = who
		return undotest.Take(k.w.Steps, id, who.Email)
	}
	r := k.save(logtest.Mia, "Hours", "project", logtest.Website)
	gone, err := k.Remove(ctx, logtest.Mia, r.ID)
	require.NoError(t, err)
	assert.Empty(t, k.names(logtest.Dana))
	require.ErrorIs(t, back(logtest.Dana, gone.Undo.ID), undo.ErrNotThere, "only who deleted it takes it back")
	require.NoError(t, back(logtest.Mia, gone.Undo.ID))
	again, err := k.Find(ctx, logtest.Dana, r.ID)
	require.NoError(t, err, "with its id, for the widgets and links that name it")
	assert.Equal(t, []any{"Hours", r.Look, "project"}, []any{again.Name, again.Look, again.Shared})

	gone, err = k.Remove(ctx, logtest.Mia, r.ID)
	require.NoError(t, err)
	k.save(logtest.Mia, "hours", "", "")
	require.ErrorIs(t, back(logtest.Mia, gone.Undo.ID), undo.ErrChanged, "another has its name")

	o := k.save(logtest.Olu, "Harbor", "project", logtest.Harbor)
	gone, err = k.Remove(ctx, logtest.Admin, o.ID)
	require.NoError(t, err)
	require.NoError(t, k.w.Projects.Delete(ctx, logtest.Olu, logtest.Harbor))
	was := logtest.Admin
	was.Admin = false
	require.ErrorIs(t, back(was, gone.Undo.ID), undo.ErrNotAllowed, "an administrator no more")
	require.NoError(t, back(logtest.Admin, gone.Undo.ID))
	list, err := k.List(ctx, logtest.Olu)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "", list[0].Shared)
}

// TestAChangeLeavesWhatItDoesNotNameRealDB: a report its owner takes back on one
// page while another sends a new name for it is not shared again by that.
func TestAChangeLeavesWhatItDoesNotNameRealDB(t *testing.T) {
	k := keep(t)
	r := k.save(logtest.Mia, "Hours", "everyone", "")
	k.w.Logs.Names = func(context.Context, []string) (map[string]string, error) { // read before the change is written
		_, err := k.w.DB.ExecContext(ctx, `UPDATE project_reports SET shared = ''`)
		return nil, err
	}
	renamed := "My hours"
	_, err := k.Change(ctx, logtest.Mia, r.ID, savedreport.Input{Name: &renamed})
	require.NoError(t, err)
	assert.Equal(t, []string{renamed}, k.names(logtest.Mia))
	assert.Empty(t, k.names(logtest.Dana))
}

// TestAReportWhoseStoreIsAwayRealDB: a statement that fails is an error, and no
// change that is half made.
func TestAReportWhoseStoreIsAwayRealDB(t *testing.T) {
	k := keep(t)
	r := k.save(logtest.Mia, "Hours", "everyone", "")
	state := func() string {
		var is string
		require.NoError(t, k.w.DB.QueryRowContext(ctx, `SELECT (SELECT jsonb_agg(r) FROM project_reports r)::text || (SELECT count(*) FROM undo_steps)`).Scan(&is))
		return is
	}
	name := "Other"
	k.w.Stops.EachStatement(t, state, func() error { _, err := k.Create(ctx, logtest.Mia, input("New", hours, "", "")); return err })
	k.w.Stops.EachStatement(t, state, func() error { _, err := k.Change(ctx, logtest.Mia, r.ID, savedreport.Input{Name: &name}); return err })
	k.w.Stops.EachStatement(t, state, func() error { _, err := k.Remove(ctx, logtest.Mia, r.ID); return err })
}
