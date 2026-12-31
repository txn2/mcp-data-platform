//go:build integration

package assetlist_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// shelves adds to the library two collections of ann's: c3, with an asset she
// cannot open among its three, and c4, with nothing in it.
func shelves(t *testing.T) *sql.DB {
	db := library(t)
	exec(t, db, `INSERT INTO portal_collections (id, owner_id, owner_email, name, description) VALUES
		('c3','ann','ann@example.com','Alpha pack','for the board'), ('c4','ann','ann@example.com','Empty one','')`)
	exec(t, db, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s3','c3','First',0), ('s4','c3','Then',1)`)
	exec(t, db, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i4','s3','a2',0), ('i5','s3','b3',1), ('i6','s4','a1',0)`)
	exec(t, db, `INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_email, permission, access_mode) VALUES
		('h5','c3','t5','ann','ben@example.com','editor','restricted'), ('h6','c3','t6','ann',NULL,'viewer','public')`)
	exec(t, db, `INSERT INTO portal_favorites (user_id, target_type, target_id) VALUES ('ann','collection','c3'), ('ben','collection','c1')`)
	exec(t, db, `INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1','collection','c3','x'), ('p1','collection','c2','x')`)
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallTrees(nil) })
	return db
}

func readJSON[T any](t *testing.T, db *sql.DB, user, path string) (int, T) {
	t.Helper()
	w := send(t, db, user, path)
	var out T
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

func collectionIDs(p assetlist.CollectionPage) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.ID)
	}
	return out
}

func numbers(p assetlist.CollectionPage, filter string) map[string]int {
	return answer{Page: assetlist.Page{Counts: p.Counts}}.count(filter)
}

const collectionsOfAnn = "/api/v1/portal/collections/list?sort=name&"

func TestAPersonListsTheCollectionsTheyCanOpen_RealDB(t *testing.T) {
	db := shelves(t)
	code, all := readJSON[assetlist.CollectionPage](t, db, "ann", collectionsOfAnn)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, []string{"c3", "c4", "c1"}, collectionIDs(all), "c2 is nobody's to see but its owner's")
	assert.Equal(t, 3, all.Total)
	assert.Equal(t, map[string]int{"mine": 2, "shared": 1}, numbers(all, "scope"))
	assert.Equal(t, map[string]int{"weekly": 2, "sales": 1, "what?": 1}, numbers(all, "tag"), "the tag of an asset she cannot open is not there")
	assert.Equal(t, map[string]int{"ann@example.com": 2, "ben@example.com": 1}, numbers(all, "owner"))
	assert.Equal(t, map[string]int{"none": 1}, numbers(all, "assets"))
	assert.Equal(t, map[string]int{"yes": 1}, numbers(all, "starred"), "nobody else's stars")
	assert.Equal(t, map[string]int{"p1": 1, "none": 2}, numbers(all, "project"), "the hidden collection of the project is not counted")
	assert.NotContains(t, all.Filters, "owner_state")

	mine, theirs := all.Items[0], all.Items[2]
	assert.True(t, mine.Mine && mine.MayChange && mine.Starred)
	assert.Equal(t, "owner", mine.Permission)
	assert.Equal(t, 2, mine.Sections)
	assert.Equal(t, 2, mine.Assets, "of the three in it, the two she can open")
	require.Len(t, mine.First, 2)
	assert.Equal(t, []string{"a2", "a1"}, []string{mine.First[0].ID, mine.First[1].ID}, "in the collection's order")
	assert.Equal(t, "web", mine.First[0].Kind)
	assert.NotContains(t, mine.Tags, "secret")
	assert.Equal(t, &assetlist.Shared{People: 1, Person: "ben@example.com", Link: true}, mine.Shared)
	assert.Empty(t, mine.OwnerState)
	assert.False(t, theirs.Mine || theirs.MayChange || theirs.Starred)
	assert.Equal(t, "viewer", theirs.Permission)
	assert.Nil(t, theirs.Shared, "who else can open it is its owner's to know")
	assert.Empty(t, all.Items[1].First)

	for query, want := range map[string][]string{
		"f.scope=mine":                     {"c3", "c4"},
		"f.scope=shared":                   {"c1"},
		"f.assets=none":                    {"c4"},
		"f.tag=WEEKLY":                     {"c3", "c1"},
		"f.tag=secret":                     {},
		"f.starred=yes":                    {"c3"},
		"f.owner=BEN@example.com":          {"c1"},
		"f.project=p1":                     {"c3"},
		"f.updated=30d":                    {"c3", "c4", "c1"},
		"f.created=2020-01-01..2020-02-01": {},
		"q=board":                          {"c3"},
		"q=ortiz":                          {"c1"},
		"q=example.com":                    {},
		"q=ben@example.com":                {"c1"},
		"q=secret":                         {},
		"q=hidden":                         {},
		"per_page=1&page=2":                {"c4"},
	} {
		code, got := readJSON[assetlist.CollectionPage](t, db, "ann", collectionsOfAnn+query)
		require.Equal(t, http.StatusOK, code, query)
		assert.Equal(t, want, collectionIDs(got), query)
	}
	_, got := readJSON[assetlist.CollectionPage](t, db, "ann", collectionsOfAnn+"f.project=gone")
	assert.Equal(t, []string{"project"}, got.Removed)
	assert.Equal(t, 3, got.Total)
	_, got = readJSON[assetlist.CollectionPage](t, db, "ann", "/api/v1/portal/collections/list?sort=-assets")
	assert.Equal(t, []string{"c3", "c1", "c4"}, collectionIDs(got))
	_, got = readJSON[assetlist.CollectionPage](t, db, "eve", collectionsOfAnn)
	assert.Zero(t, got.Total)
	assert.NotNil(t, got.Items)

	_, got = readJSON[assetlist.CollectionPage](t, db, "ben", collectionsOfAnn+"f.scope=shared")
	require.Equal(t, []string{"c3"}, collectionIDs(got))
	assert.Equal(t, "editor", got.Items[0].Permission)
	assert.True(t, got.Items[0].MayChange)
}

