//go:build integration

package pages_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/pages"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const base = "/api/v1/portal/knowledge-pages"

type site struct {
	t         *testing.T
	db        *sql.DB
	mux       *http.ServeMux
	refreshed int
}

func (s *site) exec(query string, args ...any) {
	s.t.Helper()
	_, err := s.db.Exec(query, args...)
	require.NoError(s.t, err, query)
}

func (s *site) page(id, title, body, tags, by, age string) {
	s.t.Helper()
	s.exec(`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags, created_by, updated_by, created_at, updated_at, current_version)
		VALUES ($1, $1, $2, 'About ' || $2, $3, $4, $5, $5, NOW() - $6::interval, NOW() - $6::interval, 1)`, id, title, body, tags, by, age)
	s.exec(`INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary, created_at)
		SELECT 'v_' || id, id, 1, title, summary, body, tags, created_by, 'First', updated_at FROM portal_knowledge_pages WHERE id = $1`, id)
}

// open is a deployment where ann writes knowledge and is a Member of project
// p1, cy writes knowledge and only reads p1, and ben reads knowledge, is in no
// project and does not reach the vendor's connection.
func open(t *testing.T) *site {
	s := &site{t: t, db: testdb.New(t)}
	s.exec(`INSERT INTO projects (id, name, created_by) VALUES ('p1','Stores','x')`)
	s.page("sale", "How we count a sale", "Every sale counts on the day it is paid.\nGift cards count when they are used.", `["sales","rules"]`, "lena@example.com", "2 days")
	s.page("old", "Prices in spring", "Prices change in March.", `["prices"]`, "ann@example.com", "400 days")
	s.page("team", "Store plan", "Where the new stores open.", `["sales"]`, "ann@example.com", "3 days")
	s.page("vend", "Vectorline orders", "How the vendor counts a sale.", `[]`, "catalog:c1", "4 days")
	s.page("built", "Start here", "What this portal is.", `["portal"]`, "platform", "5 days")
	s.exec(`UPDATE portal_knowledge_pages SET project_id = 'p1' WHERE id = 'team'`)
	s.exec(`UPDATE portal_knowledge_pages SET builtin = true WHERE id IN ('vend','built')`)
	s.exec(`UPDATE portal_knowledge_pages SET vendor_catalog = 'c1' WHERE id = 'vend'`)
	s.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1','knowledge_page','sale','x')`)
	s.exec(`INSERT INTO portal_threads (id, target_type, knowledge_page_id, author_id, author_email, title, status, kind, visibility) VALUES
		('t1','knowledge_page','sale','b','ben@example.com','Is it so?','open','question','shared'), ('t2','knowledge_page','sale','b','ben@example.com','Fixed','resolved','question','shared')`)

	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		switch u := access.GetUser(ctx); {
		case u == nil:
			return knowledgepage.ProjectAccess{All: true}
		case u.UserID == "ann":
			return knowledgepage.ProjectAccess{Projects: []string{"p1"}, Writes: []string{"p1"}}
		case u.UserID == "cy":
			return knowledgepage.ProjectAccess{Projects: []string{"p1"}}
		}
		return knowledgepage.ProjectAccess{}
	})
	knowledgepage.SetVendorScope(func(ctx context.Context) knowledgepage.VendorAccess {
		u := access.GetUser(ctx)
		return knowledgepage.VendorAccess{All: u == nil || u.UserID != "ben"}
	})
	linkfilter.InstallTrees(func(ctx context.Context) ([][]project.Ref, error) {
		if u := access.GetUser(ctx); u != nil && u.UserID == "ben" {
			return nil, nil
		}
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}}, nil
	})
	t.Cleanup(func() {
		knowledgepage.SetProjectScope(nil)
		knowledgepage.SetVendorScope(nil)
		linkfilter.InstallTrees(nil)
	})
	s.mux = http.NewServeMux()
	steps := undo.New(s.db)
	steps.Mount(s.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	pages.Mount(pages.Config{
		Store: &pages.Store{DB: s.db, Pages: knowledgepage.NewPostgresStore(s.db), Retention: 30 * 24 * time.Hour},
		Steps: steps, Refresh: func(context.Context) error { s.refreshed++; return nil },
	})(s.mux, access.New(access.Config{PortalPermissions: func(roles []string) persona.PortalAccess {
		return persona.PortalAccess{Knowledge: roles[0]}
	}}))
	return s
}

