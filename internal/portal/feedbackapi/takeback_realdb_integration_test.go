//go:build integration

package feedbackapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// takeback is the feedback routes and the way back over a database, asked by
// one person at a time. ben and cleo can open the asset, which olga owns.
type takeback struct {
	db    *sql.DB
	store threads.ThreadStore
	mux   *http.ServeMux
	as    *access.User
}

var (
	olga = &access.User{UserID: realdbThreadOwner, Email: "owner@example.com"}
	ben  = &access.User{UserID: "ben", Email: "ben@example.com"}
	cleo = &access.User{UserID: "cleo", Email: "cleo@example.com"}
)

func newTakeback(t *testing.T) *takeback {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	s := &takeback{db: db, store: threads.NewPostgresThreadStore(db), mux: http.NewServeMux(), as: ben}
	seedAsset(t, db, "sales", realdbThreadOwner)
	shares := portalstore.NewPostgresShareStore(db)
	for _, u := range []*access.User{ben, cleo} {
		require.NoError(t, shares.Insert(ctx, &portaldomain.Share{
			ID: "to-" + u.UserID, AssetID: "sales", Token: "t-" + u.UserID, SharedWithEmail: u.Email, CreatedBy: olga.Email, Permission: portaldomain.PermissionViewer,
		}))
	}
	signed := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(access.ContextWithUser(r.Context(), s.as)))
		})
	}
	steps := undo.New(db)
	inner := http.NewServeMux()
	assets := portalstore.NewPostgresAssetStore(db, nil)
	New(Config{
		Assets: assets, Shares: shares, Threads: s.store, Undo: Undo{Steps: steps, DB: db},
		Access: access.New(access.Config{Assets: assets, Shares: shares, AdminRoles: []string{"admin"}}),
	}).Register(inner)
	steps.Mount(s.mux, undo.Portal{SignedIn: signed, Gate: undotest.Open, Who: func(*http.Request) string { return s.as.Email }})
	s.mux.Handle("/", signed(inner))
	return s
}

// ask sends a request as somebody, and returns the step that takes it back.
func (s *takeback) ask(t *testing.T, as *access.User, method, path, body string) (code int, step string) {
	t.Helper()
	s.as = as
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/portal/"+path, strings.NewReader(body)))
	var out struct{ Undo *undo.Ticket }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Undo != nil {
		step = "undo/" + out.Undo.ID
	}
	return w.Code, step
}

// say makes a thread of ben's with a reply of cleo's.
func (s *takeback) say(t *testing.T, id string) {
	t.Helper()
	ctx := context.Background()
	_, err := s.store.CreateThread(ctx, threads.Thread{
		ID: id, Kind: threads.ThreadKindCorrection, TargetType: portaldomain.TargetTypeAsset, AssetID: "sales", AuthorID: ben.UserID, AuthorEmail: ben.Email,
	}, threads.ThreadEvent{ID: id + "-first", ThreadID: id, EventType: threads.EventTypeComment, AuthorID: ben.UserID, AuthorEmail: ben.Email, Body: "March is missing"})
	require.NoError(t, err)
	_, err = s.store.AppendEvent(ctx, threads.ThreadEvent{
		ID: id + "-reply", ThreadID: id, EventType: threads.EventTypeComment, AuthorID: cleo.UserID, AuthorEmail: cleo.Email, Body: "It is there now",
	})
	require.NoError(t, err)
}

// text is what a message says now, "" while it is deleted.
func (s *takeback) text(t *testing.T, thread, event string) string {
	t.Helper()
	got, err := s.store.(threads.EventEditor).GetEvent(context.Background(), thread, event)
	require.NoError(t, err)
	return got.Body
}

func TestADeletedMessageComesBack_RealDB(t *testing.T) {
	s := newTakeback(t)
	s.say(t, "one")

	code, step := s.ask(t, cleo, http.MethodDelete, "threads/one/events/one-reply", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, step)
	assert.Empty(t, s.text(t, "one", "one-reply"))
	code, _ = s.ask(t, ben, http.MethodPost, step, "")
	assert.GreaterOrEqual(t, code, 400, "only who deleted it brings it back")
	assert.Empty(t, s.text(t, "one", "one-reply"))
	code, _ = s.ask(t, cleo, http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "It is there now", s.text(t, "one", "one-reply"))

	// The owner deletes what somebody said about their asset, and can bring it
	// back while the asset is theirs.
	code, step = s.ask(t, olga, http.MethodDelete, "threads/one/events/one-reply", "")
	require.Equal(t, http.StatusOK, code)
	s.run(t, `UPDATE portal_assets SET owner_id = 'dana', owner_email = 'dana@example.com' WHERE id = 'sales'`)
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	assert.Equal(t, http.StatusForbidden, code)
	assert.Empty(t, s.text(t, "one", "one-reply"))
	s.run(t, `UPDATE portal_assets SET owner_id = $1, owner_email = 'owner@example.com' WHERE id = 'sales'`, realdbThreadOwner)
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "It is there now", s.text(t, "one", "one-reply"))

	// Whoever can no longer open the asset brings nothing back.
	code, step = s.ask(t, cleo, http.MethodDelete, "threads/one/events/one-reply", "")
	require.Equal(t, http.StatusOK, code)
	s.run(t, `UPDATE portal_shares SET revoked = TRUE WHERE id = 'to-cleo'`)
	code, _ = s.ask(t, cleo, http.MethodPost, step, "")
	assert.Equal(t, http.StatusForbidden, code)
	assert.Empty(t, s.text(t, "one", "one-reply"))
}

