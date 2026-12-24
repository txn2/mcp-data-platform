package thumbworker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// dueWork is the due-set half of a fake store (#2084): what its sweep and
// clear return, and how often each was asked.
type dueWork struct {
	dueMu    sync.Mutex
	sweepN   int64
	sweepErr error
	clears   []int64
	clearErr error
	swept    int
	cleared  int
}

func (d *dueWork) sweep() (int64, error) {
	d.dueMu.Lock()
	defer d.dueMu.Unlock()
	d.swept++
	return d.sweepN, d.sweepErr
}

func (d *dueWork) clear() (int64, error) {
	d.dueMu.Lock()
	defer d.dueMu.Unlock()
	d.cleared++
	if d.clearErr != nil {
		return 0, d.clearErr
	}
	if len(d.clears) == 0 {
		return 0, nil
	}
	n := d.clears[0]
	d.clears = d.clears[1:]
	return n, nil
}

func (d *dueWork) counts() (swept, cleared int) {
	d.dueMu.Lock()
	defer d.dueMu.Unlock()
	return d.swept, d.cleared
}

func (d *dueWork) SweepThumbnailWork(context.Context, int) (int64, error) { return d.sweep() }
func (d *dueWork) ClearThumbnailWork(context.Context, int, int) (int64, error) {
	return d.clear()
}
func (d *dueWork) SweepCollectionThumbnailWork(context.Context) (int64, error) { return d.sweep() }
func (d *dueWork) ClearCollectionThumbnailWork(context.Context, int) (int64, error) {
	return d.clear()
}

// A pass clears every kind's settled rows, a batch at a time until one comes
// back short, before it claims (#2853): a due set holding thousands of files
// no tile is owed for is emptied in one pass rather than re-read by a claim
// per thousand rows. A kind whose clear fails stops there and is logged.
func TestPass_ClearsEverySettledRowBeforeItClaims(t *testing.T) {
	assets := &fakeAssets{clears: []int64{clearBatch, clearBatch, 3}}
	res := &fakeResources{clears: []int64{5}}
	colls := &fakeCollections{clearErr: errors.New("db down")}
	w := New(Tuning{}, Deps{Drawer: &fakeDrawer{}, Assets: assets, Resources: res, Collections: colls})

	if w.pass(context.Background()) {
		t.Error("a pass that cleared every settled row and claimed nothing reported work")
	}
	for name, tc := range map[string]struct {
		d    *dueWork
		want int
	}{"assets": {&assets.dueWork, 3}, "resources": {&res.dueWork, 1}, "collections": {&colls.dueWork, 1}} {
		if _, cleared := tc.d.counts(); cleared != tc.want {
			t.Errorf("%s were cleared %d times in one pass, want %d", name, cleared, tc.want)
		}
	}
}

// A pass stops clearing at maxClearRounds full batches, and reports work so
// the worker comes straight back for the rest rather than waiting a poll.
func TestPass_StopsClearingAtTheBoundAndComesBack(t *testing.T) {
	clears := make([]int64, maxClearRounds+1)
	for i := range clears {
		clears[i] = clearBatch
	}
	res := &fakeResources{clears: clears}
	w := New(Tuning{}, Deps{Drawer: &fakeDrawer{}, Resources: res})

	if !w.pass(context.Background()) {
		t.Error("a pass that stopped on a full batch reported no work")
	}
	if _, cleared := res.counts(); cleared != maxClearRounds {
		t.Errorf("resources were cleared %d times in one pass, want %d", cleared, maxClearRounds)
	}
}

// clearClock is a clock a clear moves on by how long it takes.
type clearClock struct {
	fakeResources
	at   time.Time
	took time.Duration
}

func (c *clearClock) ClearThumbnailWork(ctx context.Context, renderer, limit int) (int64, error) {
	c.at = c.at.Add(c.took)
	return c.fakeResources.ClearThumbnailWork(ctx, renderer, limit)
}

// A clear that found the due set settled is not repeated before every claim
// (#3564): it read every due row, so the next waits as many times as long as it
// took. The wait ends, so a row that settles later still leaves; one that is
// owed a tile is claimed on every pass; and a kind that filled a batch is read
// again at once.
func TestPass_RestsAClearInProportionToWhatItCost(t *testing.T) {
	for name, tc := range map[string]struct{ took, rest time.Duration }{
		"a long backlog":       {time.Second, clearRest * time.Second},
		"past the bound":       {time.Minute, maxClearRest},
		"a clear that is free": {0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			res := &clearClock{at: time.Unix(1000, 0), took: tc.took}
			w := New(Tuning{}, Deps{Drawer: &fakeDrawer{}, Resources: res})
			w.now = func() time.Time { return res.at }
			cleared := func() int { _, n := res.counts(); return n }

			w.pass(context.Background())
			if cleared() != 1 {
				t.Fatalf("the first pass cleared %d times, want 1", cleared())
			}
			ended := res.at
			if tc.rest > 0 {
				res.at = ended.Add(tc.rest - 1)
				w.pass(context.Background())
				if cleared() != 1 {
					t.Error("cleared again before the rest was over")
				}
			}
			res.at = ended.Add(tc.rest)
			w.pass(context.Background())
			if cleared() != 2 {
				t.Errorf("cleared %d times once the rest was over, want 2", cleared())
			}
		})
	}
}

