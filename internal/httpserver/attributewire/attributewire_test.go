package attributewire

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
	"github.com/txn2/mcp-data-platform/internal/httpserver/portalsearch"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	searchkit "github.com/txn2/mcp-data-platform/pkg/toolkits/search"
)

// acme is a deployment with one project, linked to a site, an asset and an
// application only its lead opens.
type acme struct{ project.Repo }

func (acme) All(context.Context) ([]project.Project, error) {
	return []project.Project{{ID: "prj_a", Name: "Acme website", Status: project.StatusActive}}, nil
}

func (r acme) Visible(ctx context.Context, email string, _ []string) ([]project.Project, error) {
	if email == stranger {
		return nil, nil
	}
	return r.All(ctx)
}

func (acme) Members(context.Context, []string) (map[string][]project.Member, error) {
	return map[string][]project.Member{"prj_a": {{Email: lead, Role: project.RoleLead}, {Email: member, Role: project.RoleMember}}}, nil
}

func (acme) Get(_ context.Context, id string) (*project.Project, error) {
	if id != "prj_a" {
		return nil, project.ErrNotFound
	}
	return &project.Project{ID: "prj_a", Name: "Acme website"}, nil
}

func (acme) Chain(context.Context, string) ([]string, error) { return []string{"prj_a"}, nil }

func (acme) Links(context.Context, []string) ([]project.Link, error) {
	return []project.Link{
		{ProjectID: "prj_a", Kind: "site", ItemID: "acme-web"},
		{ProjectID: "prj_a", Kind: "asset", ItemID: "logo"},
		{ProjectID: "prj_a", Kind: "application", ItemID: "private-shop"},
	}, nil
}

type opens struct{}

func (opens) Resolve(_ context.Context, a project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if id != "private-shop" || a.Email == lead {
			out[id] = project.Item{Kind: kind, ID: id, Name: id, Path: "/portal/" + kind + "s/" + id}
		}
	}
	return out, nil
}

const (
	lead, member, stranger = "lead@example.com", "member@example.com", "stranger@example.com"
	planted                = "185.50"
)

// assembled is attributes mounted as the platform mounts them, over an
// in-memory store, with the search toolkit's tool and the portal's routes.
type assembled struct {
	held     *attributetest.Memory
	recorded map[string]int
	router   *knowledge.Router
	mux      *http.ServeMux
}

func actorFrom(ctx context.Context) (project.Actor, bool) {
	if pc := middleware.GetPlatformContext(ctx); pc != nil && pc.UserEmail != "" {
		return project.Actor{Email: pc.UserEmail, Personas: []string{}}, true
	}
	if u := portal.GetUser(ctx); u != nil {
		return project.Actor{Email: u.Email, Personas: []string{}}, true
	}
	return project.Actor{}, false
}

func mounted(t *testing.T) assembled {
	t.Helper()
	t.Cleanup(func() { linkfilter.InstallAttributes(nil); attrtool.Install(nil) })
	svc := &project.Service{Repo: acme{}, Items: opens{}}
	asset := func(_ context.Context, who project.Actor, ids []string) (map[string]attribute.Level, error) {
		out := map[string]attribute.Level{}
		if who.Email == lead {
			for _, id := range ids {
				out[id] = attribute.Manage
			}
		}
		return out, nil
	}
	held := &attributetest.Memory{}
	a := assembled{held: held, recorded: map[string]int{}, router: knowledge.NewRouter(nil, nil), mux: http.NewServeMux()}
	pass := func(h http.Handler) http.Handler { return h }
	Mount(a.mux, svc, Deps{
		Rules: Rules{ByKind: map[string]Rule{attribute.KindProject: svc.AttributeLevels, project.KindAsset: asset}, Projects: svc.EveryID},
		Record: func(_ context.Context, who project.Actor, action string, _ map[string]any) {
			a.recorded[who.Email+" "+action]++
		},
	}, Routes{
		Wrap: pass, AdminWrap: pass, Actor: actorFrom, Search: a.router, PortalBase: "https://platform.example.com",
		Author: func(*http.Request) string { return "admin@example.com" },
	})
	svc.Attributes.Repo = held
	attributetest.Define(t, svc.Attributes)
	require.NoError(t, setFor(as(lead), attribute.KindProject, "prj_a", attribute.Edit{
		AddGroup:   "client-project",
		Attributes: json.RawMessage(`{"client-project": {"billing-code": "ACME-2041", "rate": "` + planted + ` USD", "email": "dana@example.com"}}`),
	}))
	return a
}

