package integration

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

const aHost, bHost = "a.example.com", "b.example.com"

// said is an answer of the script.
func said(status, message string) map[string]any {
	return map[string]any{"status": status, "message": message}
}

// waitingWorld is a world whose script has just answered for the first time,
// and whose service and store read one clock.
func waitingWorld(t *testing.T, first map[string]any) (world, *time.Time) {
	t.Helper()
	w := fixture()
	clock := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w.mem.at = func() time.Time { return clock }
	w.svc.now = w.mem.at
	_, err := w.svc.Bind(t.Context(), admin, BindRequest{Operation: OpSiteRouting, ScriptID: "s1", Approve: true, Version: 7})
	require.NoError(t, err)
	require.NoError(t, w.svc.Pass(t.Context()))
	require.Len(t, w.mem.started, 1)
	w.answer(t, first)
	return w, &clock
}

// answer ends the run in flight with what the script returned.
func (w world) answer(t *testing.T, result map[string]any) {
	t.Helper()
	w.mem.finishRun(t, script.RunStatusSucceeded, result, "")
	require.NoError(t, w.svc.Pass(t.Context()))
}

// askedAt passes every half minute, as a replica does, until the script is
// asked again, and is how long that took. The script answers at once.
func (w world) askedAt(t *testing.T, clock *time.Time, within time.Duration) time.Duration {
	t.Helper()
	runs, from := len(w.mem.started), *clock
	for clock.Sub(from) < within {
		*clock = clock.Add(30 * time.Second)
		require.NoError(t, w.svc.Pass(t.Context()))
		if len(w.mem.started) > runs {
			return clock.Sub(from)
		}
	}
	t.Fatalf("the script was not asked again within %s", within)
	return 0
}

// TestPass_AsksAgainWhileAnItemWaits holds #3746: a script that answers
// pending is asked again after a minute, then after as long as it has waited,
// never later than the timer and never in between, until it answers ready;
// after that only the timer asks.
func TestPass_AsksAgainWhileAnItemWaits(t *testing.T) {
	waits := map[string]any{aHost: said(StatusPending, "Waiting for the certificate"), bHost: said(StatusReady, "routed")}
	w, clock := waitingWorld(t, waits)
	began := *clock
	var told []string
	w.svc.Ready = func(op, key string) { told = append(told, op+" "+key) }

	const asks = 7
	took := make([]time.Duration, 0, asks)
	for range asks {
		took = append(took, w.askedAt(t, clock, DefaultInterval*time.Second))
		assert.Equal(t, ReasonTimer, w.mem.started[len(w.mem.started)-1].Reason)
		w.answer(t, waits)
	}
	assert.Equal(t, []time.Duration{time.Minute, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute}, took)

	got, err := w.svc.Statuses(t.Context(), OpSiteRouting, []string{aHost, bHost, "new.example.com"}, false)
	require.NoError(t, err)
	assert.Equal(t, StatusPending, got[aHost].Status)
	assert.Equal(t, "Waiting for the certificate", got[aHost].Message)
	assert.Equal(t, began, *got[aHost].PendingSince, "since the first time it said so")
	assert.False(t, got[aHost].Overdue)
	assert.Nil(t, got[bHost].PendingSince)
	assert.Nil(t, got["new.example.com"].PendingSince, "one the script was never asked about waits for nothing yet")
	assert.Empty(t, told)

	w.askedAt(t, clock, DefaultInterval*time.Second)
	w.answer(t, map[string]any{aHost: said(StatusReady, "routed"), bHost: said(StatusReady, "routed")})
	assert.Equal(t, []string{OpSiteRouting + " " + aHost}, told, "only the one that was not ready before")
	got, err = w.svc.Statuses(t.Context(), OpSiteRouting, []string{aHost}, false)
	require.NoError(t, err)
	assert.Equal(t, StatusReady, got[aHost].Status)
	assert.Nil(t, got[aHost].PendingSince)
	assert.Equal(t, DefaultInterval*time.Second, w.askedAt(t, clock, time.Hour))
}

// TestPass_AWaitOverAnHourIsAProblem: after an hour the item is overdue, with
// its last message, wherever it is read.
func TestPass_AWaitOverAnHourIsAProblem(t *testing.T) {
	w, clock := waitingWorld(t, map[string]any{aHost: said(StatusPending, "one"), bHost: said(StatusFailed, "no DNS")})
	*clock = clock.Add(59 * time.Minute)
	require.NoError(t, w.svc.Pass(t.Context()))
	w.answer(t, map[string]any{aHost: said(StatusPending, "two"), bHost: said(StatusFailed, "no DNS")})
	read := func() StoredItem {
		all, err := w.svc.Overview(t.Context())
		require.NoError(t, err)
		got, err := w.svc.Statuses(t.Context(), OpSiteRouting, []string{aHost}, false)
		require.NoError(t, err)
		it := all[0].Items[0]
		assert.Equal(t, it.Overdue, got[aHost].Overdue)
		assert.Equal(t, it.PendingSince, got[aHost].PendingSince)
		assert.Equal(t, 1, all[0].Counts[StatusPending], "it stays counted as pending")
		return it
	}
	assert.False(t, read().Overdue)
	*clock = clock.Add(2 * time.Minute)
	it := read()
	assert.True(t, it.Overdue)
	assert.Equal(t, "two", it.Message)
}

