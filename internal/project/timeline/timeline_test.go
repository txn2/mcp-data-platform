package timeline

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

const lead = "lena@example.com"

var (
	errDB = errors.New("the database is away")
	noon  = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
)

// onProject is a project linked to a site and an automation.
type onProject struct{ project.Repo }

func (onProject) Get(_ context.Context, id string) (*project.Project, error) {
	if id != "prj_a" {
		return nil, project.ErrNotFound
	}
	return &project.Project{ID: id, Name: "Acme website", CreatedAt: noon.AddDate(0, 0, -3), CreatedBy: lead}, nil
}

func (onProject) Chain(_ context.Context, id string) ([]string, error) { return []string{id}, nil }

func (onProject) Members(context.Context, []string) (map[string][]project.Member, error) {
	return map[string][]project.Member{"prj_a": {{ProjectID: "prj_a", Email: lead, Role: project.RoleLead}}}, nil
}

func (r onProject) Visible(ctx context.Context, _ string, _ []string) ([]project.Project, error) {
	p, err := r.Get(ctx, "prj_a")
	return []project.Project{*p}, err
}

func (onProject) Links(context.Context, []string) ([]project.Link, error) {
	return []project.Link{
		{ProjectID: "prj_a", Kind: project.KindSite, ItemID: "acme-preview", LinkedAt: noon},
		{ProjectID: "prj_a", Kind: project.KindAutomation, ItemID: "auto", LinkedAt: noon},
	}, nil
}

// everyItem opens every item but the one named private.
type everyItem struct{ err error }

func (o everyItem) Resolve(_ context.Context, _ project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if id != "private" {
			out[id] = project.Item{Kind: kind, ID: id, Name: id, Path: "/portal/" + kind + "s/" + id}
		}
	}
	return out, o.err
}

func (o everyItem) Histories(_ context.Context, _ project.Actor, _ string, ids []string) (map[string]Reach, error) {
	out := map[string]Reach{}
	for _, id := range ids {
		out[id] = Reach{Key: id, Whole: true}
	}
	return out, o.err
}

func mocked(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &Service{Projects: &project.Service{Repo: onProject{}, Items: everyItem{}}, Histories: everyItem{}, DB: db, RunsKeptDays: 90, Why: func(_ bool, _, cause, _ string) string { return "because of " + cause }}, mock
}

var columns = strings.Split(strings.ReplaceAll(change.Columns, " ", ""), ",")

// reading expects a statement in a transaction of its own, not compiled.
func reading(mock sqlmock.Sqlmock, stmt string) *sqlmock.ExpectedQuery {
	mock.ExpectBegin()
	mock.ExpectExec("SET LOCAL jit = off").WillReturnResult(sqlmock.NewResult(0, 0))
	q := mock.ExpectQuery(stmt)
	mock.ExpectCommit()
	return q
}

func pastRows() *sqlmock.Rows { return sqlmock.NewRows([]string{"kind", "id"}).AddRow("asset", "logo") }

