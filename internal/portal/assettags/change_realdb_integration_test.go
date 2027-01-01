//go:build integration

package assettags

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const boss = "boss@example.com"

func tagged(t *testing.T, db *sql.DB, id, tags string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes, tags)
		VALUES ($1, 'u', 'ann@example.com', $1, 'text/csv', 'b', $1, 1, $2::jsonb)`, id, tags)
	require.NoError(t, err)
}

func tagsOf(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var tags string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT tags::text FROM portal_assets WHERE id = $1`, id).Scan(&tags))
	return tags
}

// Rename, merge, remove and one way of writing act on every asset, those in
// Trash too, and each is taken back to the spelling every asset had (#3452).
func TestRealDB_ChangeAndUndo(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	steps := undo.New(db)
	s := New(db).WithUndo(steps, undo.SignedIn())
	tagged(t, db, "a", `["Finance", "board", "fin"]`)
	tagged(t, db, "b", `["finance"]`)
	tagged(t, db, "gone", `["FINANCE", "x"]`)
	_, err := db.ExecContext(ctx, `UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'gone'`)
	require.NoError(t, err)

	n, err := s.Together(ctx, []string{"fin", "FINANCE", "board"})
	require.NoError(t, err)
	assert.Equal(t, 2, n, "an asset with several of them counts once, one in Trash not at all")

	out, err := s.Apply(ctx, Retag{Sources: []string{"finance"}, Target: "finance", By: boss}, time.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(2), out.Moved, "written one way: b was right already")
	assert.JSONEq(t, `["finance", "board", "fin"]`, tagsOf(t, db, "a"))
	assert.JSONEq(t, `["finance", "x"]`, tagsOf(t, db, "gone"))
	require.NoError(t, steps.Take(ctx, out.Undo.ID, boss))
	assert.JSONEq(t, `["Finance", "board", "fin"]`, tagsOf(t, db, "a"))
	assert.JSONEq(t, `["FINANCE", "x"]`, tagsOf(t, db, "gone"))

	out, err = s.Apply(ctx, Retag{Sources: []string{"fin", "board"}, Target: "finance", By: boss}, time.Now())
	require.NoError(t, err)
	assert.JSONEq(t, `["finance"]`, tagsOf(t, db, "a"), "carried once")
	require.NoError(t, steps.Take(ctx, out.Undo.ID, boss))

	out, err = s.Apply(ctx, Retag{Sources: []string{"finance", "fin"}, Remove: true, By: boss}, time.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(3), out.Moved)
	assert.JSONEq(t, `["board"]`, tagsOf(t, db, "a"))
	assert.JSONEq(t, `[]`, tagsOf(t, db, "b"))
	_, err = db.ExecContext(ctx, `UPDATE portal_assets SET tags = '["mine"]' WHERE id = 'b'`)
	require.NoError(t, err)
	require.ErrorIs(t, steps.Take(ctx, out.Undo.ID, "other@example.com"), undo.ErrNotThere, "only who made it")
	require.NoError(t, steps.Take(ctx, out.Undo.ID, boss))
	assert.JSONEq(t, `["Finance", "board", "fin"]`, tagsOf(t, db, "a"))
	assert.JSONEq(t, `["mine"]`, tagsOf(t, db, "b"), "changed since, so left alone")

	out, err = s.Apply(ctx, Retag{Sources: []string{"nowhere"}, Target: "x2", By: boss}, time.Now())
	require.NoError(t, err)
	assert.Zero(t, out.Moved)
	assert.Nil(t, out.Undo, "nothing to take back")
}

func TestRealDB_ListAll(t *testing.T) {
	db := testdb.New(t)
	s := New(db).WithUndo(undo.New(db), undo.SignedIn())
	tagged(t, db, "a", `["Finance", "q3", "board pack"]`)
	tagged(t, db, "b", `["finance", "q4"]`)
	tagged(t, db, "c", `["finance", "Finanse", "report 2025", "report 2026"]`)
	mux := http.NewServeMux()
	RegisterAdmin(mux, func(h http.Handler) http.Handler { return h }, AdminConfig{Store: s, Author: func(*http.Request) string { return boss }})
	list := func(query string) Listing {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/tags/list?"+query, http.NoBody))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out Listing
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out
	}
	names := func(l Listing) []string {
		out := []string{}
		for _, i := range l.Items {
			out = append(out, i.Tag.Tag)
		}
		return out
	}
	all := list("")
	assert.Equal(t, 7, all.All)
	assert.Equal(t, "finance", all.Items[0].Tag.Tag)
	assert.Equal(t, 3, all.Items[0].Count)
	assert.Equal(t, []Spelling{{Tag: "finance", Count: 2}, {Tag: "Finance", Count: 1}}, all.Items[0].Spellings)
	like := list("f.looks_like=yes")
	assert.Equal(t, []string{"Finanse"}, names(like), "a tag that differs by a number is another tag on purpose")
	assert.Equal(t, "finance", like.Items[0].LooksLike)
	assert.Equal(t, []string{"finance"}, names(list("f.many_ways=yes")))
	assert.Equal(t, 6, list("f.one_asset=yes").Total)
	assert.Equal(t, []string{"board pack"}, names(list("q=PACK")), "found in the middle of a tag")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/tags/remove", bytes.NewBufferString(`{"tags":["q3"]}`)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"undo":{"id":"`)
	assert.Empty(t, names(list("q=q3")))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/tags/count", bytes.NewBufferString(`{"tags":[]}`)))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// The tags are listed, counted and renamed with an asset whose tags are no list
// among them (#3763).
func TestRealDB_AnAssetWhoseTagsAreNoList(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	steps := undo.New(db)
	s := New(db).WithUndo(steps, undo.SignedIn())
	_, err := db.ExecContext(ctx, `ALTER TABLE portal_assets DROP CONSTRAINT portal_assets_tags_list`)
	require.NoError(t, err)
	tagged(t, db, "a", `["finance"]`)
	tagged(t, db, "none", `null`)
	n, err := s.Together(ctx, []string{"finance"})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	all, err := s.All(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	_, err = s.Apply(ctx, Retag{Sources: []string{"finance"}, Target: "money", By: boss}, time.Now())
	require.NoError(t, err)
	assert.JSONEq(t, `["money"]`, tagsOf(t, db, "a"))
	assert.Equal(t, `null`, tagsOf(t, db, "none"))
}
