//go:build integration

package undo_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

func take(t *testing.T, s *undo.Steps, id, by string) int {
	t.Helper()
	mux := http.NewServeMux()
	s.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return by }})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/portal/undo/"+id, http.NoBody))
	return w.Code
}

func TestAChangeIsTakenBackOnceByWhoMadeIt_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := undo.New(db)
	var restored []string
	answer := error(nil)
	s.Register("status", undo.SignedIn(), undo.TheirOwn, func(_ context.Context, by, subject string, before json.RawMessage) error {
		var was string
		require.NoError(t, json.Unmarshal(before, &was))
		if answer == nil {
			restored = append(restored, by+" "+subject+" "+was)
		}
		return answer
	})
	keep := func() string {
		ticket, err := s.Keep(ctx, db, undo.Step{Kind: "status", Subject: "a1", By: "Dana@Example.com", Before: "draft"})
		require.NoError(t, err)
		return ticket.ID
	}

	id := keep()
	assert.Equal(t, http.StatusUnauthorized, take(t, s, id, ""))
	assert.Equal(t, http.StatusNotFound, take(t, s, id, "sam@example.com"), "somebody else's change")
	assert.Empty(t, restored)
	assert.Equal(t, http.StatusOK, take(t, s, id, "dana@example.com"))
	assert.Equal(t, http.StatusNotFound, take(t, s, id, "dana@example.com"), "once")
	assert.Equal(t, []string{"dana@example.com a1 draft"}, restored)

	id = keep()
	answer = errors.New("the database is away")
	assert.Equal(t, http.StatusInternalServerError, take(t, s, id, "dana@example.com"))
	answer = nil
	assert.Equal(t, http.StatusOK, take(t, s, id, "dana@example.com"), "a failed try can be made again")

	id = keep()
	answer = undo.ErrChanged
	assert.Equal(t, http.StatusConflict, take(t, s, id, "dana@example.com"))
	answer = nil
	assert.Equal(t, http.StatusNotFound, take(t, s, id, "dana@example.com"))

	id = keep()
	_, err := db.Exec(`UPDATE undo_steps SET expires_at = NOW() - INTERVAL '1 second' WHERE id = $1`, id)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, take(t, s, id, "dana@example.com"), "after ten minutes")
	keep()
	var left int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM undo_steps WHERE id = $1`, id).Scan(&left))
	assert.Zero(t, left, "what is over is removed")
}

// Who may not do now what the step does changes nothing, and the step stays.
func TestWhoMayDoItNowTakesItBack_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := undo.New(db)
	restored := 0
	var kept error
	restore := func(context.Context, string, string, json.RawMessage) error {
		if kept != nil {
			return fmt.Errorf("taking it back: %w", kept)
		}
		restored++
		return nil
	}
	assert.Panics(t, func() { s.Register("open", undo.SignedIn(), nil, restore) }, "a kind says who may take it back")
	assert.Panics(t, func() { s.Register("open", undo.SignedIn(), undo.TheirOwn, nil) })
	assert.Panics(t, func() { s.Register("open", undo.Door{}, undo.TheirOwn, restore) }, "and the route that makes it")
	allowed := false
	s.Register("behind", undo.Behind(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allowed || r.Header.Get("X-Who") != "dana" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}), undo.TheirOwn, restore)
	assert.Panics(t, func() { s.Register("behind", undo.SignedIn(), undo.TheirOwn, restore) }, "no second one takes its place")
	assert.Equal(t, []string{"behind"}, s.Kinds())
	ticket, err := s.Keep(ctx, db, undo.Step{Kind: "behind", Subject: "a", By: "dana", Before: 1})
	require.NoError(t, err)
	mux := http.NewServeMux()
	s.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return "dana" }})
	ask := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/portal/undo/"+ticket.ID, http.NoBody)
		r.Header.Set("X-Who", "dana")
		mux.ServeHTTP(w, r)
		return w
	}
	refused := ask()
	assert.Equal(t, http.StatusForbidden, refused.Code)
	assert.Contains(t, refused.Body.String(), "not allowed to do this any more")
	require.ErrorIs(t, s.Take(ctx, ticket.ID, "dana"), undo.ErrNotAllowed, "nobody asked by a request")
	assert.Zero(t, restored)
	allowed = true
	kept = &people.RefusalError{Message: "Somebody has to stay an administrator."}
	refused = ask()
	assert.Equal(t, http.StatusConflict, refused.Code)
	assert.Contains(t, refused.Body.String(), "Somebody has to stay an administrator.", "the rule that keeps it is named")
	kept = nil
	assert.Equal(t, http.StatusOK, ask().Code, "the step was not used up")
	assert.Equal(t, 1, restored)
	assert.ErrorIs(t, undo.TheirOwn(ctx, "", "", nil), undo.ErrNotAllowed)
}

// A change to many of which some were put back says how many are left, and
// only those are tried again.
func TestAPartIsTakenBackAgain_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := undo.New(db)
	var tried []string
	var answer error
	s.Register("many", undo.SignedIn(), undo.TheirOwn, func(_ context.Context, _, _ string, before json.RawMessage) error {
		tried = append(tried, string(before))
		return answer
	})
	s2 := http.NewServeMux()
	s.Mount(s2, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return "dana" }})
	ticket, err := s.Keep(ctx, db, undo.Step{Kind: "many", Subject: "a", By: "dana", Before: []int{1, 2, 3}})
	require.NoError(t, err)
	ask := func() string {
		w := httptest.NewRecorder()
		s2.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/portal/undo/"+ticket.ID, http.NoBody))
		return w.Body.String()
	}
	answer = &undo.PartError{Left: 1, Again: true, Rest: []int{3}}
	assert.JSONEq(t, `{"status":"ok","not_restored":1,"again":true}`, ask())
	answer = &undo.PartError{Left: 1}
	assert.JSONEq(t, `{"status":"ok","not_restored":1}`, ask())
	assert.Equal(t, []string{"[1, 2, 3]", "[3]"}, tried)
	assert.Contains(t, ask(), "can no longer be undone")
}

// A step is kept with its change or not at all.
func TestAStepGoesWithItsChange_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := undo.New(db)
	s.Register("status", undo.SignedIn(), undo.TheirOwn, func(context.Context, string, string, json.RawMessage) error { return nil })
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{})
	require.NoError(t, err)
	ticket, err := s.Keep(context.Background(), tx, undo.Step{Kind: "status", Subject: "a", By: "d"})
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	assert.ErrorIs(t, s.Take(context.Background(), ticket.ID, "d"), undo.ErrNotThere)
	_, err = s.Keep(context.Background(), db, undo.Step{Kind: "other", Subject: "a", By: "d"})
	require.ErrorContains(t, err, `nothing restores a "other"`)
}

// A change is taken back by whoever may make it now: the gate of the portal is
// asked about the route that makes it, for each kind, and what it puts on the
// request is there for the restore. Each try is recorded once.
func TestTheRouteThatMakesAChangeGuardsItsWayBack_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := undo.New(db)
	type level struct{}
	var seen []any
	restore := func(ctx context.Context, _, _ string, _ json.RawMessage) error {
		seen = append(seen, ctx.Value(level{}))
		return nil
	}
	s.Register("theirs", undo.Route(http.MethodDelete, "/api/v1/portal/threads/{id}"), undo.TheirOwn, restore)
	s.Register("asked", undo.SignedIn(), undo.TheirOwn, restore)
	s.Register("own-entry", undo.SignedIn(), undo.TheirOwn, func(ctx context.Context, _, _ string, _ json.RawMessage) error {
		undo.Recorded(ctx)
		return nil
	})
	on := false
	var asked []string
	var tried []undo.Taken
	mux := http.NewServeMux()
	s.Mount(mux, undo.Portal{
		SignedIn: undotest.Open, Who: func(*http.Request) string { return "dana" },
		Gate: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked = append(asked, r.Method+" "+r.URL.Path)
				if on {
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), level{}, "write")))
				}
			})
		},
		Record: func(_ context.Context, t undo.Taken) { tried = append(tried, t) },
	})
	take := func(kind string) func() int {
		ticket, err := s.Keep(ctx, db, undo.Step{Kind: kind, Subject: "a", By: "dana", Before: 1})
		require.NoError(t, err)
		return func() int {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/portal/undo/"+ticket.ID, http.NoBody))
			return w.Code
		}
	}
	theirs := take("theirs")
	assert.Equal(t, http.StatusForbidden, theirs())
	assert.Empty(t, seen, "nothing changed")
	assert.Equal(t, http.StatusOK, take("asked")(), "without a persona")
	on = true
	assert.Equal(t, http.StatusOK, theirs(), "the step was not used up")
	assert.Equal(t, http.StatusOK, take("own-entry")())
	assert.Equal(t, []any{nil, "write"}, seen)
	assert.Equal(t, []string{"DELETE /api/v1/portal/threads/{id}", "DELETE /api/v1/portal/threads/{id}"}, asked)
	require.Len(t, tried, 3, "what a restore records itself is not recorded again")
	assert.Equal(t, undo.Taken{By: "dana", Kind: "theirs", Subject: "a", Err: tried[0].Err}, tried[0])
	require.EqualError(t, tried[0].Err, undo.ErrNotAllowed.Error())
	assert.NoError(t, tried[2].Err)
}