func TestListPages(t *testing.T) {
	s, mock := mocked(t)
	reading(mock, "FROM project_events e").WillReturnRows(pastRows())
	reading(mock, "WITH RECURSIVE").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("p2", noon, "project", "unlinked", lead, false, "prj_a", "logo", "asset", 0, 0, "", "", "", "", "").
		AddRow("sd1", noon.Add(-time.Hour), "site", "published", lead, true, "prj_a", "acme-preview", "publish", 3, 2, "", "dev", "A note", "", "").
		AddRow("p1", noon.Add(-2*time.Hour), "project", "created", lead, false, "prj_a", "", "", 0, 0, "", "", "", "", ""))
	page, err := s.List(context.Background(), project.Actor{Email: lead}, Query{Project: "prj_a", Limit: 2, From: noon.AddDate(0, 0, -9), To: noon.AddDate(0, 0, 1)})
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	assert.Equal(t, 90, page.RunsKeptDays)
	assert.Equal(t, "Unlinked logo", page.Entries[0].Summary)
	e := page.Entries[1]
	assert.Equal(t, "agent for "+lead, e.Who)
	assert.Equal(t, "A note", e.Note)
	assert.True(t, e.BeforeLink)

	after, err := readCursor(page.NextCursor)
	require.NoError(t, err)
	assert.Equal(t, place{At: noon.Add(-time.Hour).UnixMicro(), Key: "sd1"}, after)

	reading(mock, "WITH RECURSIVE").WillReturnRows(sqlmock.NewRows(columns))
	page, err = s.List(context.Background(), project.Actor{Email: lead}, Query{Project: "prj_a", Kinds: []string{"site"}, Cursor: page.NextCursor, Actor: lead, Actions: []string{"published"}})
	require.NoError(t, err)
	assert.Empty(t, page.NextCursor)
	assert.NotNil(t, page.Entries)
	require.NoError(t, mock.ExpectationsWereMet())

	// Nothing a caller asks for can happen: nothing is read.
	page, err = s.List(context.Background(), project.Actor{Email: lead}, Query{Project: "prj_a", Kinds: []string{"site"}, Actions: []string{"ran"}})
	require.NoError(t, err)
	assert.Empty(t, page.Entries)
}

func TestRefused(t *testing.T) {
	s, _ := mocked(t)
	for name, q := range map[string]Query{
		"kinds":   {Kinds: []string{"secrets"}},
		"actions": {Actions: []string{"deleted"}},
		"from is": {From: noon, To: noon},
		"cursor":  {Cursor: "???"},
	} {
		q.Project = "prj_a"
		_, err := s.List(context.Background(), project.Actor{Email: lead}, q)
		var refused *project.RefusedError
		require.ErrorAs(t, err, &refused, name)
		assert.Contains(t, refused.Msg, name)
	}
	bad := Query{Project: "prj_a", Kinds: []string{"nothing"}}
	ctx, who := context.Background(), project.Actor{Email: lead}
	_, err := s.Draw(ctx, who, bad)
	require.Error(t, err)
	_, err = s.Runs(ctx, who, Query{Project: "prj_a"}, "auto")
	require.ErrorContains(t, err, "from and to are required")
	_, err = s.Runs(ctx, who, Query{Project: "prj_a", From: noon, To: noon}, "auto")
	require.ErrorContains(t, err, "from is before to")

	elsewhere := Query{Project: "prj_x", From: noon, To: noon.Add(time.Hour)}
	for name, read := range map[string]func() error{
		"list":    func() error { _, err := s.List(ctx, who, elsewhere); return err },
		"draw":    func() error { _, err := s.Draw(ctx, who, elsewhere); return err },
		"runs":    func() error { _, err := s.Runs(ctx, who, elsewhere, "auto"); return err },
		"choices": func() error { _, err := s.Choices(ctx, who, elsewhere); return err },
	} {
		require.ErrorIs(t, read(), project.ErrNotFound, name)
	}
	_, err = s.Runs(ctx, who, Query{Project: "prj_a", From: noon, To: noon.Add(time.Hour)}, "another")
	require.ErrorIs(t, err, project.ErrNotFound)
}

