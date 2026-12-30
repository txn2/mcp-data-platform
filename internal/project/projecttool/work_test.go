package projecttool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

// openProjects is the projects a reader of the work commands opens.
type openProjects []project.Summary

func (o openProjects) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return o, nil
}

// countedProjects counts how often the caller's projects are read, and fails
// the reading when err is set.
type countedProjects struct {
	reads int
	err   error
}

func (c *countedProjects) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	c.reads++
	return nil, c.err
}

// TestABatchReadsTheProjectsOnce: every entry is checked against the projects
// read when the call began, and a reading that fails is each entry's reason.
func TestABatchReadsTheProjectsOnce(t *testing.T) {
	entries := []map[string]any{{"ref": "WEB-1", "title": "a"}, {"ref": "WEB-2", "title": "b"}, {"ref": "WEB-3", "title": "c"}}
	for _, command := range []string{CmdWorkCreate, CmdWorkUpdate} {
		for _, failure := range []error{nil, errors.New("db down")} {
			tool, _ := workTool(t)
			open := &countedProjects{err: failure}
			tool.Work.Projects = open
			text, isErr := callWork(t, tool, map[string]any{"command": command, "project": "prj_1", "work_items": entries})
			require.False(t, isErr, text)
			var out struct {
				Results []batchResult `json:"results"`
			}
			require.NoError(t, json.Unmarshal([]byte(text), &out))
			require.Len(t, out.Results, 3)
			for i, r := range out.Results {
				assert.Equal(t, i, r.Index)
				assert.NotEmpty(t, r.Error)
			}
			assert.Equal(t, 1, open.reads, command)
		}
	}
}

func workTool(t *testing.T, open ...project.Summary) (*Tool, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	tool, _ := newTool(t)
	tool.PortalBase = "https://portal.example.com"
	tool.Work = &workitem.Service{DB: db, Projects: openProjects(open), Now: func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }}
	tool.Archive = &workarchive.Service{DB: db, Work: tool.Work}
	return tool, mock
}

func callWork(t *testing.T, tool *Tool, args map[string]any) (string, bool) {
	t.Helper()
	cs := client(t, tool, project.Actor{Email: "dana@example.com"})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: ToolName, Arguments: args})
	require.NoError(t, err)
	text, _ := res.Content[0].(*mcp.TextContent)
	return text.Text, res.IsError
}

