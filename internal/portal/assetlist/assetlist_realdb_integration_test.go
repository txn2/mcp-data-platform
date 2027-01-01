//go:build integration

package assetlist_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	_, err := db.Exec(query, args...)
	require.NoError(t, err, query)
}

func asset(t *testing.T, db *sql.DB, id, owner, contentType, tags string, size int) {
	t.Helper()
	exec(t, db, `INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, tags, size_bytes, provenance)
		VALUES ($1, $2, $2 || '@example.com', 'Report ' || $1, 'about stores', $3, 'b', 'k', $4, $5, '{}')`, id, owner, contentType, tags, size)
}

// library is what ann (who runs the list) and ben own: ann's a1 to a3, ben's
// b1, shared with ann directly, b2, through a collection, and b3, hidden.
func library(t *testing.T) *sql.DB {
	db := testdb.New(t)
	exec(t, db, `INSERT INTO users (email, first_name, last_name, source, no_access) VALUES ('ann@example.com','Ann','Lee','test',false), ('ben@example.com','Ben','Ortiz','test',true)`)
	asset(t, db, "a1", "ann", "text/csv", `["Weekly","sales"]`, 10)
	asset(t, db, "a2", "ann", "text/html", `["weekly","_sys-truncated"]`, 20)
	asset(t, db, "a3", "ann", "application/pdf", `[]`, 30)
	asset(t, db, "b1", "ben", "text/csv", `["sales"]`, 40)
	asset(t, db, "b2", "ben", "text/html", `["weekly","what?"]`, 50)
	asset(t, db, "b3", "ben", "text/html", `["secret"]`, 60)
	exec(t, db, `UPDATE portal_assets SET metadata = '{"truncated": true}' WHERE id = 'a2'`)
	exec(t, db, `INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1','ben','ben@example.com','Monday call'), ('c2','ben','ben@example.com','Hidden set')`)
	exec(t, db, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s1','c1','',0),('s2','c2','',0)`)
	exec(t, db, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1','s1','b2',0),('i2','s2','b3',0),('i3','s2','b1',1)`)
	exec(t, db, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission, access_mode) VALUES
		('h1','b1','t1','ben','ann@example.com','editor','restricted'),
		('h2','a1','t2','ann','ben@example.com','viewer','restricted'),
		('h3','a2','t3','ann',NULL,'viewer','public')`)
	exec(t, db, `INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_email, permission, access_mode) VALUES ('h4','c1','t4','ben','ann@example.com','viewer','restricted')`)
	exec(t, db, `INSERT INTO portal_asset_status (asset_id, status, note, set_by) VALUES ('a1','published','','ann'),('b1','deprecated','use a1','ben')`)
	exec(t, db, `INSERT INTO portal_favorites (user_id, target_type, target_id) VALUES ('ann','asset','a1'),('ben','asset','a1'),('ben','asset','a2')`)
	exec(t, db, `INSERT INTO portal_opens (user_id, target_type, target_id, open_count, first_opened_at, last_opened_at) VALUES
		('ben','asset','a1',3,NOW() - INTERVAL '40 days',NOW() - INTERVAL '40 days'), ('ann','asset','b1',9,NOW(),NOW()), ('x','asset','a3',1,NOW(),NOW())`)
	exec(t, db, `INSERT INTO portal_asset_sources (asset_id, kind, connection, target) VALUES ('a1','sql','warehouse','sales.orders'),('a1','api','crm','contacts'),('b3','sql','vault','keys')`)
	exec(t, db, `INSERT INTO projects (id, name, created_by) VALUES ('p1','Stores','x')`)
	exec(t, db, `INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1','asset','a1','x'),('p1','asset','b3','x')`)
	return db
}

type answer struct {
	assetlist.Page
	Since *string `json:"opens_counted_since"`
}

func (a answer) ids() []string {
	out := []string{}
	for _, r := range a.Items {
		out = append(out, r.ID)
	}
	return out
}

func (a answer) count(filter string) map[string]int {
	out := map[string]int{}
	for _, v := range a.Filters[filter] {
		out[v.Value] = v.Count
	}
	return out
}

func ask(t *testing.T, db *sql.DB, user, path string) (int, answer) {
	t.Helper()
	w := send(t, db, user, path)
	var out answer
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

func send(t *testing.T, db *sql.DB, user, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	store := &assetlist.Store{DB: db, Versions: portal.NewPostgresVersionStore(db, nil, nil, nil)}
	assetlist.Mount(store)(mux, access.New(access.Config{AdminRoles: []string{"admin"}}))
	r := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	if user != "" {
		u := &access.User{UserID: user, Email: user + "@example.com"}
		if user == "root" {
			u.Roles = []string{"admin"}
		}
		r = r.WithContext(access.ContextWithUser(r.Context(), u))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

const listOf = "/api/v1/portal/assets/list?sort=name&"

func TestAPersonListsWhatTheyCanOpen_RealDB(t *testing.T) {
	db := library(t)
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallTrees(nil) })

	code, all := ask(t, db, "ann", listOf)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a1", "a2", "a3", "b1", "b2"}, all.ids(), "b3 is nobody's to see but its owner's")
	assert.Equal(t, 5, all.Total)
	assert.Equal(t, int64(150), all.SizeBytes)
	assert.Equal(t, map[string]int{"mine": 3, "shared": 2}, all.count("scope"))
	assert.Equal(t, map[string]int{"weekly": 3, "sales": 2, "what?": 1}, all.count("tag"), "one tag in two spellings is one, and the hidden asset's is not there")
	assert.Equal(t, map[string]int{"csv": 2, "web": 2, "pdf": 1}, all.count("kind"))
	assert.Equal(t, map[string]int{"none": 3, "published": 1, "deprecated": 1}, all.count("status"))
	assert.Equal(t, map[string]int{"c1": 1}, all.count("collection"), "a collection the caller cannot open is not named")
	assert.Equal(t, "Monday call", all.Filters["collection"][0].Label)
	assert.Equal(t, map[string]int{"p1": 1, "none": 4}, all.count("project"), "the hidden asset of the project is not counted")
	assert.Equal(t, map[string]int{"people": 1, "link": 1, "owner": 1, "shared_with_you": 2}, all.count("access"))
	assert.Equal(t, map[string]int{"warehouse": 1, "crm": 1}, all.count("connection"))
	assert.Equal(t, map[string]int{"yes": 1}, all.count("starred"), "nobody else's stars")
	assert.NotContains(t, all.Filters, "owner_state")

	a1, b1 := all.Items[0], all.Items[3]
	assert.True(t, a1.Mine && a1.MayChange && a1.Starred)
	assert.Equal(t, "owner", a1.Permission)
	assert.Equal(t, &assetlist.Shared{People: 1, Person: "ben@example.com"}, a1.Shared)
	assert.Equal(t, int64(3), *a1.Opens)
	assert.Equal(t, "Table (CSV)", a1.KindLabel)
	assert.True(t, all.Items[1].Incomplete && all.Items[1].Shared.Link)
	assert.Equal(t, "editor", b1.Permission)
	assert.True(t, b1.MayChange)
	assert.Nil(t, b1.Shared, "who else can open it is its owner's to know")
	assert.Nil(t, b1.Opens)
	assert.Equal(t, "use a1", b1.Status.Note)
	assert.Equal(t, "viewer", all.Items[4].Permission)
	assert.Equal(t, "Monday call", all.Items[4].Collections[0].Name)
	assert.Empty(t, b1.Collections, "b1 is in a collection the caller cannot open")

	for query, want := range map[string][]string{
		"f.kind=csv&f.kind=pdf":                {"a1", "a3", "b1"},
		"f.tag=WEEKLY&f.status=published":      {"a1"},
		"f.every_tag=weekly&f.every_tag=sales": {"a1"},
		"f.tag=what%3F":                        {"b2"},
		"f.scope=shared":                       {"b1", "b2"},
		"f.scope=mine&f.starred=yes":           {"a1"},
		"f.owner=ben@example.com":              {"b1", "b2"},
		"f.incomplete=yes":                     {"a2"},
		"f.collection=c1":                      {"b2"},
		"f.collection=c2":                      {},
		"f.project=p1":                         {"a1"},
		"f.project=p1&f.kind=pdf":              {},
		"f.access=link":                        {"a2"},
		"f.connection=warehouse":               {"a1"},
		"f.source=sales.orders":                {"a1"},
		"f.unopened=30d":                       {"a1", "a2"},
		"f.unopened=never":                     {"a2"},
		"f.updated=90d":                        {"a1", "a2", "a3", "b1", "b2"},
		"f.created=2020-01-01..2020-02-01":     {},
		"q=ortiz":                              {"b1", "b2"},
		"q=example":                            {},
		"q=example.com":                        {},
		"q=ben@example.com":                    {"b1", "b2"},
		"q=report+a1":                          {"a1"},
		"q=secret":                             {},
	} {
		code, got := ask(t, db, "ann", listOf+query)
		require.Equal(t, http.StatusOK, code, query)
		assert.Equal(t, want, got.ids(), query)
	}
	_, got := ask(t, db, "ann", listOf+"f.connection=crm")
	assert.Equal(t, map[string]int{"contacts": 1}, got.count("source"), "the tables of the chosen connection")
	_, got = ask(t, db, "ann", listOf+"f.project=gone")
	assert.Equal(t, []string{"project"}, got.Removed)
	assert.Equal(t, 5, got.Total)
	_, got = ask(t, db, "ann", listOf+"q=weekly")
	assert.Equal(t, map[string]int{"web": 2, "csv": 1}, got.count("kind"), "the numbers are of what the search found")
	assert.Equal(t, 5, got.All)

	_, got = ask(t, db, "eve", listOf)
	assert.Zero(t, got.Total)
	for name, values := range got.Filters {
		for _, v := range values {
			assert.Zero(t, v.Count, "%s=%s", name, v.Value)
		}
	}
}

func TestEveryOrderOfTheList_RealDB(t *testing.T) {
	db := library(t)
	fields := assetlist.Fields(assetlist.Caller{Everyone: true, Reach: portaldomain.NewReach("root", "", "", portaldomain.ScopeAll)})
	for _, by := range fields.Sorts {
		v := views.View{Name: "n"}
		v.Set(views.ListRequest{Sort: "-" + by})
		require.NoError(t, v.Validate(), "a view is saved in the order %s", by)
		assert.Equal(t, "-"+by, v.Request().Sort)
		for _, sort := range []string{by, "-" + by} {
			code, got := ask(t, db, "root", "/api/v1/portal/assets/list?everyone=true&sort="+sort)
			assert.Equal(t, http.StatusOK, code, sort)
			assert.Equal(t, 6, got.Total)
		}
	}
	_, got := ask(t, db, "ann", "/api/v1/portal/assets/list?sort=-size&per_page=2&page=2")
	assert.Equal(t, []string{"a3", "a2"}, got.ids())
}

func TestAnAdministratorListsEverybodys_RealDB(t *testing.T) {
	db := library(t)
	_, all := ask(t, db, "root", listOf+"everyone=true")
	assert.Equal(t, 6, all.Total)
	assert.Equal(t, map[string]int{"left": 3, "person": 3}, all.count("owner_state"))
	assert.Equal(t, listquery.Value{Value: "left", Label: "Owner is no longer active", Count: 3}, all.Filters["owner_state"][0])
	assert.True(t, all.Items[3].MayChange)
	assert.Equal(t, "left", all.Items[3].OwnerState)
	assert.NotNil(t, all.Items[3].Shared)
	assert.Equal(t, map[string]int{"people": 3, "link": 1, "owner": 2}, all.count("access"))
	_, left := ask(t, db, "root", listOf+"everyone=true&f.owner_state=left")
	assert.Equal(t, []string{"b1", "b2", "b3"}, left.ids())

	code, _ := ask(t, db, "ann", listOf+"everyone=true")
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = ask(t, db, "ann", listOf+"f.owner_state=left")
	assert.Equal(t, http.StatusBadRequest, code, "who has left is an administrator's to know")
	code, _ = ask(t, db, "", listOf)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestUnusedAssetsAreTheOwnersToTidy_RealDB(t *testing.T) {
	db := library(t)
	_, got := ask(t, db, "ann", "/api/v1/portal/unused/list?sort=name")
	assert.Equal(t, []string{"a2"}, got.ids(), "opened by somebody 40 days ago is in use")
	assert.NotNil(t, got.Since)
	_, got = ask(t, db, "ann", "/api/v1/portal/unused/list?sort=name&f.unopened=30d")
	assert.Equal(t, []string{"a1", "a2"}, got.ids())
	assert.Equal(t, int64(30), got.SizeBytes)
	_, got = ask(t, db, "root", "/api/v1/portal/unused/list?sort=name&everyone=true")
	assert.Equal(t, []string{"a2", "b2", "b3"}, got.ids())
	code, _ := ask(t, db, "ann", "/api/v1/portal/unused/list?f.unopened=soon")
	assert.Equal(t, http.StatusBadRequest, code)
}

// A reader of an asset with a published version sees that one (#2510).
func TestAReaderSeesThePublishedVersion_RealDB(t *testing.T) {
	db := library(t)
	exec(t, db, `UPDATE portal_assets SET current_version = 2, published_version = 1, content_type = 'application/pdf', size_bytes = 999 WHERE id = 'b2'`)
	exec(t, db, `INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, change_summary)
		VALUES ('v1','b2',1,'k','b','text/html',50,'ben','')`)
	_, got := ask(t, db, "ann", listOf+"f.owner=ben@example.com")
	assert.Equal(t, "web", got.Items[1].Kind)
	assert.Equal(t, int64(50), got.Items[1].SizeBytes)
	_, got = ask(t, db, "ben", listOf+"f.collection=c1")
	assert.Equal(t, "pdf", got.Items[0].Kind)
}

// Home's widgets (#3660, #3664) read the rows alone.
func TestTheRowsAlone_RealDB(t *testing.T) {
	db := library(t)
	exec(t, db, `INSERT INTO portal_asset_status (asset_id, status, note, set_by) VALUES ('a2','draft','','ann'),('a3','draft','','ann'),('b3','draft','','ben')`)
	const rows = "/api/v1/portal/assets/list?only=rows&"
	code, got := ask(t, db, "ann", rows+"f.scope=mine&sort=-opens&per_page=2")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a1", "a3"}, got.ids())
	assert.True(t, got.Capped)
	assert.Empty(t, got.Filters)
	assert.Zero(t, got.SizeBytes+int64(got.All))

	_, got = ask(t, db, "ann", rows+"f.scope=mine&f.status=draft&sort=name")
	assert.Equal(t, []string{"a2", "a3"}, got.ids())
	assert.Equal(t, 2, got.Total)
	assert.False(t, got.Capped)
	_, got = ask(t, db, "ann", rows+"f.scope=shared&sort=name")
	assert.Equal(t, []string{"b1", "b2"}, got.ids())
	assert.Nil(t, got.Items[0].Opens)
	assert.Equal(t, http.StatusBadRequest, send(t, db, "ann", listOf+"only=counts").Code)
}

// One asset whose tags are JSON null, as the first releases wrote them for an
// asset without any, is listed without tags, and the others with theirs (#3763).
func TestAnAssetWhoseTagsAreNoList_RealDB(t *testing.T) {
	db := shelves(t)
	exec(t, db, `ALTER TABLE portal_assets DROP CONSTRAINT portal_assets_tags_list`)
	exec(t, db, `UPDATE portal_assets SET tags = 'null' WHERE id = 'a3'`)
	for user, path := range map[string]string{"ann": listOf, "root": listOf + "everyone=true"} {
		code, got := ask(t, db, user, path)
		require.Equal(t, http.StatusOK, code)
		assert.Contains(t, got.ids(), "a3")
		assert.Positive(t, got.count("tag")["weekly"], "the tags of the others are counted")
	}
	assert.NotContains(t, send(t, db, "ann", listOf).Body.String(), `"tags":null`)
	for _, filter := range []string{"f.tag", "f.every_tag"} {
		code, got := ask(t, db, "ann", listOf+filter+"=sales")
		require.Equal(t, http.StatusOK, code, filter)
		assert.ElementsMatch(t, []string{"a1", "b1"}, got.ids(), filter)
	}
	exec(t, db, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i9','s3','a3',2)`)
	code, shelf := readJSON[assetlist.CollectionPage](t, db, "ann", collectionsOfAnn)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, collectionIDs(shelf), "c3")
	assert.Positive(t, numbers(shelf, "tag")["weekly"])
}