func TestDraw(t *testing.T) {
	s, mock := mocked(t)
	who, start := project.Actor{Email: lead}, noon.AddDate(0, 0, -2)
	reading(mock, "FROM project_events e").WillReturnRows(pastRows())
	reading(mock, "SELECT min").WillReturnRows(sqlmock.NewRows([]string{"at"}).AddRow(start))
	reading(mock, "GROUP BY kind").WillReturnRows(sqlmock.NewRows([]string{"kind", "from", "to", "n", "back"}).
		AddRow("site", start, start, 1, 0).AddRow("site", noon, noon, 3, 1).AddRow("project", noon, noon, 1, 0))
	reading(mock, "GROUP BY 1").WillReturnRows(sqlmock.NewRows([]string{"from", "to", "n", "failed"}).AddRow(start, noon, 24, 1))
	reading(mock, "status = 'failed'").WillReturnRows(sqlmock.NewRows([]string{"at"}).AddRow(noon))
	m, err := s.Draw(context.Background(), who, Query{Project: "prj_a"})
	require.NoError(t, err)
	assert.Equal(t, start, m.From)
	assert.WithinDuration(t, time.Now(), m.To, time.Minute)
	assert.Equal(t, []Lane{
		{Kind: "project", Marks: []Mark{{From: noon, To: noon, Count: 1}}},
		{Kind: "site", Marks: []Mark{{From: start, To: start, Count: 1}, {From: noon, To: noon, Count: 3, RolledBack: 1}}},
	}, m.Lanes)
	assert.Equal(t, []DayRuns{{From: start, To: noon, Runs: 24, Failed: 1}}, m.Days)
	assert.Equal(t, []time.Time{noon}, m.Failures)

	// A range with nothing in it starts where the project does.
	to := noon.AddDate(1, 0, 0)
	reading(mock, "SELECT min").WillReturnRows(sqlmock.NewRows([]string{"at"}).AddRow(to))
	m, err = s.Draw(context.Background(), who, Query{Project: "prj_a", Kinds: []string{"site"}, Actions: []string{"ran"}, To: to})
	require.NoError(t, err)
	assert.Equal(t, noon.AddDate(0, 0, -3), m.From)
	assert.Empty(t, m.Lanes)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunsAndChoices(t *testing.T) {
	s, mock := mocked(t)
	who, q := project.Actor{Email: lead}, Query{Project: "prj_a", From: noon, To: noon.AddDate(0, 0, 1)}
	reading(mock, "FROM script_runs").WithArgs("auto", q.From, q.To, maxRuns, false).
		WillReturnRows(sqlmock.NewRows([]string{"id", "at", "status", "trigger", "by", "cause", "error", "n"}).AddRow("run 1", noon, "failed", "tool", lead, "upstream", "secret text", 600))
	runs, err := s.Runs(context.Background(), who, q, "auto")
	require.NoError(t, err)
	assert.Equal(t, &Runs{Total: 600, Runs: []Run{{ID: "run 1", At: noon, Status: "failed", Path: "/portal/automations/auto/runs/run%201", Started: "tool", By: lead, Why: "because of upstream"}}}, runs)

	reading(mock, "FROM project_events e").WillReturnRows(pastRows())
	reading(mock, "SELECT DISTINCT").WillReturnRows(sqlmock.NewRows([]string{"kind", "action", "actor"}).
		AddRow("site", "published", lead).AddRow("project", "created", lead).AddRow("automation", "ran", ""))
	choices, err := s.Choices(context.Background(), who, q)
	require.NoError(t, err)
	assert.Equal(t, &Choices{Kinds: []string{"project", "site", "automation"}, Actions: []string{"created", "published", "ran"}, People: []string{lead}}, choices)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, []string{}, sorted(nil))
}