// TestWorkCommandsAnswerAHiddenProjectAsMissing: to someone on no team every
// work command answers as for a project or reference that does not exist, and
// lists and counts are empty, with no statement run.
func TestWorkCommandsAnswerAHiddenProjectAsMissing(t *testing.T) {
	tool, mock := workTool(t)
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"command": CmdEpics}, `{"epics":[]}`},
		{map[string]any{"command": CmdWorkList, "project": "prj_1"}, `no project "prj_1" that you are on the team of`},
		{map[string]any{"command": CmdWorkList}, `"total":0,"work_items":[]`},
		{map[string]any{"command": CmdWorkCounts}, `"rows":[]`},
		{map[string]any{"command": CmdWorkGet, "ref": "WEB-1"}, `no epic or work item "WEB-1" in a project you are on the team of`},
		{map[string]any{"command": CmdWorkUpdate, "ref": "WEB-1", "state": "blocked", "blocked_reason": "waiting"}, `no epic or work item "WEB-1"`},
		{map[string]any{"command": CmdArchive, "ref": "WEB-1"}, `no epic or work item "WEB-1"`},
		{map[string]any{"command": CmdRestore, "ref": "WEB-1"}, `no epic or work item "WEB-1"`},
		{map[string]any{"command": CmdWorkList, "project": "prj_1", "archived": true}, `no project "prj_1"`},
		{map[string]any{"command": CmdEpicUpdate, "ref": "WEB-1", "epic_status": "closed"}, `no epic or work item "WEB-1"`},
		{map[string]any{"command": CmdWorkCreate, "project": "prj_1", "title": "t"}, `no project "prj_1" that you are on the team of`},
		{map[string]any{"command": CmdEpicCreate, "project": "prj_1", "title": "t"}, `no project "prj_1"`},
		{map[string]any{"command": CmdStanding, "project": "prj_1"}, `no project "prj_1"`},
		{map[string]any{"command": CmdSetKey, "project": "prj_1", "key": "WEB"}, `no project "prj_1"`},
		{map[string]any{"command": CmdMyWork}, `"count":0`},
	} {
		text, _ := callWork(t, tool, tc.args)
		assert.Contains(t, text, tc.want, tc.args["command"])
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestWorkItemsInEveryForm: work_items as a list and as a string of JSON, each
// entry answered with its own result or reason.
func TestWorkItemsInEveryForm(t *testing.T) {
	tool, _ := workTool(t)
	entries := []map[string]any{{"ref": "WEB-1", "state": "blocked", "blocked_reason": "waiting", "title": "Renamed", "epic": "WEB-3"}, {"ref": "WEB-2", "assignee": ""}}
	asString, err := json.Marshal(entries)
	require.NoError(t, err)
	for _, form := range []any{entries, string(asString)} {
		text, isErr := callWork(t, tool, map[string]any{"command": CmdWorkUpdate, "work_items": form})
		require.False(t, isErr, text)
		var out struct {
			Results []batchResult `json:"results"`
		}
		require.NoError(t, json.Unmarshal([]byte(text), &out))
		require.Len(t, out.Results, 2)
		assert.Contains(t, out.Results[1].Error, `"WEB-2"`)
	}
	text, isErr := callWork(t, tool, map[string]any{"command": CmdWorkCreate, "work_items": "not json"})
	assert.True(t, isErr, text)
	many := make([]map[string]any, maxWorkBatch+1)
	for i := range many {
		many[i] = map[string]any{"title": "t"}
	}
	text, _ = callWork(t, tool, map[string]any{"command": CmdWorkCreate, "project": "p", "work_items": many})
	assert.Contains(t, text, "greater than 50", "the schema bounds a list")
	tooMany, err := json.Marshal(many)
	require.NoError(t, err)
	text, _ = callWork(t, tool, map[string]any{"command": CmdWorkCreate, "project": "p", "work_items": string(tooMany)})
	assert.Contains(t, text, "at most 50", "the tool bounds the list sent as a string")

	var b workBatch
	require.NoError(t, json.Unmarshal([]byte(`""`), &b))
	assert.Empty(t, b)
}

// TestWorkCreateAnswersWithItsAddress: a created item answers with its
// reference and the address a person opens it at.
func TestWorkCreateAnswersWithItsAddress(t *testing.T) {
	tool, mock := workTool(t, project.Summary{ID: "prj_1", Name: "Acme website", Role: project.RoleMember})
	tool.Work.NewID = func() string { return "kp_n" }
	epicCols := []string{
		"page_id", "project_id", "name", "work_key", "number", "title", "body", "version", "perpetual", "sub", "status", "owner", "due",
		"created_by", "created_at", "updated_at", "total", "open", "closed", "lately", "late", "blocked",
	}
	at := time.Now()
	mock.ExpectQuery("pg.title").WillReturnRows(sqlmock.NewRows(epicCols).AddRow("kp_e", "prj_1", "Acme website", "WEB", 1, "Ongoing work", "", 1, true, "", "ato_epic_active", "", "", "d", at, at, 0, 0, 0, 0, 0, 0))
	mock.ExpectBegin()
	mock.ExpectExec("FOR UPDATE").WithArgs(`{"kp_e"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COALESCE").WithArgs("kp_e").WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("ato_epic_active"))
	mock.ExpectQuery("UPDATE projects SET work_next").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(2))
	for range 5 {
		mock.ExpectExec("INSERT").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec("INSERT INTO project_events").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	itemCols := []string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "due", "reason", "blocked_by", "outcome", "rank", "archived_at", "archived_by",
	}
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(sqlmock.NewRows(itemCols).AddRow("kp_n", "prj_1", "Acme website", "WEB", 2, "kp_e", 1, "Ongoing work",
		"Write the copy", "", 1, "dana@example.com", at, at, "ato_work_backlog", at, "", "", "", "", "", 3.0, nil, ""))
	text, isErr := callWork(t, tool, map[string]any{"command": CmdWorkCreate, "project": "prj_1", "title": "Write the copy"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"reference":"WEB-2"`)
	assert.Contains(t, text, `"portal_url":"https://portal.example.com/portal/projects/prj_1/work/WEB-2"`)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestWorkSchemaAndMessages(t *testing.T) {
	props := object(schema()["properties"])
	for _, k := range []string{"ref", "epic", "state", "work_items", "states", "key", "epic_status", "due"} {
		assert.Contains(t, props, k)
	}
	for _, c := range workCommands {
		assert.Contains(t, Commands, c)
	}
	assert.Contains(t, description, "WEB-42")
	assert.Equal(t, "no", Message(&workitem.RefusedError{Msg: "no"}, ""))
	assert.True(t, strings.HasPrefix(Message(&workitem.AmbiguousError{Ref: "WEB-1"}, ""), `"WEB-1" is in more than one`))
	assert.Equal(t, "b", firstOf("", "b"))
	assert.Equal(t, "a", firstOf("a", "b"))
	c := epicChange(Input{Title: "New", EpicStatus: new("closed")})
	assert.Equal(t, "New", *c.Title)
	assert.Equal(t, "closed", *c.Status)
	tool, _ := newTool(t)
	_, ok := tool.handlers()[CmdWorkGet]
	assert.False(t, ok, "with no work service the work commands are not served")
}

// TestWorkUpdateRefusesAStaleChange (#3259): work_update sends base_version,
// the call's own or each entry's, and a change made since is refused with
// who made it and what; epic_create makes an ongoing epic, never dated.
func TestWorkUpdateRefusesAStaleChange(t *testing.T) {
	member := project.Summary{ID: "prj_1", Name: "Acme website", Role: project.RoleMember}
	tool, mock := workTool(t, member)
	itemCols := []string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "due", "reason", "blocked_by", "outcome", "rank", "archived_at", "archived_by",
	}
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	stale := func(base int) {
		mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(sqlmock.NewRows([]string{"page_id", "kind", "project_id", "name", "work_key", "number", "title"}).
			AddRow("kp_a", "work_item", "prj_1", "Acme website", "WEB", 4, "A"))
		mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(sqlmock.NewRows(itemCols).AddRow("kp_a", "prj_1", "Acme website", "WEB", 4, "kp_e", 1, "Ongoing work",
			"A", "", 2, "dana@example.com", at, at, "ato_work_todo", at, "", "", "", "", "", 1.0, nil, ""))
		mock.ExpectQuery("SELECT COALESCE\\(MAX\\(rank\\)").WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow(3.0))
		mock.ExpectBegin()
		mock.ExpectQuery("UPDATE project_work SET version").WithArgs("kp_a", base, "dana@example.com", "work_state", "blocked").WillReturnRows(sqlmock.NewRows([]string{"v"}))
		mock.ExpectQuery(`SELECT w\.changed_by`).WillReturnRows(sqlmock.NewRows([]string{"b", "a", "t", "at", "archived"}).AddRow("sam@example.com", "work_assigned", "sam@example.com", time.Now(), false))
		mock.ExpectRollback()
	}
	const want = "The item has changed since you opened the board: sam@example.com assigned it to sam@example.com."
	stale(1)
	text, isErr := callWork(t, tool, map[string]any{"command": CmdWorkUpdate, "ref": "WEB-4", "state": "blocked", "blocked_reason": "waiting", "base_version": 1})
	assert.True(t, isErr)
	assert.Contains(t, text, want)

	stale(1)
	text, isErr = callWork(t, tool, map[string]any{"command": CmdWorkUpdate, "work_items": []any{map[string]any{"ref": "WEB-4", "state": "blocked", "blocked_reason": "waiting", "base_version": 1}}})
	assert.False(t, isErr, text)
	assert.Contains(t, text, want, "each entry carries its own base_version")

	text, isErr = callWork(t, tool, map[string]any{"command": CmdEpicCreate, "project": "prj_1", "title": "Support", "ongoing": true, "due": "2027-01-01"})
	assert.True(t, isErr)
	assert.Contains(t, text, "an ongoing epic has no due date")
	require.NoError(t, mock.ExpectationsWereMet())

	props := object(schema()["properties"])
	for _, k := range []string{"rank", "before", "after", "ongoing", "base_version"} {
		assert.Contains(t, props, k)
	}
	entry := object(object(object(props["work_items"])["items"])["properties"])
	assert.Contains(t, entry, "base_version", "a batch entry names its own version")
}

