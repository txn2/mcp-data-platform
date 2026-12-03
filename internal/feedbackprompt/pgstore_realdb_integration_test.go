//go:build integration

package feedbackprompt

// Real-Postgres proof that a session's record is shared by every replica
// (#2885): two middlewares over one database, a session's calls alternating
// between them as a round-robin proxy sends them, earn the pattern line once
// on the sixth similar call, the refusal sentence on the second refusal, and
// the gate sentence once; the sweep removes the records past their age.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

func TestSessionRecordIsSharedByReplicas_RealDB(t *testing.T) {
	allow(t, "analyst")
	db := testdb.New(t)
	ctx := context.Background()
	a, b := newHarness(t), newHarness(t)
	a.mw = Middleware(Options{Session: func(context.Context) string { return a.session }, Now: func() time.Time { return a.now }, Store: Shared(db)})
	b.mw = Middleware(Options{Session: func(context.Context) string { return b.session }, Now: func() time.Time { return a.now }, Store: Shared(db)})
	replicas := []*harness{a, b}
	b.n = 100 // distinct call references

	lines := 0
	for i := range 8 {
		h := replicas[i%2]
		a.now = a.now.Add(time.Second)
		text := h.text(h.run(ctx, "manage_asset", `{"action":"get","asset_id":"a`+string(rune('0'+i))+`"}`, ok("{}")))
		if strings.Contains(text, "Platform note: you made") {
			lines++
			if i != 5 {
				t.Errorf("the pattern line came on call %d, want the sixth", i+1)
			}
		}
	}
	if lines != 1 {
		t.Errorf("the pattern line was given %d times across the replicas, want once", lines)
	}

	a.session, b.session = "dps_refuse", "dps_refuse"
	if first := a.text(a.run(ctx, "manage_asset", `{}`, refuse("not_found"))); strings.Contains(first, "topic=platform") {
		t.Errorf("the first refusal carried the sentence: %s", first)
	}
	if second := b.text(b.run(ctx, "manage_table", `{}`, refuse("no_filter"))); !strings.Contains(second, "report it the first time") {
		t.Errorf("the second refusal, on the other replica, lacked the sentence: %s", second)
	}

	gate := func() string {
		pc := &middleware.PlatformContext{SessionID: "dps_gate", PersonaName: "analyst"}
		return Gate(middleware.WithPlatformContext(ctx, pc))
	}
	if gate() == "" || gate() != "" {
		t.Error("the gate sentence is not given exactly once in a session")
	}

	store := NewPostgres(db)
	var calls int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM feedback_prompt_calls`).Scan(&calls); err != nil || calls < 10 {
		t.Fatalf("calls recorded = %d (%v)", calls, err)
	}
	// The calls are stamped by the harness's clock, the prompts by the database's.
	if n, err := store.Sweep(ctx, a.now.Add(-time.Hour)); err != nil || n != 0 {
		t.Errorf("a sweep of records older than an hour removed %d (%v), want none", n, err)
	}
	if n, err := store.Sweep(ctx, time.Now().Add(time.Hour)); err != nil || n < int64(calls) {
		t.Errorf("a sweep of every record removed %d of %d calls (%v)", n, calls, err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM feedback_prompt_calls`).Scan(&left); err != nil || left != 0 {
		t.Errorf("calls left after the sweep = %d (%v)", left, err)
	}
}
