package indexjobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// backlogStore accepts enqueues until limit of them, then fails every one
// with err, ending the sweep's context first when cancel is set.
type backlogStore struct {
	noopStore
	limit    int
	calls    int
	enqueued []Key
	err      error
	cancel   context.CancelFunc
}

func (s *backlogStore) Enqueue(_ context.Context, k Key, _ Trigger) (bool, error) {
	s.calls++
	if s.calls > s.limit {
		if s.cancel != nil {
			s.cancel()
		}
		return false, s.err
	}
	s.enqueued = append(s.enqueued, k)
	return true, nil
}

func gapIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("id-%d", i)
	}
	return out
}

// sweepBacklog runs one sweep over a kind with many gaps, registered first,
// and a kind with two, and returns what it logged.
func sweepBacklog(ctx context.Context, t *testing.T, store *backlogStore) (string, error) {
	t.Helper()
	reg := NewRegistry()
	for _, sink := range []*stubSink{{kind: "calls", gaps: gapIDs(5000)}, {kind: "pages", gaps: gapIDs(2)}} {
		require.NoError(t, reg.Register(&stubSource{kind: sink.kind}, sink))
	}
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(before)
	err := NewReconciler(store, reg, 0).reconcileOnce(ctx)
	return logged.String(), err
}

// TestReconcile_StopsWhenItsTimeIsUp: a sweep that runs out of time asks for
// no more gaps and says so in one line, and the kind with the long backlog
// does not take the time of the others.
func TestReconcile_StopsWhenItsTimeIsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &backlogStore{limit: 10, err: context.DeadlineExceeded, cancel: cancel}
	logged, err := sweepBacklog(ctx, t, store)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 11, store.calls, "nothing is asked of the store once the time is up")
	assert.Equal(t, []string{"pages", "pages", "calls"},
		[]string{store.enqueued[0].SourceKind, store.enqueued[1].SourceKind, store.enqueued[2].SourceKind},
		"the kind with the fewest gaps is first")
	assert.Equal(t, 1, strings.Count(logged, "level=WARN"), logged)
	assert.Contains(t, logged, "count=4992")
	assert.Less(t, len(err.Error()), 300, "the failure is reported once, not per gap")
}

// TestReconcile_OneLinePerKindThatFails: a store that refuses gaps while the
// sweep still has time is asked for each of them, since one may be refused for
// itself, and the failures are still one line for each kind.
func TestReconcile_OneLinePerKindThatFails(t *testing.T) {
	store := &backlogStore{err: errors.New("refused")}
	logged, err := sweepBacklog(context.Background(), t, store)

	require.ErrorContains(t, err, "refused")
	assert.Equal(t, 5002, store.calls)
	assert.Equal(t, 2, strings.Count(logged, "level=WARN"), logged)
	assert.Contains(t, logged, "count=5000")
	assert.Contains(t, logged, "count=2")
}
