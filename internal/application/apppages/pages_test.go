package apppages

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const admin = "admin@example.com"

// Who is not signed in reads nothing, and an application that is not there is
// not found, on every page.
func TestEveryPageNeedsASignInAndAnApplication(t *testing.T) {
	w := newWorld(t)
	for _, call := range []string{
		"GET /environment-facts", "GET /environments/dev/preview", "GET /rollback-preview", "GET /next-release",
		"GET /releases/list", "GET /candidates/list", "GET /variables/list", "PUT /variables/KEY/values", "DELETE /variables/KEY/values",
	} {
		method, rest, _ := strings.Cut(call, " ")
		status, _ := w.ask(t, "", method+" "+shopPath+rest, "{}", nil)
		assert.Equal(t, http.StatusUnauthorized, status, call)
		status, _ = w.ask(t, admin, method+" /api/v1/portal/applications/gone"+rest, "{}", nil)
		assert.Equal(t, http.StatusNotFound, status, call)
	}
	for _, path := range []string{"application-list", "application-name-available?name=x"} {
		status, _ := w.ask(t, "", "GET /api/v1/portal/"+path, "", nil)
		assert.Equal(t, http.StatusUnauthorized, status, path)
	}
}

func TestNameAvailable(t *testing.T) {
	w := newWorld(t)
	for name, reason := range map[string]string{
		"orders": "", "shop": "An application with this name exists.", "web": "This name is not allowed. Enter another name.",
		"": "Enter a name.", "two--dashes": "two dashes in a row", "Shop": "lowercase letters", strings.Repeat("a", 64): "The name has 64 characters. Up to 63",
	} {
		var got available
		w.ask(t, stranger, "GET /api/v1/portal/application-name-available?name="+name, "", &got)
		assert.Equal(t, reason == "", got.Available, name)
		assert.Contains(t, got.Reason, reason, name)
	}
	status, _ := w.ask(t, stranger, "GET /api/v1/portal/application-name-available?name=broken", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status, "a name that could not be looked up is not free")
}

var factColumns = []string{"name", "action", "actor", "by_agent", "at", "version", "mname", "mactor", "mat", "id", "rendering", "requester", "created"}

func (w *world) facts() {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.mock.ExpectQuery("FROM application_environments e").WithArgs("app_1").WillReturnRows(sqlmock.NewRows(factColumns).
		AddRow("dev", "release", owner, false, at, 6, "add_notes", owner, at, nil, nil, nil, nil).
		AddRow("prod", "promote", owner, true, at, nil, nil, nil, nil, "apr_1", "Promote release 3?", owner, at).
		AddRow("removed", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil))
}

func TestEnvironmentFacts(t *testing.T) {
	w := newWorld(t)
	w.vars.rows = []application.Variable{{Name: "API", Environment: "prod", Value: "supplier"}, {Name: "KEY", Value: "text"}}
	w.facts()
	var got environments
	w.ask(t, owner, "GET "+shopPath+"/environment-facts", "", &got)
	require.Len(t, got.Environments, 2, "one that was removed meanwhile is left out")
	dev, prod := got.Environments[0], got.Environments[1]
	assert.Equal(t, [2]int{3, 0}, [2]int{dev.Release, dev.Promote})
	assert.Empty(t, dev.Before)
	assert.Equal(t, "add_notes", dev.Failed.Name)
	assert.Empty(t, *dev.Connections)
	assert.Equal(t, "dev", prod.Before)
	assert.Equal(t, [2]int{1, 3}, [2]int{prod.Behind, prod.Promote})
	assert.False(t, prod.Same)
	assert.Equal(t, []string{"supplier"}, *prod.Connections)
	assert.Equal(t, []string{"https://shop--prod.pages.example.com"}, prod.Addresses)
	assert.Equal(t, "apr_1", prod.Waiting.ID)

	w.facts()
	got = environments{}
	w.ask(t, stranger, "GET "+shopPath+"/environment-facts", "", &got)
	dev, prod = got.Environments[0], got.Environments[1]
	assert.Equal(t, 6, dev.Failed.Version)
	assert.Empty(t, dev.Failed.Name, "the name of a migration is the owner's to know")
	assert.Nil(t, prod.Waiting)
	assert.Nil(t, prod.Connections, "and so is what the variables name")
}

// approvals has one approved promotion, of whatever release it is told.
type approvals struct {
	appsvc.MoveApprovals
	moves []apprmoves.Approved
}