func (s *site) ask(user, method, path, body string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		level := persona.PortalWrite
		if user == "ben" {
			level = persona.PortalRead
		}
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: user, Email: user + "@example.com", Roles: []string{level}}))
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (s *site) list(user, query string) (pages.Page, []string) {
	s.t.Helper()
	var out pages.Page
	require.Equal(s.t, http.StatusOK, s.ask(user, http.MethodGet, base+"/list?"+query, "", &out))
	ids := []string{}
	for _, r := range out.Items {
		ids = append(ids, r.ID)
	}
	return out, ids
}

func counts(p pages.Page, filter string) map[string]int {
	out := map[string]int{}
	for _, v := range p.Filters[filter] {
		out[v.Value] = v.Count
	}
	return out
}

func TestList_RealDB(t *testing.T) {
	s := open(t)
	all, ids := s.list("ann", "")
	assert.Equal(t, []string{"sale", "team", "vend", "built", "old"}, ids)
	assert.Equal(t, 5, all.Total)
	assert.Equal(t, 1, all.Items[0].OpenFeedback)
	assert.Equal(t, "Stores", all.Items[1].Project.Name)
	assert.Equal(t, "project", all.Items[1].From)
	assert.Empty(t, all.Items[3].UpdatedBy, "nobody here wrote the portal's page")
	assert.Equal(t, map[string]int{"here": 2, "project": 1, "builtin": 1, "vendor:c1": 1}, counts(all, "from"))
	assert.Equal(t, 2, counts(all, "project")["p1"], "the project's own page and the one added to it")
	assert.Equal(t, 1, counts(all, "open_feedback")["yes"])
	assert.Equal(t, map[string]int{"sales": 2, "rules": 1, "prices": 1, "portal": 1}, counts(all, "tag"))

	for query, want := range map[string][]string{
		"f.project=p1&sort=title": {"sale", "team"}, "f.project=none&sort=title": {"old", "built", "vend"},
		"f.tag=sales&f.tag=prices&sort=title": {"sale", "old", "team"}, "f.from=vendor:c1": {"vend"},
		"f.open_feedback=yes": {"sale"}, "f.updated=7d&sort=-updated": {"sale", "team", "vend", "built"},
		"f.changed_by=portal": {"vend", "built"}, "sort=-open_feedback&per_page=1": {"sale"},
	} {
		_, got := s.list("ann", query)
		assert.Equal(t, want, got, query)
	}
	assert.Equal(t, http.StatusBadRequest, s.ask("ann", http.MethodGet, base+"/list?f.open_feedback=no", "", nil))
	assert.Equal(t, http.StatusBadRequest, s.ask("ann", http.MethodGet, base+"/list?sort=body", "", nil))
	assert.Equal(t, http.StatusUnauthorized, s.ask("", http.MethodGet, base+"/list", "", nil))
}

func TestPlace_RealDB(t *testing.T) {
	s := open(t)
	var p listquery.Place
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodGet, base+"/vend/place", "", &p))
	assert.Equal(t, listquery.Place{Previous: "team", Next: "built", Position: 3, Total: 5}, p)
	p = listquery.Place{}
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodGet, base+"/team/place?f.tag=sales&sort=title", "", &p))
	assert.Equal(t, listquery.Place{Previous: "sale", Position: 2, Total: 2}, p)
	p = listquery.Place{}
	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, base+"/vend/place", "", &p))
	assert.Equal(t, listquery.Place{Total: 3}, p, "a page they cannot read has no place")
}

