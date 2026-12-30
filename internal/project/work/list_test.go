package work

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
)

const (
	ofProjects = `FROM project_work w[\s\S]*w\.project_id = ANY`
	ofPages    = `FROM project_work w[\s\S]*w\.page_id = ANY`
)

var (
	errDown = errors.New("db down")
	saved   = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
)

// planning is finder with a database for epics and work items, and a phase
// that pages hold: the work item WEB-2 and the plain page notes.
func planning(t *testing.T) (*Finder, sqlmock.Sqlmock) {
	t.Helper()
	f := finder(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	f.DB = db
	_, err = f.Attributes.SaveGroup(ctx, attributetest.Admin, attribute.Group{Label: "Planning", Kinds: []string{project.KindKnowledgePage}}, true)
	require.NoError(t, err)
	_, err = f.Attributes.SaveConfirmed(ctx, attributetest.Admin, "planning", attribute.Attribute{Label: "Phase", Type: attribute.TypeText}, nil)
	require.NoError(t, err)
	for _, id := range []string{"kp_item", "notes"} {
		p, err := f.Attributes.PlanNew(ctx, attributetest.Admin, project.KindKnowledgePage, id, attribute.Edit{AddGroup: "planning", Attributes: json.RawMessage(`{"planning": {"phase": "Two"}}`)})
		require.NoError(t, err)
		require.NoError(t, p.Write(ctx))
	}
	return f, mock
}

// planRows is the epic of Acme, the work item of Acme booking below it, and an
// item of a project the reader does not open.
func planRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"page_id", "kind", "project_id", "title", "ref", "owner", "due", "at"}).
		AddRow("kp_epic", "epic", "a", "Launch", "WEB-1", "lead@example.com", "2027-01-31", saved).
		AddRow("kp_item", "work_item", "a1", "Calendar", "BOOK-2", "", "", saved).
		AddRow("kp_other", "work_item", "secret-project", "Not theirs", "X-1", "", "", saved)
}

// names is each thing found, with "below" for one found through a sub-project
// alone.
func names(found []Found) []string {
	out := make([]string, 0, len(found))
	for _, f := range found {
		line := f.Kind + " " + f.ID
		if f.Below {
			line += " below"
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func TestEverythingWithAValue(t *testing.T) {
	f, mock := planning(t)
	mock.ExpectQuery(ofProjects).WithArgs(`{"a","a1"}`).WillReturnRows(planRows())
	got, err := f.Everything(ctx, member, terms(t, f, member, code))
	require.NoError(t, err)
	assert.Equal(t, []string{
		"application booking below", "asset alone", "asset logo", "epic kp_epic", "project a", "project a1 below", "site acme-web", "work_item kp_item below",
	}, names(got), "the site is on both projects, so it is not below; the private asset and the work of another project are not told")
	i := slices.IndexFunc(got, func(x Found) bool { return x.ID == "kp_epic" })
	epic := got[i]
	assert.Equal(t, "/portal/projects/a/work/WEB-1", epic.Path)
	assert.Equal(t, map[string]any{"reference": "WEB-1", "owner": "lead@example.com", "due": "2027-01-31", "updated_at": saved}, epic.Facts)
	require.Len(t, epic.Reasons, 1)
	assert.Equal(t, "Billing code ACME-2041, through Acme", epic.Reasons[0].Says())

	got, err = f.Everything(ctx, member, nil)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got, "no filter is not everything")
}

func TestAWorkItemThatHoldsTheValueItself(t *testing.T) {
	f, mock := planning(t)
	phase := `{"planning.phase": "Two"}`
	mock.ExpectQuery(ofPages).WillReturnRows(planRows())
	got, err := f.Everything(ctx, member, terms(t, f, member, phase))
	require.NoError(t, err)
	assert.Equal(t, []string{"knowledge_page notes", "work_item kp_item"}, names(got), "named as a work item, not as the page behind it")
}

func TestEveryFilterHoldsForEverything(t *testing.T) {
	f, mock := planning(t)
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery(ofProjects).WillReturnRows(planRows())
	mock.ExpectQuery(ofPages).WillReturnRows(planRows())
	got, err := f.Everything(ctx, member, terms(t, f, member, `{"client-project.billing-code": "ACME-2041", "planning.phase": "Two"}`))
	require.NoError(t, err)
	assert.Equal(t, []string{"work_item kp_item below"}, names(got))
}

func TestTheValuesInUse(t *testing.T) {
	f, mock := planning(t)
	const named = "client-project.billing-code"
	mock.ExpectQuery(ofProjects).WithArgs(`{"a","a1","b"}`).WillReturnRows(planRows())
	got, err := f.InUse(ctx, lead, named, true)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []any{"ACME-2041", "Acme", 8}, []any{got[0].Text, got[0].Project, got[0].Count}, "the most used first")
	assert.Equal(t, []any{"ACME-2042", "Beta", 2}, []any{got[1].Text, got[1].Project, got[1].Count})
	assert.Equal(t, "ACME-2041", got[0].Value)

	mock.ExpectQuery(ofProjects).WithArgs(`{"a","b"}`).WillReturnRows(planRows())
	got, err = f.InUse(ctx, lead, named, false)
	require.NoError(t, err)
	assert.Equal(t, 5, got[0].Count, "without what is on the sub-project alone")

	// Someone on neither project learns of the asset they open, and not that a
	// project holds the value.
	got, err = f.InUse(ctx, nobody, named, true)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, []any{"ACME-2041", "", 1}, []any{got[0].Text, got[0].Project, got[0].Count})

	_, err = f.InUse(ctx, member, "client-project.rate", true)
	require.Error(t, err, "a value for managers is not told to a member")
	_, err = f.InUse(ctx, member, "client-project.no-such", true)
	require.Error(t, err)
}