// setFor sets attributes as a tool does: checked, then written.
func setFor(ctx context.Context, kind, id string, in attribute.Edit) error {
	write, err := attrtool.Plan(ctx, kind, id, in)
	if err != nil {
		return err
	}
	return write(ctx)
}

func as(email string) context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserEmail: email, UserID: email})
}

// search calls the search tool through a real MCP client as email.
func (a assembled) search(t *testing.T, email string, args map[string]any) (text string, isErr bool) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "v0"}, nil)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(middleware.WithPlatformContext(ctx, &middleware.PlatformContext{UserEmail: email, UserID: email}), method, req)
		}
	})
	searchkit.New("search", a.router).RegisterTools(server)
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	_, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: args})
	require.NoError(t, err)
	content, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return content.Text, res.IsError
}

// TestSearchTool: the filter in both forms and the value as words each find
// the project and its linked work with how each matched, for the people who
// see the project; a managers-only attribute answers its managers alone.
func TestSearchTool(t *testing.T) {
	a := mounted(t)
	for what, args := range map[string]map[string]any{
		"an object":            {"attributes": map[string]any{"client-project.billing-code": "acme-2041"}},
		"a string of JSON":     {"attributes": `{"client-project.billing-code": "ACME-2041"}`},
		"beside an intent":     {"attributes": map[string]any{"client-project.billing-code": map[string]any{"op": "contains", "value": "2041"}}, "intent": "logo"},
		"as words, no filter":  {"intent": "ACME-2041"},
		"named as the sources": {"intent": "ACME-2041", "sources": []any{"attributes"}},
	} {
		text, isErr := a.search(t, member, args)
		require.False(t, isErr, "%s: %s", what, text)
		assert.Contains(t, text, "Billing code ACME-2041, through Acme website", what)
		assert.Contains(t, text, "https://platform.example.com/portal/projects/prj_a", what)
		assert.Contains(t, text, "mcp:asset:logo", what)
		assert.NotContains(t, text, "private-shop", what)
		assert.NotContains(t, text, planted, what)

		text, isErr = a.search(t, stranger, args)
		require.False(t, isErr, "%s: %s", what, text)
		assert.NotContains(t, text, "acme-web", what)
		assert.NotContains(t, text, "through", what)
	}
	byRate := map[string]any{"attributes": map[string]any{"client-project.rate": planted + " USD"}}
	text, isErr := a.search(t, lead, byRate)
	require.False(t, isErr, text)
	assert.Contains(t, text, "private-shop")
	text, isErr = a.search(t, member, byRate)
	assert.True(t, isErr)
	assert.Contains(t, text, "client-project.rate")
	assert.NotContains(t, text, planted)
	for _, who := range []string{lead, member} {
		text, isErr = a.search(t, who, map[string]any{"intent": planted})
		require.False(t, isErr)
		assert.NotContains(t, text, "prj_a", "no text search finds a managers-only value")
	}
}

// TestPortalSearch: the portal's search takes the same filter as an address
// carries it, and links within the portal.
func TestPortalSearch(t *testing.T) {
	a := mounted(t)
	ctx := portal.ContextWithUser(context.Background(), &portal.User{Email: member, UserID: member})
	ask := func(attr string) (portal.SearchResult, error) {
		return portalsearch.Adapter{Router: a.router}.Search(ctx, portal.SearchQuery{Attributes: []string{attr}, Caller: portal.SearchCaller{Email: member}})
	}
	res, err := ask("client-project.billing-code:is:ACME-2041")
	require.NoError(t, err)
	require.Len(t, res.Groups, 1)
	assert.Equal(t, "/portal/projects/prj_a", res.Groups[0].Hits[0].PortalURL)
	assert.Equal(t, []string{"Billing code ACME-2041"}, res.Groups[0].Hits[0].Matched)
	for _, bad := range []string{"client-project.email:is:dana@example.com", "client-project.rate:set:", "nonsense"} {
		_, err = ask(bad)
		refused, ok := knowledge.AsRefused(err)
		require.True(t, ok, bad)
		assert.NotContains(t, refused.Msg, "dana@")
	}
}