func TestListByPerson_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`INSERT INTO users (email, first_name, last_name, source) VALUES ('ann@example.com','Zoe','Lee','test'), ('lena@example.com','Lena','Ortiz','test')`)
	_, ids := s.list("ann", "sort=changed_by&f.from=here")
	assert.Equal(t, []string{"sale", "old"}, ids, "by the name shown, not by the address")
}

func TestListOfAnotherMember_RealDB(t *testing.T) {
	s := open(t)
	all, ids := s.list("ben", "f.project=p1")
	assert.Equal(t, []string{"sale", "built", "old"}, ids, "the filter by a project they cannot open is left out")
	assert.Equal(t, []string{"project"}, all.Removed)
	assert.Equal(t, 3, all.Total)
	assert.Equal(t, 1, counts(all, "tag")["sales"])
	assert.NotContains(t, counts(all, "from"), "vendor:c1")
	assert.NotContains(t, counts(all, "from"), "project")
	assert.Zero(t, counts(all, "project")["p1"])
	_, ids = s.list("ben", "q=stores")
	assert.Empty(t, ids)
	_, ids = s.list("ben", "q=vendor")
	assert.Empty(t, ids)
}

func TestListSearch_RealDB(t *testing.T) {
	s := open(t)
	found, ids := s.list("ann", "q=gift")
	require.Equal(t, []string{"sale"}, ids)
	assert.Contains(t, found.Items[0].Passage, "Gift cards count when they are used.")
	assert.NotContains(t, found.Items[0].Passage, "\n")
	_, ids = s.list("ann", "q=sale")
	assert.Equal(t, "sale", ids[0], "a word in the title comes first")
	assert.Contains(t, ids, "vend")
	_, ids = s.list("ann", "q=100%25")
	assert.Empty(t, ids)
}

func (s *site) facts(user, key string) (int, pages.Facts) {
	s.t.Helper()
	var f pages.Facts
	return s.ask(user, http.MethodGet, base+"/"+key+"/facts", "", &f), f
}

func TestFacts_RealDB(t *testing.T) {
	s := open(t)
	code, f := s.facts("ann", "sale")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "live", f.State)
	assert.True(t, f.MayEdit && f.MayDelete)
	assert.False(t, f.Old)
	assert.Equal(t, 1, f.OpenFeedback)
	_, f = s.facts("ann", "old")
	assert.True(t, f.Old)
	_, f = s.facts("cy", "team")
	assert.False(t, f.MayEdit, "a project's Viewer does not change its pages")
	_, f = s.facts("ann", "built")
	assert.True(t, f.MayDelete && !f.MayEdit)

	code, f = s.facts("ben", "vend")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, pages.Facts{State: "closed", From: "vendor:c1", Vendor: "c1"}, f, "nothing of the page itself")
	code, _ = s.facts("ben", "team")
	assert.Equal(t, http.StatusNotFound, code)
	s.exec(`UPDATE portal_knowledge_pages SET slug = 'orders' WHERE id = 'vend'`)
	code, _ = s.facts("ben", "orders")
	assert.Equal(t, http.StatusNotFound, code, "a slug can be guessed")
}

