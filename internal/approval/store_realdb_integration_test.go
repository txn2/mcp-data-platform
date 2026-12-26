//go:build integration

package approval

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const realForm = "def form_spec(req):\n    return {}\n\ndef form_submit(req, values):\n    return None\n"

// TestRealDB_TheQueueOnPostgres is the queue on a migrated database: one
// request waits per version, a decision is made once, the highest approved
// version is what the binding stamp reads, and the request goes with its
// script.
func TestRealDB_TheQueueOnPostgres(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "intake", Source: realForm, OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	sc.Source, sc.Version = realForm+"# two\n", sc.Version+1
	require.NoError(t, scripts.UpdateWithVersion(ctx, sc, script.Author{Email: "jane@example.com"}))

	svc := &Service{Store: NewPostgresStore(db), Scripts: scripts, IsForm: func(string) bool { return true }}
	jane, admin := Actor{Email: "jane@example.com"}, Actor{Email: "admin@example.com", Admin: true}
	r1, err := svc.Submit(ctx, jane, Submit{Script: "intake", Version: 1, Reason: "launch"})
	require.NoError(t, err)
	_, err = svc.Submit(ctx, jane, Submit{Script: sc.ID, Version: 1})
	require.Error(t, err, "one request waits per version")
	got, err := svc.Get(ctx, jane, r1.ID)
	require.NoError(t, err)
	assert.Equal(t, "intake", got.ScriptName)
	assert.Equal(t, StatusPending, got.Status)

	bindings := epstore.New(db)
	require.NoError(t, bindings.Set(ctx, &epbinding.Binding{
		ScriptID: sc.ID, Name: "intake", Methods: []string{"GET", "POST"}, AuthMode: epbinding.AuthPublic,
		TimeoutSeconds: 10, MaxMemoryBytes: 64 << 20, MaxBodyBytes: 1 << 20, RateLimit: 600, CallerRateLimit: 120, Enabled: true,
		CheckedMethods: []string{}, Callers: []string{}, AllowedOrigins: []string{},
	}))
	st, err := bindings.Stamp(ctx, "intake")
	require.NoError(t, err)
	assert.Zero(t, st.ApprovedVersion, "nothing approved yet")

	decided, err := svc.Decide(ctx, admin, r1.ID, DecisionApprove, "fine")
	require.NoError(t, err)
	assert.Equal(t, StatusApproved, decided.Status)
	require.NotNil(t, decided.DecidedAt)
	_, err = svc.Decide(ctx, admin, r1.ID, DecisionDeny, "")
	require.ErrorIs(t, err, ErrDecided)
	st, err = bindings.Stamp(ctx, "intake")
	require.NoError(t, err)
	assert.Equal(t, 1, st.ApprovedVersion, "the stamp reads the approved version")

	r2, err := svc.Submit(ctx, jane, Submit{Script: "intake", Version: 2})
	require.NoError(t, err)
	assert.Equal(t, 1, r2.Changes.ApprovedVersion)
	assert.Equal(t, 1, r2.Changes.Added)
	require.NoError(t, svc.RecordSelfApproval(ctx, admin, sc, 2))
	assert.Equal(t, 2, svc.Approved(ctx, sc.ID, PurposeFormPublic))
	self, err := svc.Get(ctx, admin, r2.ID)
	require.NoError(t, err)
	assert.True(t, self.SelfApproved, "the waiting request is the one an administrator's binding decided")

	mine, err := svc.List(ctx, jane, Filter{Status: StatusApproved, ScriptID: sc.ID, Limit: 10})
	require.NoError(t, err)
	assert.Len(t, mine, 2)

	// #2725: the recent decisions, most recently decided first, under the
	// reader's own reach; a time after both decisions lists none.
	recent, err := svc.List(ctx, jane, Filter{DecidedSince: decided.DecidedAt.Add(-time.Minute), Limit: 10})
	require.NoError(t, err)
	require.Len(t, recent, 2)
	assert.Equal(t, r2.ID, recent[0].ID, "the request decided last comes first")
	none, err := svc.List(ctx, jane, Filter{DecidedSince: time.Now().Add(time.Hour), Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, none)
	other, err := svc.List(ctx, Actor{Email: "bob@example.com"}, Filter{DecidedSince: decided.DecidedAt.Add(-time.Minute), Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, other, "a reader who may not read a request does not see it decided")

	_, err = scripts.Delete(ctx, sc.ID)
	require.NoError(t, err)
	all, err := svc.List(ctx, admin, Filter{ScriptID: sc.ID})
	require.NoError(t, err)
	assert.Empty(t, all, "a request goes with its script")
}

// TestRealDB_UnapprovedCode reads whose code nobody approved from the versions
// and the requests themselves (#3584).
func TestRealDB_UnapprovedCode(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	const jane, boss = "jane@example.com", "admin@example.com"
	code := func(n string) string { return "def main():\n    \"\"\"Doc.\"\"\"\n    return " + n + "\n" }
	sc := &script.Script{Name: "guard", Source: code("1"), OwnerEmail: jane, Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: jane}))
	save := func(source, words, by string) int {
		t.Helper()
		sc.Source, sc.Description = source, words
		require.NoError(t, scripts.UpdateWithVersion(ctx, sc, script.Author{Email: by}))
		return sc.Version
	}
	st := NewPostgresStore(db)
	svc := &Service{Store: st, Scripts: scripts}
	admin := Actor{Email: boss, Admin: true, Roles: []string{"admin"}}
	unapproved := func(version int) []Lines {
		t.Helper()
		out, err := st.Unapproved(ctx, sc.ID, version, "Admin@Example.com")
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, []Lines{{1, jane}}, unapproved(1), "nothing is approved: it is all somebody else's")
	require.NoError(t, svc.ApproveForHandlers(ctx, admin, sc, 1))
	assert.Empty(t, unapproved(1))

	v2 := save(code("1"), "Only the words changed.", jane)
	v3 := save(code("3"), "", boss)
	assert.Empty(t, unapproved(v2))
	assert.Empty(t, unapproved(v3), "their own code, on top of words alone")
	require.NoError(t, svc.ApproveForHandlers(ctx, admin, sc, v3))

	v4 := save(code("4"), "", jane)
	v5 := save(code("5"), "", boss)
	assert.Equal(t, []Lines{{v4, jane}}, unapproved(v5))
	v6 := save(code("6"), "", boss)
	assert.Equal(t, []Lines{{v4, jane}}, unapproved(v6), "the version between was the administrator's and waits too")
	assert.Empty(t, unapproved(save(code("3"), "", boss)), "the approved code again")

	require.NoError(t, svc.ApproveForHandlers(ctx, admin, sc, v6))
	v8 := save(code("4"), "", boss)
	assert.Equal(t, []Lines{{v4, jane}}, unapproved(v8), "code brought back stays its author's")
	v9 := save(code("9"), "", boss)
	assert.Equal(t, []Lines{{v4, jane}}, unapproved(v9), "and so do the lines on top of it")
	require.NoError(t, svc.ApproveForHandlers(ctx, admin, sc, v8))
	assert.Empty(t, unapproved(v9), "until somebody approves it")

	out, err := svc.HandlerVersionSaved(ctx, Actor{Email: jane}, sc, v9, 0)
	require.NoError(t, err)
	assert.False(t, out.Approved)
	assert.Equal(t, v8, out.RunningVersion)
}