// TestPass_AWaitingScriptIsNotAskedWithoutEnd: a script that leaves the
// waiting item out of its answers, one that fails and one that lost its
// approval are asked no more often than one that repeats itself.
func TestPass_AWaitingScriptIsNotAskedWithoutEnd(t *testing.T) {
	w, clock := waitingWorld(t, map[string]any{aHost: said(StatusPending, "")})
	runs := func(hours int) int {
		before := len(w.mem.started) + len(w.mem.refusals)
		for range hours * 120 {
			*clock = clock.Add(30 * time.Second)
			require.NoError(t, w.svc.Pass(t.Context()))
			if w.mem.bindings[OpSiteRouting].CurrentRunID != "" {
				w.answer(t, map[string]any{})
			}
		}
		return len(w.mem.started) + len(w.mem.refusals) - before
	}
	assert.LessOrEqual(t, runs(1), 8)
	assert.Equal(t, 4, runs(1), "as often as the timer")
	w.apr.runAs = nil
	assert.Equal(t, 4, runs(1))
	assert.NotEmpty(t, w.mem.refusals)
}

// TestPass_AFailedRunDoesNotBeginTheWaitAgain: the run of a script that failed
// is a failure as before, asked again by the timer, and an item that still
// waits after it has waited since the beginning.
func TestPass_AFailedRunDoesNotBeginTheWaitAgain(t *testing.T) {
	waits := map[string]any{aHost: said(StatusPending, "Waiting for the certificate"), bHost: said(StatusReady, "")}
	w, clock := waitingWorld(t, waits)
	began := *clock
	w.askedAt(t, clock, time.Minute)
	w.mem.finishRun(t, script.RunStatusFailed, nil, "timed out")
	require.NoError(t, w.svc.Pass(t.Context()))
	got, err := w.svc.Statuses(t.Context(), OpSiteRouting, []string{aHost}, false)
	require.NoError(t, err)
	assert.Equal(t, StatusFailed, got[aHost].Status)
	assert.Nil(t, got[aHost].PendingSince)
	assert.False(t, got[aHost].Overdue)

	assert.Equal(t, DefaultInterval*time.Second, w.askedAt(t, clock, time.Hour))
	w.answer(t, waits)
	got, err = w.svc.Statuses(t.Context(), OpSiteRouting, []string{aHost}, false)
	require.NoError(t, err)
	assert.Equal(t, began, *got[aHost].PendingSince)
}

// TestAskAgainAt_IsNeverLaterThanTheTimer: an interval of a minute, and items
// that began to wait at different times.
func TestAskAgainAt_IsNeverLaterThanTheTimer(t *testing.T) {
	ended := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	since := func(d time.Duration) StoredItem {
		return StoredItem{Status: StatusPending, PendingSince: new(ended.Add(-d))}
	}
	b := &Binding{IntervalSeconds: 900, LastFinishedAt: &ended}
	for name, c := range map[string]struct {
		items    []StoredItem
		interval int
		want     time.Duration
	}{
		"the first answer":           {[]StoredItem{since(0)}, 900, time.Minute},
		"as long as it waited":       {[]StoredItem{since(5 * time.Minute)}, 900, 5 * time.Minute},
		"no later than the timer":    {[]StoredItem{since(5 * time.Hour)}, 900, 15 * time.Minute},
		"a timer of a minute":        {[]StoredItem{since(5 * time.Hour)}, 60, time.Minute},
		"the newest decides":         {[]StoredItem{since(5 * time.Hour), since(2 * time.Minute)}, 900, 2 * time.Minute},
		"one being removed does not": {[]StoredItem{since(5 * time.Hour), {Status: StatusPending, PendingSince: &ended, Removing: true}}, 900, 15 * time.Minute},
	} {
		b.IntervalSeconds = c.interval
		at, ok := askAgainAt(c.items, b)
		assert.True(t, ok, name)
		assert.Equal(t, c.want, at.Sub(ended), name)
	}
	_, ok := askAgainAt([]StoredItem{{Status: StatusPending}, {Status: StatusReady}, {Status: StatusFailed, PendingSince: &ended}}, b)
	assert.False(t, ok, "nothing the script said is not ready yet")
	b.LastFinishedAt = nil
	_, ok = askAgainAt([]StoredItem{since(0)}, b)
	assert.False(t, ok)
}