func TestAnAdministratorListsEverybodysCollections_RealDB(t *testing.T) {
	db := shelves(t)
	_, all := readJSON[assetlist.CollectionPage](t, db, "root", collectionsOfAnn+"everyone=true")
	require.Equal(t, []string{"c3", "c4", "c2", "c1"}, collectionIDs(all))
	assert.Equal(t, map[string]int{"left": 2, "person": 2}, numbers(all, "owner_state"))
	assert.Equal(t, listquery.Value{Value: "left", Label: "Owner is no longer active", Count: 2}, all.Filters["owner_state"][0])
	assert.Equal(t, 3, all.Items[0].Assets)
	assert.Equal(t, "left", all.Items[2].OwnerState)
	assert.Equal(t, &assetlist.Shared{People: 1, Person: "ann@example.com"}, all.Items[3].Shared)
	assert.True(t, all.Items[3].MayChange)
	_, left := readJSON[assetlist.CollectionPage](t, db, "root", collectionsOfAnn+"everyone=true&f.owner_state=left")
	assert.Equal(t, []string{"c2", "c1"}, collectionIDs(left))
}

func TestWhereAnItemStandsInItsList_RealDB(t *testing.T) {
	db := shelves(t)
	for path, want := range map[string]listquery.Place{
		"assets/a1/place?sort=name":                       {Next: "a2", Position: 1, Total: 5},
		"assets/a2/place?sort=name":                       {Previous: "a1", Next: "a3", Position: 2, Total: 5},
		"assets/b2/place?sort=name":                       {Previous: "b1", Position: 5, Total: 5},
		"assets/b3/place?sort=name":                       {Total: 5}, // hidden, as one there is not
		"assets/no/place?sort=name":                       {Total: 5},
		"assets/b1/place?sort=name&f.kind=csv":            {Previous: "a1", Position: 2, Total: 2},
		"assets/a2/place?sort=name&f.kind=csv":            {Total: 2},
		"assets/a2/place?sort=name&unused=true":           {Position: 1, Total: 1},
		"assets/b2/place?sort=name&unused=true":           {Total: 1}, // unused, and not ann's to tidy
		"collections/c4/place?sort=name":                  {Previous: "c3", Next: "c1", Position: 2, Total: 3},
		"collections/c2/place?sort=name":                  {Total: 3}, // hidden
		"collections/c3/place?sort=name&f.scope=mine":     {Next: "c4", Position: 1, Total: 2},
		"collections/c1/place?sort=-name&f.scope=shared":  {Position: 1, Total: 1},
		"collections/c4/place?sort=name&f.project=p1":     {Total: 1},
		"collections/c4/place?sort=name&f.project=absent": {Previous: "c3", Next: "c1", Position: 2, Total: 3},
	} {
		code, got := readJSON[listquery.Place](t, db, "ann", "/api/v1/portal/"+path)
		require.Equal(t, http.StatusOK, code, path)
		assert.Equal(t, want, got, path)
	}
}