func (s *takeback) run(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func TestADeletedThreadComesBack_RealDB(t *testing.T) {
	s := newTakeback(t)
	s.say(t, "one")
	code, step := s.ask(t, ben, http.MethodDelete, "threads/one", "")
	require.Less(t, code, 300)
	require.NotEmpty(t, step)
	_, err := s.store.GetThread(context.Background(), "one")
	require.Error(t, err)
	code, _ = s.ask(t, ben, http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	got, err := s.store.GetThread(context.Background(), "one")
	require.NoError(t, err)
	assert.Equal(t, threads.ThreadStatusAnswered, got.Status, "as cleo's reply left it")
	assert.Equal(t, "It is there now", s.text(t, "one", "one-reply"))
}

func TestAStatusIsTakenBack_RealDB(t *testing.T) {
	s := newTakeback(t)
	s.say(t, "one")
	status := func() string {
		got, err := s.store.GetThread(context.Background(), "one")
		require.NoError(t, err)
		return got.Status
	}
	code, step := s.ask(t, olga, http.MethodPatch, "threads/one", `{"status":"acknowledged"}`)
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, step)
	require.Equal(t, threads.ThreadStatusAcknowledged, status())
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, threads.ThreadStatusAnswered, status(), "as it was before")

	// Somebody answered since: the status stays.
	code, step = s.ask(t, olga, http.MethodPatch, "threads/one", `{"status":"acknowledged"}`)
	require.Equal(t, http.StatusOK, code)
	_, err := s.store.AppendEvent(context.Background(), threads.ThreadEvent{ID: "later", ThreadID: "one", EventType: threads.EventTypeComment, AuthorID: ben.UserID, AuthorEmail: ben.Email, Body: "Thanks"})
	require.NoError(t, err)
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, threads.ThreadStatusAcknowledged, status())

	// The thread itself is gone.
	s.say(t, "two")
	code, step = s.ask(t, olga, http.MethodPatch, "threads/two", `{"status":"acknowledged"}`)
	require.Equal(t, http.StatusOK, code)
	code, _ = s.ask(t, ben, http.MethodDelete, "threads/two", "")
	require.Less(t, code, 300)
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	assert.Equal(t, http.StatusConflict, code)
}

// The owner asks who wrote the thread whether it is
// fixed, and each takes back their own part.
func TestWhetherItIsFixed_RealDB(t *testing.T) {
	s := newTakeback(t)
	s.say(t, "one")
	state := func() string {
		got, err := s.store.GetThread(context.Background(), "one")
		require.NoError(t, err)
		return got.ValidationState
	}
	before := state()
	code, step := s.ask(t, olga, http.MethodPost, "threads/one/validation-request", `{}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, threads.ValidationStatePending, state())
	code, _ = s.ask(t, olga, http.MethodPost, step, "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, before, state())

	_, _ = s.ask(t, olga, http.MethodPost, "threads/one/validation-request", `{}`)
	code, _ = s.ask(t, ben, http.MethodPost, "threads/one/validation", `{"result":"perhaps"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = s.ask(t, ben, http.MethodPost, "threads/one/validation", `{"result":"disputed","reason":"`+strings.Repeat("x", threads.MaxMessage+1)+`"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	code, step = s.ask(t, ben, http.MethodPost, "threads/one/validation", `{"result":"validated"}`)
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, step)
	assert.Equal(t, threads.ValidationStateValidated, state())
	code, _ = s.ask(t, ben, http.MethodPost, "threads/one/validation", `{"result":"validated"}`)
	assert.Equal(t, http.StatusConflict, code, "nobody waits for an answer any longer")
	code, _ = s.ask(t, ben, http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, threads.ValidationStatePending, state(), "the question is open again")
}
