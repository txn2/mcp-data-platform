package scriptexec

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorker_ClaimsNothingBeforeThePlatformIsReady: a run queued before the
// platform finished starting is not claimed while it is starting (#2982); a
// worker stopped before then never claimed at all.
func TestWorker_ClaimsNothingBeforeThePlatformIsReady(t *testing.T) {
	w, runs, exec := newTestWorker(t, nil, succeeded)
	w.cfg.ready = make(chan struct{})
	ctx := context.Background()
	w.Start(ctx)
	w.Notify()
	w.Stop(ctx)
	runs.mu.Lock()
	claims := runs.claims
	runs.mu.Unlock()
	assert.Zero(t, claims, "a worker whose platform never finished starting claims no run")
	assert.Zero(t, exec.called)
}

// TestWorker_ClaimsOnceThePlatformIsReady: the queued run executes as soon as
// the platform is ready.
func TestWorker_ClaimsOnceThePlatformIsReady(t *testing.T) {
	w, runs, _ := newTestWorker(t, nil, succeeded)
	ready := make(chan struct{})
	w.cfg.ready = ready
	ctx := context.Background()
	w.Start(ctx)
	close(ready)
	require.Eventually(t, func() bool { return len(runs.results()) == 1 }, 2*time.Second, 5*time.Millisecond)
	w.Stop(ctx)
}

// TestScheduler_FiresNothingBeforeThePlatformIsReady: a pass before the
// platform is ready reads no schedule; once it is, the same pass fires.
func TestScheduler_FiresNothingBeforeThePlatformIsReady(t *testing.T) {
	ready := make(chan struct{})
	schedules := &fakeSchedules{dueErr: errors.New("read")}
	s := newScheduler(schedulerConfig{schedules: schedules, scripts: &fakeScripts{}, versions: &fakeVersions{}, ready: ready})
	require.NoError(t, s.pass(context.Background()), "a pass before the platform is ready does nothing")
	close(ready)
	require.Error(t, s.pass(context.Background()), "a pass after it reads the due schedules")
}

func TestWaitReady(t *testing.T) {
	assert.True(t, waitReady(nil, nil))
	stop := make(chan struct{})
	close(stop)
	assert.False(t, waitReady(make(chan struct{}), stop))
	assert.False(t, isReady(make(chan struct{})))
	assert.True(t, isReady(nil))
}
