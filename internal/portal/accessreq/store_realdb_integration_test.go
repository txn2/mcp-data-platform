//go:build integration

package accessreq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func end(status string) func(context.Context, undo.Execer, *Request) error {
	return func(_ context.Context, _ undo.Execer, r *Request) error {
		at := time.Now().UTC().Truncate(time.Microsecond)
		r.Status, r.DecidedBy, r.DecidedAt = status, "o", &at
		return nil
	}
}

// TestStoreRealDB holds the SQL to what the route tests' memory store keeps:
// one pending request per requester and item, MaxPerDay a day, an owner's
// list of live requests.
func TestStoreRealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := NewStore(db)
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('a1', 'o', 'Owner@Example.com', 'Totals', 'text/html', 'b', 'k'), ('a2', 'o', 'owner@example.com', 'Gone', 'text/html', 'b', 'k2')`,
		`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'a2'`,
		`INSERT INTO prompts (id, name, owner_email, scope) VALUES ('11111111-1111-1111-1111-111111111111', 'weekly', 'owner@example.com', 'personal')`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err)
	}
	base := Request{
		TargetType: TargetAsset, TargetID: "a1", RequesterID: "u1", RequesterEmail: "u1@example.com", Wanted: WantEdit,
		OwnerEmail: "before@example.com", ExpiresAt: time.Now().Add(time.Hour),
	}
	open := func(change func(*Request)) (*Request, bool, error) {
		r := base
		change(&r)
		return s.Open(ctx, r)
	}

	got, created, err := open(func(r *Request) { r.ID = "r1" })
	require.NoError(t, err)
	require.True(t, created)
	assert.Equal(t, WantEdit, got.Wanted)
	again, created, err := open(func(r *Request) { r.ID = "r2" })
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, got.ID, again.ID)
	for id, about := range map[string][2]string{
		"p1": {TargetPrompt, "11111111-1111-1111-1111-111111111111"}, "g1": {TargetAsset, "a2"},
		"q1": {TargetPortal, TargetPortal}, "s1": {TargetSection, "scratch_tables"},
	} {
		_, _, err := open(func(r *Request) {
			r.ID, r.TargetType, r.TargetID, r.OwnerEmail = id, about[0], about[1], "owner@example.com"
		})
		require.NoError(t, err, id)
	}

	list, total, err := s.ListForOwner(ctx, ListFilter{Owner: "owner@example.com", Limit: 50})
	require.NoError(t, err)
	names := map[string]string{}
	for _, r := range list {
		names[r.ID] = r.TargetName
		assert.Equal(t, r.ID == "g1", r.Gone, r.ID)
	}
	assert.Equal(t, map[string]string{"r1": "Totals", "p1": "weekly", "g1": ""}, names, "the owner of today, and nothing of the portal")
	assert.Equal(t, 3, total)
	list, total, err = s.ListForOwner(ctx, ListFilter{Owner: "someone@example.com", TargetType: TargetAsset, TargetID: "a1", Limit: 50})
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Zero(t, total)
	list, total, err = s.ListForOwner(ctx, ListFilter{All: true, Limit: 2})
	require.NoError(t, err)
	assert.Len(t, list, 2)
	assert.Equal(t, 5, total)
	for _, asker := range []ListFilter{{OwnerID: "u1"}, {Owner: "U1@example.com"}} {
		asker.All, asker.Limit = true, 50
		list, total, err = s.ListForOwner(ctx, asker)
		require.NoError(t, err)
		assert.Empty(t, list, "nobody is asked about their own request")
		assert.Zero(t, total)
	}
	list, _, err = s.ListForOwner(ctx, ListFilter{Limit: 50})
	require.NoError(t, err)
	assert.Empty(t, list, "a caller without an address owns nothing")

	_, err = s.Change(ctx, "r1", end(StatusDeclined))
	require.NoError(t, err)
	read, err := s.Get(ctx, "r1")
	require.NoError(t, err)
	assert.Equal(t, StatusDeclined, read.Status)
	assert.NotNil(t, read.DecidedAt)

	// One that ended without an answer does not keep its sender from asking.
	_, _, err = open(func(r *Request) { r.ID, r.ExpiresAt = "r3", time.Now().Add(-time.Minute) })
	require.NoError(t, err)
	before, err := s.Before(ctx, TargetAsset, "a1", "u1")
	require.NoError(t, err)
	assert.Nil(t, before.Pending)
	assert.Equal(t, 2, before.Today)
	require.NotNil(t, before.Last)
	assert.Equal(t, StatusExpired, before.Last.Status)
	_, created, err = open(func(r *Request) { r.ID = "r4" })
	require.NoError(t, err)
	require.True(t, created)
	_, err = s.Change(ctx, "r4", end(StatusWithdrawn))
	require.NoError(t, err)
	_, _, err = open(func(r *Request) { r.ID = "r5" })
	require.ErrorIs(t, err, ErrTooMany)
	_, err = s.Pending(ctx, TargetAsset, "a1", "u1")
	require.ErrorIs(t, err, ErrNotFound)
}

// TestAnswersAreTakenBack_RealDB runs approving, declining and taking back
// through the routes: an undo ends the share, and a request that was changed
// since stays as it is (#3306).
func TestAnswersAreTakenBack_RealDB(t *testing.T) {
	db := testdb.New(t)
	exec := func(q string, args ...any) {
		_, err := db.Exec(q, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'owner', 'owner@example.com', 'Totals', 'text/html', 'b', 'k')`)
	steps := undo.New(db)
	told := []string{}
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	store := NewStore(db)
	shares := 0
	Register(mux, pass, pass, Deps{
		Store: store, Steps: steps,
		Resolve: func(context.Context, string, string) (Target, error) {
			return Target{Name: "Totals", OwnerEmail: "owner@example.com"}, nil
		},
		CanOpen: func(context.Context, *access.User, string, string) bool { return false },
		CanEdit: func(context.Context, *access.User, string, string) bool { return false },
		Portal:  func(*access.User) (persona.PortalAccess, bool) { return persona.PortalAccess{}, true },
		IsAdmin: func(*access.User) bool { return false },
		MayGive: func(_ context.Context, u *access.User, _, _ string) bool { return u.UserID == "owner" },
		Share: func(ctx context.Context, on undo.Execer, by *access.User, r *Request) (string, error) {
			shares++
			share := "s" + string(rune('0'+shares))
			_, err := on.ExecContext(ctx, `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ($1, $2, $1, $3, $4, $5)`,
				share, r.TargetID, by.Email, r.RequesterEmail, r.Permission)
			return share, err
		},
		Unshare: func(ctx context.Context, on undo.Execer, id, permission, by string) (bool, error) {
			res, err := on.ExecContext(ctx, `UPDATE portal_shares SET revoked = TRUE, revoked_by = $3 WHERE id = $1 AND permission = $2 AND NOT revoked`, id, permission, by)
			require.NoError(t, err)
			n, err := res.RowsAffected()
			return n > 0, err
		},
		NotifyRequester: func(_ context.Context, r *Request, _ string) { told = append(told, r.Status) },
	})
	steps.Mount(mux, undo.Portal{SignedIn: pass, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	do := func(user, method, path, body string) (int, map[string]any) {
		r := httptest.NewRequestWithContext(access.ContextWithUser(context.Background(), &access.User{UserID: user, Email: user + "@example.com"}), method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	undoOf := func(out map[string]any) string {
		ticket, _ := out["undo"].(map[string]any)
		id, _ := ticket["id"].(string)
		require.NotEmpty(t, id)
		return "/api/v1/portal/undo/" + id
	}
	status := func(id string) string {
		r, err := store.Get(context.Background(), id)
		require.NoError(t, err)
		return r.Status
	}

	code, req := do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", `{"wanted":"editor"}`)
	require.Equal(t, http.StatusCreated, code)
	id, _ := req["id"].(string)
	const base = "/api/v1/portal/access-requests/"

	code, out := do("owner", http.MethodPost, base+id+"/approve", `{"permission":"viewer"}`)
	require.Equal(t, http.StatusOK, code, out)
	code, _ = do("reader", http.MethodPost, undoOf(out), "")
	assert.Equal(t, http.StatusNotFound, code, "only who answered takes it back")
	code, _ = do("owner", http.MethodPost, undoOf(out), "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, StatusPending, status(id))
	var live int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM portal_shares WHERE NOT revoked`).Scan(&live))
	assert.Zero(t, live, "the share ended with the answer")
	assert.Equal(t, []string{StatusApproved, StatusPending}, told)

	_, out = do("owner", http.MethodPost, base+id+"/approve", `{"permission":"viewer"}`)
	exec(`UPDATE portal_shares SET permission = 'editor' WHERE id = 's2'`)
	code, _ = do("owner", http.MethodPost, undoOf(out), "")
	assert.Equal(t, http.StatusConflict, code, "a share changed since stays")
	assert.Equal(t, StatusApproved, status(id))

	_, req = do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", "")
	id, _ = req["id"].(string)
	_, out = do("reader", http.MethodDelete, base+id, "")
	back := undoOf(out)
	_, req = do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", "")
	code, _ = do("reader", http.MethodPost, back, "")
	assert.Equal(t, http.StatusConflict, code, "they asked anew meanwhile")
	id, _ = req["id"].(string)
	_, out = do("reader", http.MethodDelete, base+id, "")
	code, _ = do("reader", http.MethodPost, undoOf(out), "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, StatusPending, status(id))
}
