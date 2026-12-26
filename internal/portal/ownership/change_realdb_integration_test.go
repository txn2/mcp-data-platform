//go:build integration

package ownership

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

const boss = "boss@example.com"

type world struct {
	db    *sql.DB
	mux   *http.ServeMux
	admin bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{db: testdb.New(t), mux: http.NewServeMux(), admin: true}
	steps := undo.New(w.db)
	svc := &Service{DB: w.db, Steps: steps, External: func(_ context.Context, email string) bool { return email == "guest@example.com" }}
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if !w.admin {
				rw.WriteHeader(http.StatusForbidden)
				return
			}
			h.ServeHTTP(rw, r)
		})
	}
	Register(w.mux, wrap, Admin{Service: svc, Author: func(*http.Request) string { return boss }, Trail: adminchange.Trail{Steps: steps, DB: w.db}})
	steps.Mount(w.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return boss }})
	for _, who := range []string{"ann", "lena", "guest", "gone", "never"} {
		w.run(t, `INSERT INTO users (email, first_name, no_access) VALUES ($1, $2, $3)`, who+"@example.com", who, who == "gone")
		if who != "never" {
			w.run(t, `INSERT INTO identity_subjects (address, subject) VALUES ($1, $2)`, who+"@example.com", "sub-"+who)
		}
	}
	return w
}

func (w *world) run(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := w.db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func (w *world) asset(t *testing.T, id, ownerID, email string) {
	t.Helper()
	w.run(t, `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, size_bytes)
		VALUES ($1, $2, $3, $1, 'text/csv', 'b', $1, 1)`, id, ownerID, email)
}

func (w *world) owner(t *testing.T, table, id string) string {
	t.Helper()
	var sub, email string
	require.NoError(t, w.db.QueryRowContext(context.Background(), `SELECT owner_id, owner_email FROM `+table+` WHERE id = $1`, id).Scan(&sub, &email))
	return sub + " " + email
}

func (w *world) shares(t *testing.T, id string) []string {
	t.Helper()
	rows, err := w.db.QueryContext(context.Background(), `SELECT COALESCE(shared_with_email, '') || ' ' || permission FROM portal_shares
		WHERE (asset_id = $1 OR collection_id = $1) AND NOT revoked ORDER BY 1`, id)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

func (w *world) post(t *testing.T, path, body string) (int, Answer) {
	t.Helper()
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewBufferString(body)))
	var out Answer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

const annEmail, lenaEmail = "ann@example.com", "lena@example.com"

func TestRealDB_AssetsGetANewOwner(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.asset(t, "left", "sub-gone", "gone@example.com")
	w.asset(t, "script", "script:daily", annEmail)
	w.asset(t, "hers", "sub-lena", lenaEmail)
	w.run(t, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('s1', 'a', 't1', 'ann@example.com', 'Lena@example.com', 'editor')`)

	code, out := w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a","left","script","hers","nowhere"],"email":"Lena@example.com"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a", "left", "script"}, out.Applied)
	require.Len(t, out.Skipped, 2)
	assert.Equal(t, "already has this owner", out.Skipped[0].Reason)
	assert.Equal(t, "the item no longer exists", out.Skipped[1].Reason)
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"))
	assert.Equal(t, "script:daily lena@example.com", w.owner(t, "portal_assets", "script"), "the script still finds its output")
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "a"), "the earlier owner can still open it, and the owner needs no share")
	assert.Empty(t, w.shares(t, "left"), "nobody who has left is kept")

	w.admin = false
	code, _ = w.post(t, "/api/v1/portal/undo/"+out.Undo.ID, "")
	assert.Equal(t, http.StatusForbidden, code, "who is no administrator any more takes nothing back")
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"))
	w.admin = true
	_, out = w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a"],"email":"ann@example.com","keep_access":false}`)
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Empty(t, w.shares(t, "a"))
	code, _ = w.post(t, "/api/v1/portal/undo/"+out.Undo.ID, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"))
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "a"), "the shares are as they were")
}