func TestConfirm_RealDB(t *testing.T) {
	s := open(t)
	var out struct {
		Page pages.Facts `json:"page"`
		Undo undo.Ticket `json:"undo"`
	}
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, base+"/old/confirm", "", &out))
	assert.Equal(t, "ann@example.com", out.Page.ConfirmedBy)
	_, f := s.facts("ben", "old")
	assert.False(t, f.Old)
	assert.Equal(t, "ann@example.com", f.ConfirmedBy)
	assert.Equal(t, 1, f.Version)

	undoing := "/api/v1/portal/undo/" + out.Undo.ID
	assert.Equal(t, http.StatusNotFound, s.ask("cy", http.MethodPost, undoing, "", nil))
	assert.Less(t, s.ask("ann", http.MethodPost, undoing, "", nil), 300)
	_, f = s.facts("ben", "old")
	assert.True(t, f.Old)
	assert.Nil(t, f.ConfirmedAt)

	assert.Equal(t, http.StatusForbidden, s.ask("ben", http.MethodPost, base+"/old/confirm", "", nil))
	assert.Equal(t, http.StatusForbidden, s.ask("cy", http.MethodPost, base+"/team/confirm", "", nil))
	assert.Equal(t, http.StatusForbidden, s.ask("ann", http.MethodPost, base+"/built/confirm", "", nil))

	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, base+"/old/confirm", "", &out))
	require.Equal(t, http.StatusOK, s.ask("cy", http.MethodPost, base+"/old/confirm", "", nil))
	assert.Equal(t, http.StatusConflict, s.ask("ann", http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", nil), "cy said it since")

	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, base+"/old/confirm", "", &out))
	s.exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'old'`)
	assert.Equal(t, http.StatusNotFound, s.ask("ann", http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", nil), "the page is deleted")
}

func TestTrash_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() - INTERVAL '10 days', updated_at = NOW() WHERE id IN ('sale','team','built')`)
	var out pages.DeletedPage
	require.Equal(t, http.StatusOK, s.ask("cy", http.MethodGet, base+"/trash/list?sort=title", "", &out))
	require.Len(t, out.Items, 3)
	assert.Equal(t, "sale", out.Items[0].ID)
	assert.Equal(t, 20, *out.Items[0].DaysLeft)
	assert.True(t, out.Items[1].Hidden)
	assert.Nil(t, out.Items[1].PurgeAt)
	assert.False(t, out.Items[2].MayRestore)
	assert.Equal(t, http.StatusForbidden, s.ask("ben", http.MethodGet, base+"/trash/list", "", nil))
	_, f := s.facts("ann", "sale")
	assert.Equal(t, "trash", f.State)
	assert.NotNil(t, f.PurgeAt)
	_, f = s.facts("ann", "built")
	assert.Equal(t, "hidden", f.State)
	for _, path := range []string{"team/facts", "sale/facts", "sale/versions/1", "built/facts"} {
		assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, base+"/"+path, "", nil), "%s: a deleted page is for who may bring it back", path)
	}
	assert.Equal(t, http.StatusNotFound, s.ask("cy", http.MethodGet, base+"/team/facts", "", nil), "a project's Viewer")
	assert.Equal(t, http.StatusOK, s.ask("ann", http.MethodGet, base+"/sale/versions/1", "", nil))
	old, total, err := knowledgepage.NewPostgresStore(s.db).ListVersions(t.Context(), "sale", 10, 0)
	require.NoError(t, err)
	assert.Zero(t, total+len(old))
	list, _ := s.list("ann", "")
	assert.Equal(t, 1, list.HiddenBuiltin)

	assert.Equal(t, http.StatusForbidden, s.ask("cy", http.MethodPost, base+"/team/restore", "", nil))
	assert.Equal(t, http.StatusNotFound, s.ask("ann", http.MethodPost, base+"/old/restore", "", nil), "it was not deleted")
	s.page("sale2", "Another", "", "[]", "ann@example.com", "1 day")
	s.exec(`UPDATE portal_knowledge_pages SET slug = 'sale' WHERE id = 'sale2'`)
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, base+"/sale/restore", "", nil))
	_, f = s.facts("ann", "sale2")
	assert.Equal(t, "live", f.State)
	var slug sql.NullString
	var ago bool
	require.NoError(t, s.db.QueryRow(`SELECT slug, updated_at < NOW() - INTERVAL '1 day' FROM portal_knowledge_pages WHERE id = 'sale'`).Scan(&slug, &ago))
	assert.False(t, slug.Valid, "another page took its address")
	assert.True(t, ago, "a restore does not date the text")

	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, base+"/built/restore", "", nil))
	assert.Equal(t, 1, s.refreshed)

	s.exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW(), slug = NULL WHERE id = 'built'`)
	assert.Equal(t, http.StatusNotFound, s.ask("ann", http.MethodPost, base+"/built/restore", "", nil), "a release took it away")
	assert.Equal(t, http.StatusNotFound, s.ask("ann", http.MethodGet, base+"/built/facts", "", nil))
}

func TestVersions_RealDB(t *testing.T) {
	s := open(t)
	var out struct {
		Versions []pages.Saved `json:"versions"`
		Total    int           `json:"total"`
	}
	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, base+"/sale/versions/list", "", &out))
	require.Len(t, out.Versions, 1)
	assert.True(t, out.Versions[0].Current)
	assert.Equal(t, "First", out.Versions[0].Note)
	var v knowledgepage.Version
	require.Equal(t, http.StatusOK, s.ask("ben", http.MethodGet, base+"/sale/versions/1", "", &v))
	assert.Contains(t, v.Body, "Gift cards")
	for _, path := range []string{"/team/versions/list", "/team/versions/1", "/vend/versions/1", "/sale/versions/2"} {
		assert.Equal(t, http.StatusNotFound, s.ask("ben", http.MethodGet, base+path, "", nil), path)
	}
	assert.Equal(t, http.StatusBadRequest, s.ask("ben", http.MethodGet, base+"/sale/versions/x", "", nil))
}

func TestSimilar_RealDB(t *testing.T) {
	s := open(t)
	titles := func(user, query string) []string {
		var out struct {
			Pages []pages.Similar `json:"pages"`
		}
		require.Equal(t, http.StatusOK, s.ask(user, http.MethodGet, base+"/similar?"+query, "", &out))
		ids := []string{}
		for _, p := range out.Pages {
			ids = append(ids, p.ID)
		}
		return ids
	}
	assert.Equal(t, []string{"sale"}, titles("ann", "title=Counting+sales"))
	assert.Empty(t, titles("ann", "title=Counting+sales&except=sale"))
	assert.Equal(t, []string{"team"}, titles("ann", "title=Store+plans"))
	assert.Empty(t, titles("ben", "title=Store+plans"), "a page they cannot read")
	assert.Empty(t, titles("ann", "title="))
	assert.Equal(t, http.StatusBadRequest, s.ask("ann", http.MethodGet, base+"/similar?title="+strings.Repeat("a", 201), "", nil))
}

func TestChangeRefs_RealDB(t *testing.T) {
	s := open(t)
	held := func() (n int) {
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM knowledge_page_entity_refs WHERE page_id = 'sale' AND source = 'manual'`).Scan(&n))
		return n
	}
	change := func(user, page, body string) int {
		return s.ask(user, http.MethodPost, base+"/"+page+"/refs", body, nil)
	}
	require.Equal(t, http.StatusOK, change("ann", "sale", `{"add":["mcp:knowledge_page:old"]}`))
	require.Equal(t, http.StatusOK, change("cy", "sale", `{"add":["mcp:knowledge_page:built"]}`))
	assert.Equal(t, 2, held())
	require.Equal(t, http.StatusOK, change("ann", "sale", `{"remove":["mcp:knowledge_page:old"]}`))
	assert.Equal(t, 1, held())
	assert.Equal(t, http.StatusForbidden, change("ben", "sale", `{"add":["mcp:knowledge_page:old"]}`))
	assert.Equal(t, http.StatusForbidden, change("cy", "team", `{"add":["mcp:knowledge_page:old"]}`))
	assert.Equal(t, http.StatusUnprocessableEntity, change("ann", "sale", `{"add":["mcp:asset:none"]}`))
	assert.Equal(t, http.StatusBadRequest, change("ann", "sale", `{"add":["what"]}`))
	assert.Equal(t, http.StatusBadRequest, change("ann", "sale", `{`))
}