func (a approvals) ApprovedMoves(context.Context, string, string) []apprmoves.Approved {
	return a.moves
}

// kept is every version of every script.
type kept struct{ appsvc.Scripts }

func (kept) GetVersion(context.Context, string, int) (*script.Version, error) {
	return &script.Version{}, nil
}

// The owner is told of the promotion an administrator approved, with its
// release, while it fits what would be promoted (#3753).
func TestEnvironmentFacts_Approved(t *testing.T) {
	w := newWorld(t)
	w.store.app.Schema = ""
	w.service.Scripts = kept{}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	_, err := w.service.Promote(context.Background(), application.Actor{Email: owner}, "shop", "dev", 2)
	require.Error(t, err)
	w.service.MoveApprovals = approvals{}
	_, err = w.service.Promote(context.Background(), application.Actor{Email: owner}, "shop", "dev", 0)
	var waits *appsvc.MoveWaitingError
	require.ErrorAs(t, err, &waits)
	w.service.MoveApprovals = approvals{moves: []apprmoves.Approved{
		{ID: "apr_old", Stamp: "another", Release: 1, By: admin, At: at}, {ID: "apr_2", Stamp: waits.Move.Stamp, Release: 3, By: admin, At: at},
	}}
	for who, want := range map[string]*approvedMove{owner: {ID: "apr_2", Release: 3, By: admin, At: at}, stranger: nil, admin: nil} {
		w.facts()
		var got environments
		w.ask(t, who, "GET "+shopPath+"/environment-facts", "", &got)
		assert.Nil(t, got.Environments[0].Approved, who)
		assert.Equal(t, want, got.Environments[1].Approved, who)
	}
}

func TestEnvironmentFactsThatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	w.mock.ExpectQuery("FROM application_environments e").WillReturnError(errLost)
	status, _ := w.ask(t, owner, "GET "+shopPath+"/environment-facts", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
	w.facts()
	w.vars.fail = errLost
	status, _ = w.ask(t, owner, "GET "+shopPath+"/environment-facts", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
}

func TestEnvironmentAt(t *testing.T) {
	a := &application.Application{Schema: "shop", Environments: []application.Environment{{Name: "dev", Release: 2}, {Name: "stage", Release: 2}, {Name: "prod"}}}
	stage := environmentAt(a, 1)
	assert.True(t, stage.Same)
	assert.Zero(t, stage.Promote, "there is nothing to promote")
	assert.Equal(t, []string{"dev", "prod"}, stage.SharesWith)
	a.Schema = ""
	assert.Empty(t, environmentAt(a, 1).SharesWith)
	a.Environments[0].Release = 0
	stage = environmentAt(a, 1)
	assert.Zero(t, stage.Behind)
	assert.Zero(t, stage.Promote)
}

func (w *world) names() {
	w.mock.ExpectQuery("FROM scripts").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("s1", "Send orders"))
}