// object is v as a JSON object, nil when it is not one.
func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// TestArchiveCommands (#3575): work_archive names one item or a list in either
// form and answers each; a Member's agent is refused, and work_list with
// archived answers a page of archived items with their number.
func TestArchiveCommands(t *testing.T) {
	itemCols := []string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "due", "reason", "blocked_by", "outcome", "rank", "archived_at", "archived_by",
	}
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	item := func(state string, archivedAt any) *sqlmock.Rows {
		return sqlmock.NewRows(itemCols).AddRow("kp_a", "prj_1", "Acme website", "WEB", 4, "kp_e", 1, "Ongoing work",
			"A", "", 2, "dana@example.com", at, at, "ato_work_"+state, at, "", "", "", "", "", 1.0, archivedAt, "")
	}
	located := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"page_id", "kind", "project_id", "name", "work_key", "number", "title"}).
			AddRow("kp_a", "work_item", "prj_1", "Acme website", "WEB", 4, "A")
	}
	tool, mock := workTool(t, project.Summary{ID: "prj_1", Name: "Acme website", Role: project.RoleLead})
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(located())
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(item("closed", nil))
	mock.ExpectBegin()
	mock.ExpectExec("FOR UPDATE").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SET archived_at = NOW").WillReturnRows(sqlmock.NewRows([]string{"id", "project", "version"}).AddRow("kp_a", "prj_1", 3))
	mock.ExpectExec("INSERT INTO project_events").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(item("closed", at))
	text, isErr := callWork(t, tool, map[string]any{"command": CmdArchive, "ref": "WEB-4"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"archived_at":"2026-12-20T00:00:00Z"`)
	assert.Contains(t, text, `"portal_url":"https://portal.example.com/portal/projects/prj_1/work/WEB-4"`)

	list := []map[string]any{{"ref": "WEB-4"}}
	asString, err := json.Marshal(list)
	require.NoError(t, err)
	for _, form := range []any{list, string(asString)} {
		mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(located())
		mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(item("todo", nil))
		text, isErr = callWork(t, tool, map[string]any{"command": CmdArchive, "work_items": form})
		require.False(t, isErr, text)
		assert.Contains(t, text, "WEB-4 is in To Do")
	}
	text, isErr = callWork(t, tool, map[string]any{"command": CmdRestore})
	assert.True(t, isErr, text)

	mock.ExpectQuery("w.archived_at IS NOT NULL").WillReturnRows(item("closed", at))
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(51))
	text, isErr = callWork(t, tool, map[string]any{"command": CmdWorkList, "project": "prj_1", "archived": true, "offset": 50})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"total":51`)
	assert.Contains(t, text, `"offset":50`)
	require.NoError(t, mock.ExpectationsWereMet())

	tool, mock = workTool(t, project.Summary{ID: "prj_1", Name: "Acme website", Role: project.RoleMember})
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(located())
	text, isErr = callWork(t, tool, map[string]any{"command": CmdArchive, "ref": "WEB-4"})
	assert.True(t, isErr)
	assert.Contains(t, text, "needs Lead on project Acme website")
	require.NoError(t, mock.ExpectationsWereMet())
}
