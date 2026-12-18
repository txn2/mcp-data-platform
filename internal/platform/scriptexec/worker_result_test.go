package scriptexec

import (
	"context"
	"database/sql/driver"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// flakyRuns is the queue with a database that refuses the first result writes.
type flakyRuns struct {
	*fakeRuns
	refusals []error
	tries    int
}

func (f *flakyRuns) Finish(ctx context.Context, lease script.RunLease, res script.RunResult) error {
	f.tries++
	if f.tries <= len(f.refusals) {
		return f.refusals[f.tries-1]
	}
	return f.fakeRuns.Finish(ctx, lease, res)
}

var errSwitchover = fmt.Errorf("finish script run: %w", &pq.Error{Code: "57P03"})

// TestWorker_ARefusedResultWriteIsRepeated is #3177: a run whose result meets
// a database that is briefly unavailable ends succeeded on its first attempt,
// executed once, and is reported on while the write is repeated.
func TestWorker_ARefusedResultWriteIsRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, runs, exec := newTestWorker(t, nil, succeeded)
		flaky := &flakyRuns{fakeRuns: runs, refusals: []error{errSwitchover, driver.ErrBadConn, errSwitchover}}
		w.cfg.runs = flaky

		drainAll(w)

		require.Len(t, runs.results(), 1)
		got, err := runs.GetRun(t.Context(), runs.queue[0].ID)
		require.NoError(t, err)
		assert.Equal(t, script.RunStatusSucceeded, got.Status)
		assert.Equal(t, 1, got.Attempt)
		assert.Zero(t, got.Reclaims)
		assert.Equal(t, 1, exec.called)
		assert.Len(t, runs.reports, 3, "a run whose write is repeated goes on reporting")
	})
}

// TestWorker_AStoppingWorkerReleasesARunItCouldNotRecord: the repeats end with
// the shutdown's reserve, and the run goes back on the queue rather than
// waiting out its lease.
func TestWorker_AStoppingWorkerReleasesARunItCouldNotRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, runs, _ := newTestWorker(t, nil, succeeded)
		refusals := make([]error, 1000)
		for i := range refusals {
			refusals[i] = errSwitchover
		}
		w.cfg.runs = &flakyRuns{fakeRuns: runs, refusals: refusals}
		run, err := runs.Claim(t.Context(), w.id, w.cfg.lease, 2)
		require.NoError(t, err)

		time.AfterFunc(5*time.Second, w.cancelRun)
		start := time.Now()
		assert.False(t, w.resolve(run, succeeded))

		assert.LessOrEqual(t, time.Since(start), 5*time.Second+releaseReserve)
		assert.Empty(t, runs.results())
		assert.Len(t, runs.retried, 1, "the run is released")
	})
}

// TestWorker_ALostLeaseIsNotReleased: another worker decided the run, so a
// stopping worker neither repeats its result nor requeues it.
func TestWorker_ALostLeaseIsNotReleased(t *testing.T) {
	w, runs, _ := newTestWorker(t, nil, succeeded)
	flaky := &flakyRuns{fakeRuns: runs, refusals: []error{script.ErrLeaseLost}}
	w.cfg.runs = flaky
	run, err := runs.Claim(t.Context(), w.id, w.cfg.lease, 2)
	require.NoError(t, err)
	w.cancelRun()

	assert.False(t, w.resolve(run, succeeded))
	assert.Equal(t, 1, flaky.tries)
	assert.Empty(t, runs.retried)
}