func TestPreviewOfAPromotion(t *testing.T) {
	w := newWorld(t)
	w.names()
	var m apppreview.Move
	w.ask(t, admin, "GET "+shopPath+"/environments/dev/preview?action=promote", "", &m)
	assert.Equal(t, "prod", m.Environment)
	assert.Equal(t, [2]int{3, 2}, [2]int{m.Release, m.Running})
	assert.Equal(t, []apppreview.Change{{Kind: "script", ID: "s1", Name: "Send orders", From: 2, To: 3}}, m.Parts)
	assert.Equal(t, 6, m.Migrations.Apply[0].Version)

	status, text := w.ask(t, admin, "GET "+shopPath+"/environments/prod/preview?action=promote", "", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Contains(t, text, "nothing to promote it to")
	status, _ = w.ask(t, admin, "GET "+shopPath+"/environments/prod/preview?action=delete", "", nil)
	assert.Equal(t, http.StatusBadRequest, status)
	status, _ = w.ask(t, stranger, "GET "+shopPath+"/environments/dev/preview?action=promote", "", nil)
	assert.Equal(t, http.StatusForbidden, status, "only administrators move releases, and the owner asks for one (#3753)")
	status, _ = w.ask(t, admin, "GET "+shopPath+"/environments/dev/preview?action=promote&release=two", "", nil)
	assert.Equal(t, http.StatusBadRequest, status)

	w.schema.err = errLost
	status, text = w.ask(t, admin, "GET "+shopPath+"/environments/dev/preview?action=promote", "", nil)
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.NotContains(t, text, errLost.Error(), "the words of the database stay in the log")
}

// The owner reads what their promotion out of the first environment would do,
// of the release that was approved too, and what taking that one back would
// (#3753). What the last environment would lose is an administrator's.
func TestPreviewsForTheOwner(t *testing.T) {
	w := newWorld(t)
	var m apppreview.Move
	for query, want := range map[string]int{"action=promote": 3, "action=promote&release=1": 1, "action=rollback": 2} {
		w.names()
		status, text := w.ask(t, owner, "GET "+shopPath+"/environments/dev/preview?"+query, "", &m)
		require.Equal(t, http.StatusOK, status, text)
		assert.Equal(t, want, m.Release, query)
	}
	status, text := w.ask(t, owner, "GET "+shopPath+"/environments/prod/preview?action=rollback", "", nil)
	assert.Equal(t, http.StatusForbidden, status)
	assert.Contains(t, text, "Its owner releases into dev and rolls it back")
}

func TestPreviewOfARollback(t *testing.T) {
	w := newWorld(t)
	for _, path := range []string{"/environments/prod/preview?action=rollback&release=1", "/rollback-preview"} {
		w.names()
		w.mock.ExpectQuery(`MAX\(number\)`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(4))
		var m apppreview.Move
		w.ask(t, admin, "GET "+shopPath+path, "", &m)
		assert.Equal(t, "prod", m.Environment, "the whole application goes back where its last environment does")
		assert.Equal(t, [3]int{1, 2, 4}, [3]int{m.Release, m.Running, m.RecordedAs})
		assert.Equal(t, 5, m.Migrations.Revert[0].Version)
	}
	for _, bad := range []string{"0", "-1", "two"} {
		status, _ := w.ask(t, admin, "GET "+shopPath+"/rollback-preview?release="+bad, "", nil)
		assert.Equal(t, http.StatusBadRequest, status, bad)
	}
	status, _ := w.ask(t, owner, "GET "+shopPath+"/rollback-preview", "", nil)
	assert.Equal(t, http.StatusForbidden, status)
}

func TestNextRelease(t *testing.T) {
	w := newWorld(t)
	w.mock.ExpectQuery(`MAX\(number\)`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(4))
	w.names()
	var n apppreview.Next
	w.ask(t, owner, "GET "+shopPath+"/next-release", "", &n)
	assert.Equal(t, [2]int{4, 3}, [2]int{n.Number, n.Since})
	assert.Equal(t, "dev", n.Environment)
	assert.Equal(t, "add_notes", n.Migrations[0].Name)
	assert.Empty(t, n.Sites)

	w.mock.ExpectQuery(`MAX\(number\)`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(4))
	w.names()
	w.ask(t, stranger, "GET "+shopPath+"/next-release", "", &n)
	assert.Empty(t, n.Migrations[0].Name)

	delete(w.store.releases, 3)
	status, _ := w.ask(t, owner, "GET "+shopPath+"/next-release", "", nil)
	assert.Equal(t, http.StatusNotFound, status)
}

// A linked site can be moved beside a release only to another release than the
// one it serves.
func TestChoices(t *testing.T) {
	assert.Equal(t, []apppreview.Change{{Kind: application.KindSite, ID: "web/prod", From: 4, To: 6}}, choices([]appsvc.SitePartView{
		{PartID: "web/prod", Mode: application.ModeLinked, Serves: 4, Step: 6},
		{PartID: "same/prod", Mode: application.ModeLinked, Serves: 6, Step: 6},
		{PartID: "none/prod", Mode: application.ModeLinked},
		{PartID: "help/prod", Mode: application.ModeCoupled, Serves: 1, Step: 2},
	}))
}

func TestReleases(t *testing.T) {
	w := newWorld(t)
	w.mock.ExpectQuery(`^SELECT r\.number.*ORDER BY r\.number ASC.*LIMIT 1 OFFSET 1`).WithArgs("app_1", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"number", "action", "restored", "note", "by", "at", "agent", "mv", "changes", "envs"}).
			AddRow(2, "rollback", 1, "Back", owner, time.Now(), true, 5, `{"decided_by":"portal"}`, `["prod"]`))
	w.counted(3, 3, 3)
	var got releasePage
	w.ask(t, stranger, "GET "+shopPath+"/releases/list?sort=number&page=2&per_page=1&f.assistant=yes", "", &got)
	require.Len(t, got.Items, 1)
	r := got.Items[0]
	assert.Equal(t, "portal", r.DecidedBy)
	assert.Equal(t, []string{"prod"}, r.Environments)
	assert.NotNil(t, r.Changes.Parts)
	assert.Equal(t, 3, got.Total)

	status, _ := w.ask(t, stranger, "GET "+shopPath+"/releases/list?f.color=red", "", nil)
	assert.Equal(t, http.StatusBadRequest, status)
	w.mock.ExpectQuery(`^SELECT r\.number`).WillReturnError(errLost)
	status, _ = w.ask(t, stranger, "GET "+shopPath+"/releases/list", "", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
}