// A read that fails answers the failure, whichever statement it was.
func TestFailures(t *testing.T) {
	ctx, who := context.Background(), project.Actor{Email: lead}
	site := Query{Project: "prj_a", Kinds: []string{"site", "automation"}, From: noon, To: noon.AddDate(0, 0, 1)}
	open := site
	open.From = time.Time{}
	reads := map[string]func(*Service) error{
		"list":    func(s *Service) error { _, err := s.List(ctx, who, site); return err },
		"past":    func(s *Service) error { _, err := s.List(ctx, who, Query{Project: "prj_a"}); return err },
		"first":   func(s *Service) error { _, err := s.Draw(ctx, who, open); return err },
		"lanes":   func(s *Service) error { _, err := s.Draw(ctx, who, site); return err },
		"runs":    func(s *Service) error { _, err := s.Runs(ctx, who, site, "auto"); return err },
		"choices": func(s *Service) error { _, err := s.Choices(ctx, who, site); return err },
	}
	for name, read := range reads {
		s, mock := mocked(t)
		reading(mock, ".*").WillReturnError(errDB)
		require.ErrorIs(t, read(s), errDB, name)
		s.Projects.Items = everyItem{err: errDB}
		require.ErrorIs(t, read(s), errDB, name)
	}
	for _, good := range []int{1, 2} {
		s, mock := mocked(t)
		reading(mock, "GROUP BY kind").WillReturnRows(sqlmock.NewRows([]string{"kind", "from", "to", "n", "back"}))
		if good == 2 {
			reading(mock, "GROUP BY 1").WillReturnRows(sqlmock.NewRows([]string{"from", "to", "n", "failed"}))
		}
		reading(mock, ".*").WillReturnError(errDB)
		_, err := s.Draw(ctx, who, site)
		require.ErrorIs(t, err, errDB)
	}
	s, mock := mocked(t)
	reading(mock, ".*").WillReturnRows(sqlmock.NewRows([]string{"one"}).AddRow("column"))
	_, err := s.List(ctx, who, site)
	require.ErrorContains(t, err, "read timeline: row")
	s, mock = mocked(t)
	reading(mock, ".*").WillReturnRows(sqlmock.NewRows([]string{"one"}).AddRow("column").RowError(0, sql.ErrConnDone))
	_, err = s.List(ctx, who, site)
	require.ErrorIs(t, err, sql.ErrConnDone)
}