// Kinds rest apart, and a drain that stopped on a full batch does not rest.
func TestPass_AFullDrainDoesNotRest(t *testing.T) {
	clears := make([]int64, maxClearRounds+1)
	for i := range clears {
		clears[i] = clearBatch
	}
	res := &clearClock{clears: clears, at: time.Unix(1000, 0), took: time.Second}
	assets := &fakeAssets{}
	w := New(Tuning{}, Deps{Drawer: &fakeDrawer{}, Assets: assets, Resources: res})
	w.now = func() time.Time { return res.at }
	w.pass(context.Background())
	w.pass(context.Background())
	if _, n := res.counts(); n != maxClearRounds+2 {
		t.Errorf("resources were cleared %d times over two passes, want %d", n, maxClearRounds+2)
	}
	if _, n := assets.counts(); n != 2 {
		t.Errorf("assets were cleared %d times, want 2: their clear cost nothing", n)
	}
}

// A context ended between batches stops the drain after the batch in hand.
func TestDrainDue_StopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	more, err := drainDue(ctx, func(context.Context) (int64, error) {
		calls++
		cancel()
		return clearBatch, nil
	})
	if err != nil || !more || calls != 1 {
		t.Errorf("drainDue = (%v, %v) after %d calls, want (true, nil) after 1", more, err, calls)
	}
}

// Each kind is swept once when the worker starts, before its first pass, and
// a sweep that fails is logged rather than stopping the worker.
func TestWorker_SweepsEachKindOnceAtStart(t *testing.T) {
	claimed := make(chan struct{}, 4)
	assets := &fakeAssets{dueWork: dueWork{sweepN: 12}}
	res := &fakeResources{dueWork: dueWork{sweepErr: errors.New("db down")}}
	colls := &signalingCollections{fakeCollections: fakeCollections{}, claimed: claimed}
	w := New(Tuning{Poll: time.Hour}, Deps{Drawer: &fakeDrawer{}, Assets: assets, Resources: res, Collections: colls})
	w.Start(context.Background())
	awaitClaim(t, claimed)
	w.Stop()
	for name, d := range map[string]*dueWork{"assets": &assets.dueWork, "resources": &res.dueWork, "collections": &colls.dueWork} {
		if swept, _ := d.counts(); swept != 1 {
			t.Errorf("%s were swept %d times, want once", name, swept)
		}
	}
}

// A row becoming due wakes an idle worker for a pass at once, however long
// its poll (#2084).
func TestWorker_NotifyWakesAnIdleWorker(t *testing.T) {
	claimed := make(chan struct{}, 4)
	colls := &signalingCollections{claimed: claimed}
	w := New(Tuning{Poll: time.Hour}, Deps{Drawer: &fakeDrawer{}, Assets: &fakeAssets{}, Collections: colls})
	w.Start(context.Background())
	defer w.Stop()
	awaitClaim(t, claimed) // the first pass runs at start
	w.Notify()
	w.Notify() // a second signal while one is pending is dropped, not blocked on
	awaitClaim(t, claimed)
}

// An idle worker's wait doubles from the configured poll to a minute, or to
// the poll when that is longer.
func TestNextIdle(t *testing.T) {
	for _, tc := range []struct{ wait, poll, want time.Duration }{
		{5 * time.Second, 5 * time.Second, 10 * time.Second},
		{40 * time.Second, 5 * time.Second, time.Minute},
		{time.Minute, 5 * time.Second, time.Minute},
		{2 * time.Minute, 2 * time.Minute, 2 * time.Minute},
	} {
		if got := nextIdle(tc.wait, tc.poll); got != tc.want {
			t.Errorf("nextIdle(%v, %v) = %v, want %v", tc.wait, tc.poll, got, tc.want)
		}
	}
}

// signalingCollections reports every claim on claimed.
type signalingCollections struct {
	fakeCollections
	claimed chan struct{}
}

func (s *signalingCollections) ClaimCollectionThumbnailWork(context.Context, time.Duration, int) ([]portaldomain.CollectionThumbnailWork, error) {
	s.claimed <- struct{}{}
	return nil, nil
}

func awaitClaim(t *testing.T, claimed <-chan struct{}) {
	t.Helper()
	select {
	case <-claimed:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker made no pass")
	}
}

// A second signal while one is waiting is dropped rather than blocked on.
func TestNotify_ASecondSignalIsDropped(t *testing.T) {
	w := New(Tuning{}, Deps{Drawer: &fakeDrawer{}})
	w.Notify()
	w.Notify()
	if len(w.wake) != 1 {
		t.Errorf("%d signals waiting, want one", len(w.wake))
	}
}

// A worker given a database it cannot listen on still works, polling.
func TestWorker_AListenerThatCannotConnectLeavesThePoll(t *testing.T) {
	claimed := make(chan struct{}, 4)
	w := New(Tuning{Poll: time.Hour}, Deps{
		Drawer: &fakeDrawer{}, Collections: &signalingCollections{claimed: claimed},
		DSN: "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1",
	})
	w.Start(context.Background())
	awaitClaim(t, claimed)
	w.Stop()
}
