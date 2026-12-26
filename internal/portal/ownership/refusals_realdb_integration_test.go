//go:build integration

package ownership

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

const ownerPath = "/api/v1/admin/assets/owner"

// say sends a request and answers its status and its words.
func (w *world) say(path, body string) (int, string) {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewBufferString(body)))
	return rec.Code, rec.Body.String()
}

// TestRealDB_ARequestThatNamesNothing: a request that cannot be read, or names
// no item or too many, changes nothing and says why.
func TestRealDB_ARequestThatNamesNothing(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	ids := `"a"` + strings.Repeat(`,"a"`, bulkroute.MaxItems)
	for body, want := range map[string]string{
		`{"ids":`:                      "invalid request body",
		`{"email":"lena@example.com"}`: fmt.Sprintf("ids names from 1 to %d items", bulkroute.MaxItems),
		`{"ids":[` + ids + `],"email":"lena@example.com"}`: fmt.Sprintf("ids names from 1 to %d items", bulkroute.MaxItems),
		`{"ids":["a"],"email":"never@example.com"}`:        ErrNobody.Error(),
	} {
		code, said := w.say(ownerPath, body)
		assert.Equal(t, http.StatusBadRequest, code, want)
		assert.Contains(t, said, want)
	}
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"))
}

// TestRealDB_OneItemThatCannotBeGiven: an item that would clash with one of the
// new owner's, and one whose change failed, are named with the reason, and the
// others change hands.
func TestRealDB_OneItemThatCannotBeGiven(t *testing.T) {
	w := newWorld(t)
	for _, id := range []string{"a", "clash", "stuck", "z"} {
		w.asset(t, id, "sub-ann", annEmail)
	}
	w.asset(t, "hers", "sub-lena", lenaEmail)
	w.run(t, `UPDATE portal_assets SET idempotency_key = 'weekly' WHERE id IN ('clash', 'hers')`)
	w.run(t, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'secret relation'; END $$`)
	w.run(t, `CREATE TRIGGER refuse BEFORE UPDATE ON portal_assets FOR EACH ROW WHEN (OLD.id = 'stuck') EXECUTE FUNCTION refuse()`)

	code, out := w.post(t, ownerPath, `{"ids":["a","clash","stuck","z"],"email":"lena@example.com"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a", "z"}, out.Applied)
	assert.Equal(t, []bulkroute.Skipped{
		{ID: "clash", Reason: "the new owner already has an asset with the same key"},
		{ID: "stuck", Reason: "the owner could not be changed; try again"},
	}, out.Skipped)
	for _, id := range []string{"clash", "stuck"} {
		assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", id))
		assert.Empty(t, w.shares(t, id), "a refused change leaves no share behind")
	}
}

// TestRealDB_AChangeWithoutAWayBack: the owner changed, so the answer says so,
// and offers no undo that would not work.
func TestRealDB_AChangeWithoutAWayBack(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.run(t, `ALTER TABLE undo_steps RENAME TO undo_gone`)
	code, out := w.post(t, ownerPath, `{"ids":["a"],"email":"lena@example.com"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Nil(t, out.Undo)
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"))
}

// TestRealDB_WhoTheNewOwnerIsCannotBeRead: that is a failure and not the word
// that the person cannot own anything.
func TestRealDB_WhoTheNewOwnerIsCannotBeRead(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.run(t, `ALTER TABLE identity_subjects RENAME TO subjects_gone`)
	code, said := w.say(ownerPath, `{"ids":["a"],"email":"lena@example.com"}`)
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Contains(t, said, "some owners could not be changed; check the list")
	assert.NotContains(t, said, "identity_subjects")
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"))
}

// TestRealDB_ARequestThatEndedChangesNoMore: an ended request is an error, not
// a list of items that could not be changed.
func TestRealDB_ARequestThatEndedChangesNoMore(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, back, err := (&Service{DB: w.db}).Change(ctx, Asset, Request{IDs: []string{"a"}}, Person{Email: lenaEmail, Subject: "sub-lena"}, boss)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, back)
	assert.Empty(t, out.Applied)
	assert.Empty(t, out.Skipped)
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"))
}

// TestRealDB_NothingLeftToGiveBack: when every item has yet another owner or is
// deleted by now, an undo changes nothing and says so.
func TestRealDB_NothingLeftToGiveBack(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.asset(t, "b", "sub-ann", annEmail)
	_, first := w.post(t, ownerPath, `{"ids":["a","b"],"email":"lena@example.com"}`)
	require.Len(t, first.Applied, 2)
	w.run(t, `UPDATE users SET no_access = FALSE WHERE email = 'gone@example.com'`)
	_, second := w.post(t, ownerPath, `{"ids":["a"],"email":"gone@example.com"}`)
	require.Len(t, second.Applied, 1)
	w.run(t, `UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'b'`)

	code, said := w.say("/api/v1/portal/undo/"+first.Undo.ID, "")
	assert.Equal(t, http.StatusConflict, code, said)
	assert.Equal(t, "sub-gone gone@example.com", w.owner(t, "portal_assets", "a"))
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "b"))
	assert.Equal(t, []string{"ann@example.com viewer", "lena@example.com viewer"}, w.shares(t, "a"), "the shares of both changes stay")
}

// TestRealDB_WhatAnOwnerIs: who has left is told from who signs in, by any of
// their addresses, and an API key from both, in the words of the filter.
func TestRealDB_WhatAnOwnerIs(t *testing.T) {
	w := newWorld(t)
	w.run(t, `INSERT INTO user_aliases (alias, email, added_by) VALUES ('g.one@example.com', 'gone@example.com', $1)`, boss)
	w.asset(t, "stays", "sub-ann", annEmail)
	w.asset(t, "unknown", "sub-x", "stranger@example.com")
	w.asset(t, "left", "sub-gone", "Gone@example.com")
	w.asset(t, "alias", "sub-gone", "g.one@example.com")
	w.asset(t, "key", "apikey:etl", "gone@example.com")
	for id, want := range map[string]string{
		"stays": "Owner is active", "unknown": "Owner is active", "left": "Owner is no longer active", "alias": "Owner is no longer active", "key": "Owned by an API key",
	} {
		v := make([]listquery.Value, 1)
		require.NoError(t, w.db.QueryRowContext(context.Background(), `SELECT `+State("a")+` FROM portal_assets a WHERE a.id = $1`, id).Scan(&v[0].Value))
		Labels(v)
		assert.Equal(t, want, v[0].Label, id)
	}
}

// TestRealDB_AnOwnerAndTheSharesChangeTogether: when a share cannot be written
// or ended the item keeps its owner, on the way there and on the way back, and
// the way back can be tried again.
func TestRealDB_AnOwnerAndTheSharesChangeTogether(t *testing.T) {
	for _, op := range []string{"INSERT", "UPDATE"} {
		w := newWorld(t)
		w.asset(t, "in", "sub-ann", annEmail)
		w.run(t, `INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c', 'sub-ann', $1, 'Pack')`, annEmail)
		w.run(t, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s', 'c', '', 0)`)
		w.run(t, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i', 's', 'in', 0)`)
		w.run(t, `INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_email, permission) VALUES ('s1', 'c', 't1', $1, $2, 'editor')`, annEmail, lenaEmail)
		w.run(t, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'secret relation'; END $$`)
		w.run(t, `CREATE TRIGGER refuse BEFORE `+op+` ON portal_shares FOR EACH ROW EXECUTE FUNCTION refuse()`)
		for _, keep := range []string{"true", "false"} {
			code, out := w.post(t, "/api/v1/admin/collections/owner", `{"ids":["c"],"email":"lena@example.com","keep_access":`+keep+`}`)
			require.Equal(t, http.StatusOK, code)
			assert.Equal(t, []bulkroute.Skipped{{ID: "c", Reason: "the owner could not be changed; try again"}}, out.Skipped, op)
			assert.Nil(t, out.Undo, op)
			assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_collections", "c"), op)
			assert.Equal(t, []string{"lena@example.com editor"}, w.shares(t, "c"), op)
		}
	}
	for _, op := range []string{"DELETE", "UPDATE"} {
		w := newWorld(t)
		w.asset(t, "a", "sub-ann", annEmail)
		w.run(t, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('s1', 'a', 't1', $1, $2, 'editor')`, annEmail, lenaEmail)
		_, out := w.post(t, ownerPath, `{"ids":["a"],"email":"lena@example.com"}`)
		require.NotNil(t, out.Undo)
		w.run(t, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'secret relation'; END $$`)
		w.run(t, `CREATE TRIGGER refuse BEFORE `+op+` ON portal_shares FOR EACH ROW EXECUTE FUNCTION refuse()`)
		code, said := w.say("/api/v1/portal/undo/"+out.Undo.ID, "")
		assert.Equal(t, http.StatusInternalServerError, code, op)
		assert.NotContains(t, said, "secret", op)
		assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"), op)
		assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "a"), op)
		w.run(t, `DROP TRIGGER refuse ON portal_shares`)
		code, said = w.say("/api/v1/portal/undo/"+out.Undo.ID, "")
		assert.Equal(t, http.StatusOK, code, said)
		assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"), op)
		assert.Equal(t, []string{"lena@example.com editor"}, w.shares(t, "a"), op)
	}
}