// TestWords: an entry says what happened, names an item only where the reader
// opens it, and opens where it happened.
func TestWords(t *testing.T) {
	v := &view{
		Reading:  &project.Reading{Opens: map[string]string{"prj_b": "Acme booking app"}},
		projects: map[string]string{"prj_a": "Acme website"}, zone: time.UTC,
		names: map[string]project.Item{
			"site/w": {Name: "acme", Path: "/portal/sites/acme"}, "application/b": {Name: "booking", Path: "/portal/applications/booking"},
			"asset/l": {Name: "Logo options", Path: "/portal/assets/l"}, "prompt/p": {Name: "weekly", Path: "/portal/prompts/weekly"},
			"automation/n": {Name: "nightly", Path: "/portal/automations/n"}, "collection/c": {Name: "Launch", Path: "/portal/collections/c"},
		},
	}
	const team, details = "/portal/projects/prj_a/team", "/portal/projects/prj_a/details"
	for _, tc := range []struct {
		r          row
		says, path string
		link       string
	}{
		{row{action: projectevent.Created}, "Created Acme website", details, "Details"},
		{row{action: projectevent.Renamed, from: "Acme", to: "Acme website"}, "Renamed from Acme to Acme website", details, "Details"},
		{row{action: projectevent.Described}, "Changed the description", details, "Details"},
		{row{action: projectevent.Archived}, "Archived the project", details, "Details"},
		{row{action: projectevent.Reopened}, "Restored the project", details, "Details"},
		{row{action: projectevent.GroupAdded, note: "Rates"}, "Added Rates", details, "Details"},
		{row{action: projectevent.GroupRemoved, note: "Rates"}, "Removed Rates", details, "Details"},
		{row{action: projectevent.AttributeSet}, "Changed an attribute that no longer exists", details, "Details"},
		{row{action: projectevent.Moved, item: "prj_b"}, "Parent project changed to Acme booking app", "/portal/projects/prj_b", "project"},
		{row{action: projectevent.Moved, item: "prj_hidden"}, "Parent project changed to another project", "", ""},
		{row{action: projectevent.Moved}, "Removed the parent project", "", ""},
		{row{action: projectevent.Related, item: "prj_b"}, "Related to Acme booking app", "/portal/projects/prj_b", "project"},
		{row{action: projectevent.Unrelated, item: "prj_b"}, "No longer related to Acme booking app", "/portal/projects/prj_b", "project"},
		{row{action: projectevent.MemberAdded, item: "sam@example.com", to: "viewer"}, "sam@example.com added as a Viewer", team, "Team"},
		{row{action: projectevent.MemberAdded, subject: "persona", item: "analyst", to: "member"}, "Everyone in analyst added as a Member", team, "Team"},
		{row{action: projectevent.RoleChanged, item: "sam@example.com", from: "viewer", to: "lead"}, "sam@example.com changed from Viewer to Lead", team, "Team"},
		{row{action: projectevent.MemberGone, item: "sam@example.com"}, "sam@example.com removed from the team", team, "Team"},
		{row{action: projectevent.Linked, subject: "collection", item: "c"}, "Linked Launch", "/portal/collections/c", "collection"},
		{row{action: projectevent.Linked, subject: "secret", item: "login"}, "Linked a secret", "", ""},
		{row{action: projectevent.Unlinked, subject: "asset", item: "hidden"}, "Unlinked an asset", "", ""},
		{row{action: projectevent.Unlinked, subject: "dataset", item: "hidden"}, "Unlinked a table", "", ""},
		{row{action: projectevent.Unlinked, subject: "webhook_source", item: "hidden"}, "Unlinked a webhook source", "", ""},

		{row{kind: "site", item: "w", subject: "publish", to: "dev", n: 3}, "acme published to dev, release 3", "/portal/sites/acme/releases/3", "release"},
		{row{kind: "site", item: "w", subject: "branch", to: "dev", n: 3}, "acme published to dev from a branch, release 3", "/portal/sites/acme/releases/3", "release"},
		{row{kind: "site", item: "w", subject: "promote", to: "prod", n: 3}, "acme promoted to prod, release 3", "/portal/sites/acme/releases/3", "release"},
		{row{kind: "site", item: "w", subject: "rollback", to: "prod", n: 2, m: 3}, "acme prod rolled back from release 3 to release 2", "/portal/sites/acme/releases/2", "release"},
		{row{kind: "site", item: "w", subject: "application", to: "prod", n: 2}, "acme prod moved with its application, release 2", "/portal/sites/acme/releases/2", "release"},
		{row{kind: "site", item: "w", subject: "rename", from: "dev", to: "test"}, "acme environment dev renamed test", "/portal/sites/acme", "site"},
		{row{kind: "site", item: "w", subject: "redirect", from: "https://example.com", to: "dev"}, "acme dev redirected to https://example.com", "/portal/sites/acme", "site"},
		{row{kind: "site", item: "w", subject: "offline", to: "dev"}, "acme dev taken offline", "/portal/sites/acme", "site"},
		{row{kind: "site", item: "w", subject: "online", to: "dev"}, "acme dev back online", "/portal/sites/acme", "site"},
		{row{kind: "application", item: "b", action: change.Released, n: 4}, "booking released, release 4", "/portal/applications/booking", "release"},
		{row{kind: "application", item: "b", action: change.Imported, n: 4}, "booking imported, release 4", "/portal/applications/booking", "release"},
		{row{kind: "application", item: "b", action: change.Promoted, n: 4, to: "prod"}, "booking promoted to prod, release 4", "/portal/applications/booking", "release"},
		{row{kind: "application", item: "b", action: change.RolledBack, n: 3, m: 4, to: "prod"}, "booking prod rolled back from release 4 to release 3", "/portal/applications/booking", "release"},
		{row{kind: "application", item: "b", action: change.RolledBack, n: 5, m: 3}, "booking rolled back to release 3, release 5", "/portal/applications/booking", "release"},
		{row{kind: "prompt", item: "p", action: change.Saved, n: 2}, "weekly saved, version 2", "/portal/prompts/weekly", "version"},
		{row{kind: "prompt", item: "p", action: change.Approved, n: 2}, "weekly approved, version 2", "/portal/prompts/weekly", "version"},
		{row{kind: "asset", item: "l", action: change.Restored, n: 5, m: 2}, "Logo options restored from version 2, version 5", "/portal/assets/l", "version"},
		{row{kind: "asset", item: "l", action: change.Marked, to: "final"}, "Logo options marked final", "/portal/assets/l", "asset"},
		{row{kind: "asset", item: "l", action: change.Marked, from: "final"}, "Logo options no longer marked final", "/portal/assets/l", "asset"},
		{row{kind: "asset", item: "l", action: change.Verified, to: "verified"}, "Logo options verified", "/portal/assets/l", "asset"},
		{row{kind: "asset", item: "l", action: change.Verified}, "Logo options no longer verified", "/portal/assets/l", "asset"},
		{row{kind: "asset", item: "l", action: change.Published, to: "3"}, "Logo options published, version 3", "/portal/assets/l", "asset"},
		{row{kind: "asset", item: "l", action: change.Unpublished, from: "3"}, "Logo options no longer publishes version 3", "/portal/assets/l", "asset"},
		{row{kind: "automation", item: "n", action: change.Ran, n: 24, to: "24", from: "2026-12-18"}, "nightly: 24 runs, all succeeded", "/portal/automations/n", "automation"},
		{row{kind: "automation", item: "n", action: change.Ran, n: 1, to: "1", from: "2026-12-18"}, "nightly: 1 run, succeeded", "/portal/automations/n", "automation"},
		{row{kind: "automation", item: "n", action: change.Ran, n: 2, m: 1, to: "1", from: "2026-12-18"}, "nightly: 2 runs, 1 failed", "/portal/automations/n", "automation"},
		{row{kind: "automation", item: "n", action: change.Ran, n: 2, to: "1", from: "2026-12-18"}, "nightly: 2 runs", "/portal/automations/n", "automation"},
	} {
		if tc.r.kind == "" {
			tc.r.kind = KindProject
		}
		tc.r.project = "prj_a"
		e := v.entry(&tc.r)
		assert.Equal(t, tc.says, e.Summary)
		assert.Equal(t, [2]string{tc.path, tc.link}, [2]string{e.Path, e.Link}, tc.says)
		assert.Contains(t, e.Summary, e.Name)
		assert.Equal(t, "Acme website", e.ProjectName)
	}
	assert.Equal(t, "Schedule, Run in the portal, Run by an agent, Event, Watch", triggerWords("schedule,portal,tool,event,watch"))
	assert.Equal(t, "owner", roleWords("owner"))
}

func TestRangeAndZone(t *testing.T) {
	berlin, err := Zone("Europe/Berlin")
	require.NoError(t, err)
	from, to, err := Range("2026-12-01", "2026-12-19", berlin)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-30T23:00:00Z", from.UTC().Format(time.RFC3339))
	assert.Equal(t, "2026-12-19T23:00:00Z", to.UTC().Format(time.RFC3339), "the last day is in the range")
	from, to, err = Range("", "2026-12-19T10:00:00Z", berlin)
	require.NoError(t, err)
	assert.True(t, from.IsZero())
	assert.Equal(t, "2026-12-19T10:00:00Z", to.Format(time.RFC3339))
	for _, bad := range [][2]string{{"yesterday", ""}, {"", "12/19/2026"}} {
		_, _, err = Range(bad[0], bad[1], berlin)
		require.ErrorContains(t, err, "is a date (2026-12-19)")
	}
	for _, bad := range []string{"Local", "Mars/Olympus"} {
		_, err = Zone(bad)
		require.ErrorContains(t, err, "time zone's name")
	}
	utc, err := Zone("")
	require.NoError(t, err)
	assert.Equal(t, time.UTC, utc)
}