func TestCandidates(t *testing.T) {
	w := newWorld(t)
	w.mock.ExpectQuery(`^SELECT c\.kind.*c\.kind <> 'source' AND lower\(c\.owner_email\)`).WithArgs("app_1", owner).
		WillReturnRows(sqlmock.NewRows([]string{"kind", "id", "name", "description", "owner", "at", "app", "env"}).
			AddRow("site", "web/test", "web/test", "", owner, time.Now(), "", "test").
			AddRow("site", "web/prod", "web/prod", "", owner, time.Now(), "billing", "prod"))
	w.counted(2)
	var got candidatePage
	w.ask(t, owner, "GET "+shopPath+"/candidates/list", "", &got)
	require.Len(t, got.Items, 2)
	assert.Equal(t, "test", got.Items[0].MissingEnvironment)
	assert.Empty(t, got.Items[1].MissingEnvironment)
	assert.Equal(t, "billing", got.Items[1].Application)

	status, _ := w.ask(t, stranger, "GET "+shopPath+"/candidates/list", "", nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = w.ask(t, owner, "GET "+shopPath+"/candidates/list?sort=color", "", nil)
	assert.Equal(t, http.StatusBadRequest, status)
}

// Several parts are added and taken out through the route of one part, which
// says for each whether it was done.
func TestSeveralParts(t *testing.T) {
	w := newWorld(t)
	var calls []string
	record := func(rw http.ResponseWriter, r *http.Request) {
		body := map[string]string{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := body["id"] + r.PathValue("id")
		calls = append(calls, r.Method+" "+body["kind"]+r.PathValue("kind")+" "+id+" "+body["release_mode"])
		if id == "s2" {
			rw.WriteHeader(http.StatusConflict)
			_, _ = rw.Write([]byte(`{"detail":"The part belongs to another application."}`))
		}
	}
	w.mux.HandleFunc("POST /api/v1/portal/applications/{app}/parts", record)
	w.mux.HandleFunc("DELETE /api/v1/portal/applications/{app}/parts/{kind}/{id}", record)
	var got struct {
		Applied []string                      `json:"applied"`
		Skipped []struct{ ID, Reason string } `json:"skipped"`
	}
	w.ask(t, owner, "POST "+shopPath+"/parts/bulk", `{"action":"add","ids":["script:s1","script:s2","site:web/prod"],"args":{"release_mode":"coupled"}}`, &got)
	assert.Equal(t, []string{"POST script s1 ", "POST script s2 ", "POST site web/prod coupled"}, calls, "one after another, the mode only for a site")
	assert.Equal(t, []string{"script:s1", "site:web/prod"}, got.Applied)
	require.Len(t, got.Skipped, 1)
	assert.Contains(t, got.Skipped[0].Reason, "another application")

	calls = nil
	w.ask(t, owner, "POST "+shopPath+"/parts/bulk", `{"action":"remove","ids":["site:web/prod"]}`, &got)
	assert.Equal(t, []string{"DELETE site web/prod "}, calls, "the slash belongs to the id")

	calls = nil
	for _, bad := range []string{
		`{"action":"add","ids":["script:s1","table:x"]}`, `{"action":"add","ids":["script:"]}`, `{"action":"remove","ids":["s1"]}`,
		`{"action":"add","ids":["script:s1"],"args":[1]}`, `{"action":"rename","ids":["script:s1"]}`,
	} {
		status, _ := w.ask(t, owner, "POST "+shopPath+"/parts/bulk", bad, nil)
		assert.Equal(t, http.StatusBadRequest, status, bad)
	}
	assert.Empty(t, calls, "one wrong id refuses all, before anything was done")
}