func TestTheLabelsBesideValues(t *testing.T) {
	f := finder(t)
	for id, phones := range map[string]string{
		"one": `[{"value": "+1 212 555 0100", "label": "Office"}, {"value": "+1 212 555 0101", "label": "Mobile"}]`,
		"two": `[{"value": "+1 212 555 0102", "label": "Office"}, "+1 212 555 0103"]`,
	} {
		p, err := f.Attributes.PlanNew(ctx, attributetest.Admin, "asset", id, attribute.Edit{
			AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"billing-code": "X", "phone-numbers": ` + phones + `}}`),
		})
		require.NoError(t, err)
		require.NoError(t, p.Write(ctx))
	}
	got, err := f.Labels(ctx, member, "client-project.phone-numbers")
	require.NoError(t, err)
	assert.Equal(t, []string{"Office", "Mobile"}, got, "the most used first")
	got, err = f.Labels(ctx, member, "client-project.billing-code")
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
	_, err = f.Labels(ctx, member, "client-project.no-such")
	require.Error(t, err)
}

func TestMatchesTellHowManyAreNotTheirs(t *testing.T) {
	f := finder(t)
	open, hidden, err := f.Matches(ctx, member, "asset", terms(t, f, member, code))
	require.NoError(t, err)
	assert.Len(t, open, 2)
	assert.NotContains(t, open, "private")
	assert.Equal(t, 1, hidden, "that there is one more, and not which")
	open, hidden, err = f.Matches(ctx, member, "prompt", terms(t, f, member, code))
	require.NoError(t, err)
	assert.Empty(t, open)
	assert.Zero(t, hidden)
}

func TestAFilterOfAPortalAddress(t *testing.T) {
	f := finder(t)
	ids, err := f.IDs(ctx, member, "site", json.RawMessage(`["client-project.billing-code:is:ACME-2041"]`))
	require.NoError(t, err)
	assert.Equal(t, []string{"acme-web"}, ids)
	_, err = f.IDs(ctx, member, "site", json.RawMessage(`["client-project.rate:is:185 USD"]`))
	require.Error(t, err)
}

// TestAWorkItemWithAnAttributeOfItsOwn (#3711): an item that holds a value as a
// work item is found by it, for whoever opens its project.
func TestAWorkItemWithAnAttributeOfItsOwn(t *testing.T) {
	f, mock := planning(t)
	mock.ExpectQuery(ofPages).WillReturnRows(planRows())
	got, err := f.items(ctx, member, attribute.KindWorkItem, []string{"kp_item", "kp_other"})
	require.NoError(t, err)
	assert.Equal(t, "Calendar", got["kp_item"].Name)
	assert.NotContains(t, got, "kp_other", "of a project they do not open")
	mock.ExpectQuery(ofPages).WillReturnError(errDown)
	_, err = f.items(ctx, member, attribute.KindEpic, []string{"kp_epic"})
	require.ErrorIs(t, err, errDown)
	f.Projects.Repo = projects{err: errDown}
	_, err = f.items(ctx, member, attribute.KindEpic, []string{"kp_epic"})
	require.ErrorIs(t, err, errDown)
}

func TestWorkThatCannotBeRead(t *testing.T) {
	f, mock := planning(t)
	byCode, byPhase := terms(t, f, member, code), terms(t, f, member, `{"planning.phase": "Two"}`)
	mock.ExpectQuery(ofProjects).WillReturnError(errDown)
	_, err := f.Everything(ctx, member, byCode)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(ofPages).WillReturnError(errDown)
	_, err = f.Everything(ctx, member, byPhase)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(ofPages).WillReturnError(errDown)
	_, err = f.InUse(ctx, member, "planning.phase", true)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(ofProjects).WillReturnError(errDown)
	_, err = f.InUse(ctx, member, "client-project.billing-code", true)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(ofProjects).WillReturnRows(planRows().RowError(1, errDown))
	_, err = f.Everything(ctx, member, byCode)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(ofProjects).WillReturnRows(sqlmock.NewRows([]string{"page_id"}).AddRow("kp_epic"))
	_, err = f.Everything(ctx, member, byCode)
	require.Error(t, err)

	f.Projects.Repo = projects{err: errDown}
	_, err = f.Everything(ctx, member, byCode)
	require.ErrorIs(t, err, errDown)
	_, err = f.InUse(ctx, member, "planning.phase", true)
	require.ErrorIs(t, err, errDown)
	_, _, err = f.Matches(ctx, member, "site", byCode)
	require.ErrorIs(t, err, errDown)
}
