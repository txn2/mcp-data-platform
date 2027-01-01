package workitem

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

var errDB = errors.New("db down")

// now is the fixed moment every test reads.
var now = time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)

// The statements, as the mock matches them.
const (
	qItems     = `SELECT w\.page_id, w\.project_id, pr\.name, pr\.work_key, w\.number, COALESCE\(w\.epic_id`
	qEpics     = `SELECT w\.page_id, w\.project_id, pr\.name, pr\.work_key, w\.number, pg\.title`
	qLocate    = `SELECT w\.page_id, w\.kind`
	qRisk      = `SELECT i\.epic_id`
	qKey       = `SELECT work_key FROM projects`
	qNext      = `UPDATE projects SET work_next`
	qEvent     = `INSERT INTO project_events`
	qValue     = `INSERT INTO item_attribute_values`
	qCount     = `SELECT COUNT\(\*\),`
	qHistory   = `SELECT e.action, e.actor, e.by_agent`
	qBump      = `UPDATE project_work SET version = version \+ 1`
	qStale     = `SELECT w\.changed_by, w\.changed_action, w\.changed_to`
	qEnd       = `SELECT COALESCE\(MAX\(rank\), 0\) \+ 1`
	qCounted   = `SELECT COUNT\(\*\)\s+FROM project_work w`
	qLockEpic  = `SELECT page_id FROM project_work WHERE page_id = ANY\(\$1\) ORDER BY page_id FOR UPDATE`
	qEpicOpen  = `SELECT COUNT\(\*\) FROM project_work i`
	qEpicState = `SELECT COALESCE\(\(SELECT text_value FROM item_attribute_values`
)

// arr is a text array as a statement is given it.
func arr(texts ...string) string { return `{"` + strings.Join(texts, `","`) + `"}` }

// lockedEpic expects an epic's row locked and its status read under the lock.
func lockedEpic(mock sqlmock.Sqlmock, epicID, statusID string) {
	mock.ExpectExec(qLockEpic).WithArgs(arr(epicID)).WillReturnResult(ok())
	mock.ExpectQuery(qEpicState).WithArgs(epicID).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(statusID))
}

// fakes is the fake projects s reads.
func fakes(s *Service) *fakeProjects {
	f, _ := s.Projects.(*fakeProjects)
	return f
}

// fakeProjects is the projects a reader opens, with their role on each.
type fakeProjects struct {
	list []project.Summary
	err  error
}

func (f *fakeProjects) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return f.list, f.err
}

func summary(id, name, role string) project.Summary {
	return project.Summary{ID: id, Name: name, Status: project.StatusActive, Role: role}
}

// fakeScanner finds a credential in any field holding "ghp_".
type fakeScanner struct{}

func (fakeScanner) Scan(_ context.Context, fields []secretscan.Field) ([]secretscan.Finding, error) {
	for _, f := range fields {
		if strings.Contains(f.Value, "ghp_") {
			return []secretscan.Finding{{Field: f.Name, Kind: secretscan.KindToken}}, nil
		}
	}
	return nil, nil
}

var dana = project.Actor{Email: "dana@example.com"}

// mocked is a service over a mock database for a reader with these projects.
func mocked(t *testing.T, list ...project.Summary) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := &Service{
		DB: db, Projects: &fakeProjects{list: list}, Secrets: fakeScanner{},
		Team: func(_ context.Context, _, email string) bool { return email == "sam@example.com" },
		Now:  func() time.Time { return now },
	}
	s.NewID = func() string { return "kp_new" }
	return s, mock
}

var itemCols = []string{
	"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
	"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "start", "due", "reason", "blocked_by", "outcome", "rank", "archived_at", "archived_by",
}

// row is one work item row.
type row struct {
	id, project, epic, title, state, assignee, start, due, reason, blockedBy, outcome string
	number                                                                            int
	archived                                                                          bool
}

func itemRows(rows ...row) *sqlmock.Rows {
	r := sqlmock.NewRows(itemCols)
	for _, x := range rows {
		state := ""
		if x.state != "" {
			state = worksql.OptionWork + x.state
		}
		outcome := ""
		if x.outcome != "" {
			outcome = worksql.OptionWork + x.outcome
		}
		epic := x.epic
		if epic == "" {
			epic = "kp_epic"
		}
		var archivedAt any
		archivedBy := ""
		if x.archived {
			archivedAt, archivedBy = now.Add(-time.Minute), "lead@example.com"
		}
		r.AddRow(x.id, x.project, "Acme website", "WEB", x.number, epic, 1, "Ongoing work", x.title, "the text", 2,
			"dana@example.com", now.Add(-48*time.Hour), now, state, now.Add(-time.Hour), x.assignee, x.start, x.due, x.reason, x.blockedBy, outcome, float64(x.number), archivedAt, archivedBy)
	}
	return r
}

var epicCols = []string{
	"page_id", "project_id", "name", "work_key", "number", "title", "body", "version", "perpetual", "sub", "status", "owner", "start", "due",
	"created_by", "created_at", "updated_at", "total", "open", "closed", "lately", "late", "blocked",
}

// epicRow is one epic row.
type epicRow struct {
	id, project, title, status, start, due, sub string
	number, open                                int
	perpetual                                   bool
}

func epicRows(rows ...epicRow) *sqlmock.Rows {
	r := sqlmock.NewRows(epicCols)
	for _, x := range rows {
		status := ""
		if x.status != "" {
			status = worksql.OptionEpic + x.status
		}
		r.AddRow(x.id, x.project, "Acme website", "WEB", x.number, x.title, "", 1, x.perpetual, x.sub, status, "dana@example.com", x.start, x.due,
			"dana@example.com", now, now, x.open+1, x.open, 1, 1, 0, 0)
	}
	return r
}

var ongoingEpic = epicRow{id: "kp_epic", project: "prj_1", title: OngoingTitle, status: EpicActive, number: 1, perpetual: true}

func locateRows(rows ...[3]string) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{"page_id", "kind", "project_id", "name", "work_key", "number", "title"})
	for i, x := range rows {
		r.AddRow(x[0], x[1], x[2], "Acme website", "WEB", i+1, "A title")
	}
	return r
}

func history(rows ...[3]string) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{"action", "actor", "agent", "from", "to", "at", "entry", "before", "after"})
	for _, x := range rows {
		r.AddRow(x[0], "dana@example.com", true, x[1], x[2], now, "", nil, nil)
	}
	return r
}

// bumped is the version a change raises.
func bumped() *sqlmock.Rows { return sqlmock.NewRows([]string{"v"}).AddRow(3) }

func counted(n int) *sqlmock.Rows { return sqlmock.NewRows([]string{"n"}).AddRow(n) }

func ok() driver.Result { return sqlmock.NewResult(0, 1) }
