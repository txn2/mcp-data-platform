//go:build integration

package holding

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

var ctx = context.Background()

func exec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(ctx, statement, args...)
	require.NoError(t, err)
}

// requests is a database with a waiting request of each kind.
func requests(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	ask(t, db)
	return NewStore(db), db
}

func ask(t *testing.T, db *sql.DB) {
	t.Helper()
	exec(t, db, `INSERT INTO approval_requests (id, subject_kind, purpose, requester_email, source_sha256, version, call_tool, call_connection, calls_asked)
		VALUES ('apr_1', 'call', 'call_allowance', 'sam@example.com', 'x', 0, 'api_invoke_endpoint', 'mail', 1)`)
	exec(t, db, `INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, owner_email, message, wanted, expires_at)
		VALUES ('ar_1', 'portal', '', 'u-sam', 'sam@example.com', '', '', 'viewer', NOW() + INTERVAL '30 days')`)
}

var kinds = map[string]string{KindApproval: "apr_1", KindAccessRequest: "ar_1"}

// TestStoreRealDB_OneOfTwoGetsIt: of the people who change a request at the
// same moment, one is written, whichever replica each asks.
func TestStoreRealDB_OneOfTwoGetsIt(t *testing.T) {
	s, db := requests(t)
	for kind, id := range kinds {
		var made atomic.Int32
		var all sync.WaitGroup
		for _, who := range []string{"Ann@example.com", "bea@example.com", "cho@example.com", "dev@example.com"} {
			all.Go(func() {
				ok, err := NewStore(db).Change(ctx, kind, id, 0, Change{What: ChangeTaken, Holder: who, By: who})
				assert.NoError(t, err)
				if ok {
					made.Add(1)
				}
			})
		}
		all.Wait()
		assert.EqualValues(t, 1, made.Load(), kind)
		states, err := s.States(ctx, kind, []string{id, "none"})
		require.NoError(t, err)
		require.Len(t, states, 1)
		assert.Equal(t, 1, states[id].Seq)
		held, err := s.Held(ctx, kind, states[id].Holder)
		require.NoError(t, err)
		assert.Equal(t, []string{id}, held)
	}
}