// A page is confirmed as it was read (#3584): a text saved since, or at the
// same moment, is not confirmed in its place.
func TestConfirmWhatWasRead_RealDB(t *testing.T) {
	s := open(t)
	var stale basedon.Conflict
	confirm := func(version string) int {
		r := httptest.NewRequest(http.MethodPost, base+"/old/confirm", http.NoBody)
		r.Header.Set("If-Match", `"`+version+`"`)
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "ann", Email: "ann@example.com", Roles: []string{persona.PortalWrite}}))
		w := httptest.NewRecorder()
		basedon.Guard("/api/", s.mux).ServeHTTP(w, r)
		_ = json.Unmarshal(w.Body.Bytes(), &stale)
		return w.Code
	}
	require.NoError(t, testdb.Meanwhile(t, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE portal_knowledge_pages SET current_version = 2, updated_by = 'cy@example.com', updated_at = NOW() WHERE id = 'old'`)
		return err
	}, func() error {
		if code := confirm("1"); code != http.StatusConflict {
			return fmt.Errorf("status %d", code)
		}
		return nil
	}))
	assert.Equal(t, []string{"cy@example.com", "1", "2"}, []string{stale.ChangedBy, stale.Version, stale.LatestVersion})
	_, f := s.facts("ann", "old")
	assert.Nil(t, f.ConfirmedAt)
	assert.Equal(t, http.StatusOK, confirm("2"))
}

// Home's widget (#3669): the rows alone, without the pages that come with the
// portal or a vendor.
func TestTheRowsAlone_RealDB(t *testing.T) {
	s := open(t)
	s.page("moved", "Shipping", "", "[]", "platform", "1 day")
	const written = "only=rows&f.from=here&f.from=project&"
	page, ids := s.list("ann", written+"sort=-updated&per_page=3")
	assert.Equal(t, []string{"moved", "sale", "team"}, ids)
	assert.True(t, page.Capped)
	assert.Empty(t, page.Filters)
	assert.Zero(t, page.HiddenBuiltin+page.All)
	assert.Equal(t, "platform", page.Items[0].UpdatedBy)
	assert.Equal(t, "here", page.Items[0].From)

	page, ids = s.list("ann", written+"f.changed_by=ann@example.com&sort=title")
	assert.Equal(t, []string{"old", "team"}, ids)
	assert.False(t, page.Capped)
	_, ids = s.list("ann", written+"f.project=p1&sort=title")
	assert.Equal(t, []string{"sale", "team"}, ids)
	_, ids = s.list("ann", "only=rows&sort=title")
	assert.Equal(t, []string{"sale", "old", "moved", "built", "team", "vend"}, ids)
	_, ids = s.list("ben", written)
	assert.Equal(t, []string{"moved", "sale", "old"}, ids, "no page of a project he is not on")

	s.exec(`UPDATE portal_knowledge_pages SET updated_at = NOW() WHERE builtin`)
	_, ids = s.list("ann", written+"per_page=1")
	assert.Equal(t, []string{"moved"}, ids, "an update of the platform changes nothing here")
	assert.Equal(t, http.StatusBadRequest, s.ask("ann", http.MethodGet, base+"/list?only=numbers", "", nil))
}

// A page whose tags are no list is listed without tags, and the others with
// theirs (#3763).
func TestAPageWhoseTagsAreNoList_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`ALTER TABLE portal_knowledge_pages DROP CONSTRAINT portal_knowledge_pages_tags_list`)
	s.exec(`UPDATE portal_knowledge_pages SET tags = 'null' WHERE id = 'old'`)
	got, ids := s.list("ann", "")
	assert.Contains(t, ids, "old")
	assert.Equal(t, 2, counts(got, "tag")["sales"])
	for _, p := range got.Items {
		assert.NotNil(t, p.Tags, p.ID)
	}
	_, ids = s.list("ann", "f.tag=sales")
	assert.ElementsMatch(t, []string{"sale", "team"}, ids)
}