func TestTheAssetsOfACollection_RealDB(t *testing.T) {
	db := shelves(t)
	ctx := context.Background()
	store := &assetlist.Store{DB: db}
	ann := assetlist.Caller{Reach: reach("ann"), Key: "ann"}
	read := func(in assetlist.Contents) (ids []string, total int) {
		in.Collection = "c3"
		items, total, err := store.Items(ctx, ann, in)
		require.NoError(t, err)
		for _, it := range items {
			ids = append(ids, it.AssetID)
			if it.AssetID == "b3" {
				assert.Nil(t, it.Asset, "its place is told, and nothing of it")
				continue
			}
			require.NotNil(t, it.Asset)
			assert.Equal(t, "Report "+it.AssetID, it.Asset.Name)
		}
		return ids, total
	}
	for _, c := range []struct {
		in    assetlist.Contents
		want  []string
		total int
	}{
		{assetlist.Contents{Page: 1, PerPage: 10}, []string{"a2", "b3", "a1"}, 3},
		{assetlist.Contents{Page: 2, PerPage: 2}, []string{"a1"}, 3},
		{assetlist.Contents{Page: 1, PerPage: 10, Section: "s4"}, []string{"a1"}, 1},
		{assetlist.Contents{Page: 1, PerPage: 10, Query: " REPORT "}, []string{"a2", "a1"}, 2}, // a search does not find the hidden one
		{assetlist.Contents{Page: 1, PerPage: 10, Query: "b3"}, nil, 0},
	} {
		got, total := read(c.in)
		assert.Equal(t, c.want, got, "%+v", c.in)
		assert.Equal(t, c.total, total, "%+v", c.in)
	}
	found, err := store.ByID(ctx, ann, []string{"a1", "b3", "no"})
	require.NoError(t, err)
	assert.Len(t, found, 1)
	assert.Equal(t, "a1", found["a1"].ID)
}

// TestAListThatCannotBeAnswered: every one of the lists says why to somebody
// who asked wrongly, and only that it failed when the database did.
func TestAListThatCannotBeAnswered_RealDB(t *testing.T) {
	db := shelves(t)
	lists := []string{"assets/list", "unused/list", "assets/a1/place", "collections/list", "collections/c1/place"}
	refused := func(user, path string) (int, string) {
		code, p := readJSON[httpjson.ProblemDetail](t, db, user, "/api/v1/portal/"+path)
		return code, p.Detail
	}
	for _, list := range lists {
		code, _ := refused("", list)
		assert.Equal(t, http.StatusUnauthorized, code, list)
		code, _ = refused("ann", list+"?everyone=true")
		assert.Equal(t, http.StatusForbidden, code, list)
		code, why := refused("ann", list+"?sort=shoe")
		assert.Equal(t, http.StatusBadRequest, code, list)
		assert.Contains(t, why, `no order "shoe": use `, list)
		code, why = refused("ann", list+"?f.created=yesterday")
		assert.Equal(t, http.StatusBadRequest, code, list)
		assert.Contains(t, why, `"yesterday" is not a time`, list)
	}
	code, why := refused("ann", "collections/list?f.assets=some")
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "f.assets is none, for collections without assets", why)
	code, _ = refused("ann", "collections/list?f.owner_state=left")
	assert.Equal(t, http.StatusBadRequest, code, "who has left is an administrator's to know")

	require.NoError(t, db.Close())
	for _, list := range lists {
		code, why := refused("ann", list)
		assert.Equal(t, http.StatusInternalServerError, code, list)
		assert.Equal(t, "the list could not be read", why, list)
	}
}

// A search reads the collections a person opens, and of one of them the assets
// they open, in its order (#3588).
func TestCollectionNames_RealDB(t *testing.T) {
	db := shelves(t)
	store := &assetlist.Store{DB: db}
	names := func(who string) map[string]string {
		list, err := store.CollectionNames(t.Context(), assetlist.Caller{Reach: reach(who), Key: who})
		require.NoError(t, err)
		out := map[string]string{}
		for _, n := range list {
			out[n.ID] = n.Name + "|" + n.Description + "|" + n.OwnerEmail
		}
		return out
	}
	assert.Equal(t, map[string]string{
		"c1": "Monday call||ben@example.com", "c3": "Alpha pack|for the board|ann@example.com", "c4": "Empty one||ann@example.com",
	}, names("ann"), "c2 is hidden from her")
	assert.Empty(t, names("cal"))

	ids, err := store.OpenedIn(t.Context(), assetlist.Caller{Reach: reach("ann"), Key: "ann"}, "c3")
	require.NoError(t, err)
	assert.Equal(t, []string{"a2", "a1"}, ids, "b3 is not named")

	require.NoError(t, db.Close())
	_, err = store.CollectionNames(t.Context(), assetlist.Caller{Reach: reach("ann"), Key: "ann"})
	require.Error(t, err)
}