// TestListFilterAndItemTool: the filter a list tool takes and the attributes
// an item's tool reads and sets answer for the caller on the context.
func TestListFilterAndItemTool(t *testing.T) {
	a := mounted(t)
	by := linkfilter.Filter{Attributes: json.RawMessage(`{"client-project.billing-code": "ACME-2041"}`)}
	ids, narrows, err := by.IDs(as(member), "site")
	require.NoError(t, err)
	assert.True(t, narrows)
	assert.Equal(t, []string{"acme-web"}, ids)
	ids, _, err = by.IDs(as(stranger), "site")
	require.NoError(t, err)
	assert.Empty(t, ids)
	_, _, err = linkfilter.Filter{Attributes: json.RawMessage(`{"client-project.rate": {"op": "set"}}`)}.IDs(as(member), "site")
	require.Error(t, err)

	set := attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"billing-code": "ACME-2041"}}`)}
	require.ErrorIs(t, setFor(as(member), "asset", "alone", set), attribute.ErrNotFound)
	require.NoError(t, setFor(as(lead), "asset", "alone", set))
	assert.Len(t, attrtool.Of(as(lead), "asset", "alone"), 1)
	assert.Empty(t, attrtool.Of(as(member), "asset", "alone"))
	assert.Empty(t, attrtool.Of(context.Background(), "asset", "alone"), "no identity reads nothing")
	require.ErrorIs(t, setFor(as(lead), "dataset", "x", set), attribute.ErrNotFound, "a kind with no rule has no attributes")

	a.held.Err = errors.New("planted detail")
	err = setFor(as(lead), "asset", "alone", set)
	require.ErrorIs(t, err, errFailed)
	assert.NotContains(t, err.Error(), "planted")
	_, _, err = by.IDs(as(lead), "site")
	require.ErrorIs(t, err, errFailed)
}

// TestRoutes: the portal's routes are mounted for the person on the request.
func TestRoutes(t *testing.T) {
	a := mounted(t)
	at := "/api/v1/portal/attribute-work?attr=" + url.QueryEscape("client-project.billing-code:is:ACME-2041")
	for email, want := range map[string]int{member: http.StatusOK, "": http.StatusUnauthorized} {
		ctx := context.Background()
		if email != "" {
			ctx = portal.ContextWithUser(ctx, &portal.User{Email: email})
		}
		rec := httptest.NewRecorder()
		a.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, at, http.NoBody))
		assert.Equal(t, want, rec.Code)
	}
}

// TestRecorded: a change made in the portal is handed to the audit record.
func TestRecorded(t *testing.T) {
	a := mounted(t)
	clear(a.recorded)
	ctx := portal.ContextWithUser(context.Background(), &portal.User{Email: lead})
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPatch, "/api/v1/portal/item-attributes?kind=project&id=prj_a",
		strings.NewReader(`{"attributes": {"client-project": {"billing-code": "ACME-2042"}}}`)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, map[string]int{lead + " set_attributes": 1}, a.recorded)
}

// A change to a project's attributes writes one entry for each thing changed,
// inside the change's own transaction, with ids and no value (#3159).
func TestProjectHistory(t *testing.T) {
	who := attribute.Who{Email: lead}
	assert.Nil(t, historyOf(who, attribute.Changed{Kind: project.KindSite, ItemID: "acme-web"}), "a site keeps no project history")
	for _, kind := range []string{attribute.KindEpic, attribute.KindWorkItem} {
		assert.NotNil(t, historyOf(who, attribute.Changed{Kind: kind, ItemID: "kp_a"}), "%s keeps a history of its own", kind)
	}

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	some := sqlmock.AnyArg()
	mock.ExpectExec("INSERT INTO project_events").
		WithArgs(`{"prj_a","prj_a","prj_a","prj_a"}`, `{"attribute_group_added","attribute_group_removed","attribute_changed","attribute_changed"}`, some, false,
			`{"attribute_group","attribute_group","attribute","attribute"}`, `{"g1","g2","a1","a2"}`, `{"","","",""}`, `{"","","",""}`, "{f,f,f,t}", `{"","","",""}`, `{"","","",""}`, `{"","","attribute","attribute"}`, "", "").
		WillReturnResult(sqlmock.NewResult(0, 4))
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	require.NoError(t, historyOf(who, attribute.Changed{
		Kind: attribute.KindProject, ItemID: "prj_a", GroupAdded: &attribute.Named{ID: "g1"}, GroupRemoved: &attribute.Named{ID: "g2"},
		Attributes: []attribute.Named{{ID: "a1", Label: "Billing code"}, {ID: "a2", Label: "Hourly rate", ManagersOnly: true}},
	})(context.Background(), tx))
	assert.NoError(t, mock.ExpectationsWereMet())
}