func TestRealDB_WhoCanBeAnOwner(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	for _, who := range []string{"never", "gone", "guest", "stranger", ""} {
		code, _ := w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a"],"email":"`+who+`@example.com"}`)
		assert.Equal(t, http.StatusBadRequest, code, who)
	}
	w.run(t, `INSERT INTO user_aliases (alias, email, added_by) VALUES ('l.ortiz@example.com', 'lena@example.com', 'boss@example.com')`)
	code, out := w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a"],"email":"l.ortiz@example.com"}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "a"))
	w.admin = false
	code, _ = w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a"],"email":"ann@example.com"}`)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.post(t, "/api/v1/admin/collections/owner", `{"ids":["a"],"email":"ann@example.com"}`)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestRealDB_ACollectionsNewOwnerViewsWhatIsInside(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.asset(t, "b", "sub-ann", annEmail)
	w.asset(t, "hers", "sub-lena", lenaEmail)
	w.run(t, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_user_id, permission) VALUES ('s1', 'b', 't1', 'ann@example.com', 'sub-lena', 'editor')`)
	w.run(t, `INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c', 'sub-ann', 'ann@example.com', 'Pack')`)
	w.run(t, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s', 'c', '', 0)`)
	w.run(t, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1', 's', 'a', 0), ('i2', 's', 'b', 1), ('i3', 's', 'hers', 2)`)

	_, out := w.post(t, "/api/v1/admin/collections/owner", `{"ids":["c"],"email":"lena@example.com"}`)
	assert.Equal(t, []string{"c"}, out.Applied)
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_collections", "c"))
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"), "the assets keep their owners")
	assert.Equal(t, []string{"lena@example.com viewer"}, w.shares(t, "a"))
	assert.Len(t, w.shares(t, "b"), 1, "what she could open already gets no second share")
	assert.Empty(t, w.shares(t, "hers"))
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "c"))

	code, _ := w.post(t, "/api/v1/portal/undo/"+out.Undo.ID, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_collections", "c"))
	assert.Empty(t, w.shares(t, "a"))
	assert.Empty(t, w.shares(t, "c"))
}

// An item whose earlier owner has another one under its key by now stays where
// it is; the others go back, and the answer says how many did not.
func TestRealDB_OneItemThatCannotGoBack(t *testing.T) {
	w := newWorld(t)
	for _, id := range []string{"a", "b", "c"} {
		w.asset(t, id, "sub-ann", annEmail)
		w.run(t, `UPDATE portal_assets SET idempotency_key = 'key-' || id WHERE id = $1`, id)
	}
	_, out := w.post(t, "/api/v1/admin/assets/owner", `{"ids":["a","b","c"],"email":"lena@example.com"}`)
	require.Len(t, out.Applied, 3)
	w.asset(t, "again", "sub-ann", annEmail)
	w.run(t, `UPDATE portal_assets SET idempotency_key = 'key-b' WHERE id = 'again'`)

	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"status":"ok","not_restored":1}`, rec.Body.String())
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "a"))
	assert.Equal(t, "sub-lena lena@example.com", w.owner(t, "portal_assets", "b"))
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "b"), "its shares stay as well")
	assert.Equal(t, "sub-ann ann@example.com", w.owner(t, "portal_assets", "c"))
}

// TestRealDB_AShareOfALinkIsNoShareOfTheirOwn: what somebody got by signing in
// on a link ends with the link, so an earlier owner who keeps access, and a new
// owner of a collection for what is inside, get a share beside it.
func TestRealDB_AShareOfALinkIsNoShareOfTheirOwn(t *testing.T) {
	w := newWorld(t)
	w.asset(t, "a", "sub-ann", annEmail)
	w.asset(t, "in", "sub-ann", annEmail)
	w.run(t, `INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c', 'sub-ann', $1, 'c')`, annEmail)
	w.run(t, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s', 'c', 's', 0)`)
	w.run(t, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i', 's', 'in', 0)`)
	w.run(t, `INSERT INTO portal_shares (id, asset_id, token, created_by) VALUES ('l1', 'a', 'l1', $1), ('l2', 'in', 'l2', $1)`, annEmail)
	w.run(t, `INSERT INTO portal_shares (id, collection_id, token, created_by) VALUES ('l3', 'c', 'l3', $1)`, annEmail)
	w.run(t, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, origin, from_link) VALUES
		('o1', 'a', 'o1', $1, $1, 'public_link_login', 'l1'), ('o2', 'in', 'o2', $1, $2, 'public_link_login', 'l2')`, annEmail, lenaEmail)
	w.run(t, `INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_email, origin, from_link) VALUES ('o3', 'c', 'o3', $1, $1, 'public_link_login', 'l3')`, annEmail)
	for _, kind := range []string{"assets", "collections"} {
		code, _ := w.post(t, "/api/v1/admin/"+kind+"/owner", `{"ids":["`+kind[:1]+`"],"email":"lena@example.com","keep_access":true}`)
		require.Equal(t, http.StatusOK, code, kind)
	}
	w.run(t, `UPDATE portal_shares SET revoked = TRUE WHERE id IN ('l1', 'l2', 'l3')`)
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "a"))
	assert.Equal(t, []string{"ann@example.com viewer"}, w.shares(t, "c"))
	assert.Equal(t, []string{"lena@example.com viewer"}, w.shares(t, "in"))
}