// TestStoreRealDB_Changes: the last change says whose it is, all are kept with
// who made them, and what somebody gave away is no longer theirs.
func TestStoreRealDB_Changes(t *testing.T) {
	s, _ := requests(t)
	change := func(seq int, c Change) {
		t.Helper()
		ok, err := s.Change(ctx, KindApproval, "apr_1", seq, c)
		require.NoError(t, err)
		require.True(t, ok)
	}
	change(0, Change{What: ChangeTaken, Holder: "Bea@example.com", By: "Bea@example.com"})
	change(1, Change{What: ChangeHanded, Holder: "ann@example.com", Note: "You know this site.", By: "Bea@example.com"})
	held, err := s.Held(ctx, KindApproval, "bea@example.com")
	require.NoError(t, err)
	assert.Empty(t, held)
	held, err = s.Held(ctx, KindApproval, "ANN@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"apr_1"}, held)
	change(2, Change{What: ChangePutBack, By: "ann@example.com"})
	states, err := s.States(ctx, KindApproval, []string{"apr_1"})
	require.NoError(t, err)
	assert.Equal(t, State{Seq: 3, Why: ChangePutBack, By: "ann@example.com", At: states["apr_1"].At, Reminded: map[string]time.Time{}}, states["apr_1"])

	log, err := s.History(ctx, KindApproval, "apr_1")
	require.NoError(t, err)
	require.Len(t, log, 3)
	assert.Equal(t, []string{ChangeTaken, ChangeHanded, ChangePutBack}, []string{log[0].What, log[1].What, log[2].What})
	assert.Equal(t, "You know this site.", log[1].Note)
	assert.Equal(t, "Bea@example.com", log[1].By)
	assert.WithinDuration(t, time.Now(), log[2].At, time.Minute)
}

// TestStoreRealDB_EndedRequests: nobody takes or is reminded of a request that
// was answered, taken back or ran out, and its changes go with it.
func TestStoreRealDB_EndedRequests(t *testing.T) {
	s, db := requests(t)
	refused := func(why, kind string) {
		t.Helper()
		id := kinds[kind]
		ok, err := s.Change(ctx, kind, id, 1, Change{What: ChangeTaken, Holder: "ann@example.com", By: "ann@example.com"})
		require.NoError(t, err)
		assert.False(t, ok, why)
		ok, err = s.Remind(ctx, kind, id, "ann@example.com", "bea@example.com")
		require.NoError(t, err)
		assert.False(t, ok, why)
		ok, err = s.RemindOnce(ctx, kind, id, "ann@example.com")
		require.NoError(t, err)
		assert.False(t, ok, why)
	}
	for kind, id := range kinds {
		ok, err := s.Change(ctx, kind, id, 0, Change{What: ChangeTaken, Holder: "bea@example.com", By: "bea@example.com"})
		require.NoError(t, err)
		require.True(t, ok)
	}
	exec(t, db, `UPDATE approval_requests SET expires_at = NOW() - INTERVAL '1 minute'`)
	refused("ran out", KindApproval)
	exec(t, db, `UPDATE approval_requests SET expires_at = NULL, status = 'approved'`)
	refused("decided", KindApproval)
	exec(t, db, `UPDATE access_requests SET expires_at = NOW() - INTERVAL '1 minute'`)
	refused("ran out", KindAccessRequest)
	exec(t, db, `UPDATE access_requests SET expires_at = NOW() + INTERVAL '1 day', status = 'withdrawn'`)
	refused("withdrawn", KindAccessRequest)

	exec(t, db, `DELETE FROM approval_requests`)
	exec(t, db, `DELETE FROM access_requests`)
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM waiting_holder_changes`).Scan(&left))
	assert.Zero(t, left)
}

// TestStoreRealDB_Reminders: the platform reminds a person of a request once,
// also when every replica tries at the same moment; by hand they are reminded
// once in 24 hours, the platform's reminder counted; one that reached nobody is
// given back.
func TestStoreRealDB_Reminders(t *testing.T) {
	s, db := requests(t)
	const ann = "ann@example.com"
	once := func(id string) bool {
		ok, err := NewStore(db).RemindOnce(ctx, KindApproval, id, ann)
		assert.NoError(t, err)
		return ok
	}
	byHand := func() bool {
		ok, err := s.Remind(ctx, KindApproval, "apr_1", "Ann@example.com", "bea@example.com")
		require.NoError(t, err)
		return ok
	}
	var sent atomic.Int32
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() {
			if once("apr_1") {
				sent.Add(1)
			}
		})
	}
	all.Wait()
	assert.EqualValues(t, 1, sent.Load())
	assert.False(t, byHand(), "they were reminded just now")
	age := func(hours int) {
		exec(t, db, `UPDATE waiting_reminders SET reminded_at = NOW() - make_interval(hours => $1)`, hours)
	}
	age(23)
	assert.False(t, byHand())
	age(24)
	assert.True(t, byHand())
	assert.False(t, byHand())
	assert.False(t, once("apr_1"), "the platform reminds once")

	require.NoError(t, s.Forget(ctx, KindApproval, "apr_1", ann, false))
	assert.False(t, once("apr_1"), "the reminder by hand reached nobody, the platform's did")
	assert.True(t, byHand())
	require.NoError(t, s.Forget(ctx, KindApproval, "apr_1", ann, true))
	assert.True(t, once("apr_1"))
	states, err := s.States(ctx, KindApproval, []string{"apr_1"})
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), states["apr_1"].Reminded[ann], time.Minute)
	assert.Zero(t, states["apr_1"].Seq, "being reminded makes it nobody's by hand")
}

// TestStoreRealDB_Stops: who has a request is never told from a database that
// stopped, and a change that was not kept says so; of a kind nobody takes there
// is nothing.
func TestStoreRealDB_Stops(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	ask(t, db)
	down, stops := testdb.Stopping(t, dsn)
	s := NewStore(down)
	for kind, id := range kinds {
		stops.EachRead(t, kind, func() error {
			_, states := s.States(ctx, kind, []string{id})
			_, held := s.Held(ctx, kind, "lena@example.com")
			_, history := s.History(ctx, kind, id)
			_, changed := s.Change(ctx, kind, id, 0, Change{What: ChangeTaken, Holder: "lena@example.com", By: "lena@example.com"})
			_, reminded := s.Remind(ctx, kind, id, "lena@example.com", "sam@example.com")
			_, once := s.RemindOnce(ctx, kind, id, "lena@example.com")
			return errors.Join(states, held, history, changed, reminded, once, s.Forget(ctx, kind, id, "lena@example.com", true))
		})
	}
	const other = "invoice"
	states, err := s.States(ctx, other, []string{"i1"})
	require.NoError(t, err)
	assert.Empty(t, states)
	history, err := s.History(ctx, other, "i1")
	require.NoError(t, err)
	assert.Empty(t, history)
	held, err := s.Held(ctx, other, "lena@example.com")
	require.NoError(t, err)
	assert.Empty(t, held)
	_, changed := s.Change(ctx, other, "i1", 0, Change{})
	_, reminded := s.Remind(ctx, other, "i1", "lena@example.com", "")
	_, once := s.RemindOnce(ctx, other, "i1", "lena@example.com")
	for _, err := range []error{changed, reminded, once, s.Forget(ctx, other, "i1", "lena@example.com", false)} {
		require.ErrorIs(t, err, errKind)
	}
}
