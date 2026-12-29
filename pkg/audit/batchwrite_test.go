package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// batchStore keeps each event once by its id, as the PostgreSQL store does, and
// counts the work that followed each. take, when set, decides a write.
type batchStore struct {
	Logger
	take func(ctx context.Context, events []Event) error

	mu       sync.Mutex
	stored   map[string]bool
	followed map[string]int
	writes   int
	follow   func(ctx context.Context)
}

func (s *batchStore) LogBatch(ctx context.Context, events []Event) error {
	s.mu.Lock()
	s.writes++
	s.mu.Unlock()
	if s.take != nil {
		if err := s.take(ctx, events); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stored == nil {
		s.stored, s.followed = map[string]bool{}, map[string]int{}
	}
	for _, e := range events {
		s.stored[e.ID] = true
	}
	return nil
}

func (s *batchStore) Follow(ctx context.Context, e Event) {
	if s.follow != nil {
		s.follow(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.followed[e.ID]++
}

func numbered(n int) Event { return Event{ID: fmt.Sprintf("evt_%d", n), ToolName: "resource_move"} }

func logN(t *testing.T, w *AsyncWriter, from, n int) {
	t.Helper()
	for i := range n {
		require.NoError(t, w.Log(t.Context(), numbered(from+i)))
	}
}

// eachOnce asserts that n events were stored and followed once each.
func eachOnce(t *testing.T, s *batchStore, n int) {
	t.Helper()
	assert.Equal(t, n, len(s.stored), "events recorded")
	assert.Equal(t, n, len(s.followed), "events followed")
	for id, times := range s.followed {
		if times != 1 {
			t.Fatalf("the work after %s ran %d times", id, times)
		}
	}
}

// slowly is a store that works and takes d per write.
func slowly(d time.Duration) func(context.Context, []Event) error {
	return func(context.Context, []Event) error {
		time.Sleep(d)
		return nil
	}
}

// hangs is a store that never answers.
func hangs(ctx context.Context, _ []Event) error {
	<-ctx.Done()
	return fmt.Errorf("no answer: %w", ctx.Err())
}

// TestAsyncWriter_ABurstLosesNothing: 50,000 events, from one call that writes
// them in a row and from many callers at once, are all recorded by a store that
// works, however far they are ahead of it (#3700).
func TestAsyncWriter_ABurstLosesNothing(t *testing.T) {
	const events = 50_000
	for _, callers := range []int{1, 500} {
		t.Run(fmt.Sprintf("%d callers", callers), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &batchStore{take: slowly(20 * time.Millisecond)}
				w := NewAsyncWriter(s)
				var wg sync.WaitGroup
				for c := range callers {
					wg.Go(func() { logN(t, w, c*events/callers, events/callers) })
				}
				wg.Wait()
				require.NoError(t, w.Close(t.Context()))
				eachOnce(t, s, events)
				assert.Zero(t, w.Dropped())
			})
		})
	}
}

// TestAsyncWriter_AStalledStoreHoldsNobodyUp: behind a store that never answers
// the queue keeps its bound, the calls that wait give up together, and the next
// ones do not wait at all.
func TestAsyncWriter_AStalledStoreHoldsNobodyUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := NewAsyncWriter(&batchStore{take: hangs}, WithQueueCapacity(100))
		began := time.Now()
		var wg sync.WaitGroup
		const callers = 2000
		for i := range callers {
			wg.Go(func() { logN(t, w, i, 1) })
		}
		wg.Wait()
		assert.LessOrEqual(t, time.Since(began), DefaultAsyncStallAfter)
		assert.LessOrEqual(t, w.QueueDepth(), 100)
		assert.GreaterOrEqual(t, w.Dropped(), int64(callers-100-maxBatch))

		// Nor later, when the writer gave the first batch up and has the next.
		for range 5 {
			time.Sleep(DefaultAsyncRetryFor)
			for w.QueueDepth() < 100 {
				logN(t, w, callers, 1)
			}
			synctest.Wait()
			began = time.Now()
			logN(t, w, callers, 1000)
			assert.Zero(t, time.Since(began))
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.ErrorIs(t, w.Close(ctx), context.DeadlineExceeded)
		synctest.Wait()
	})
}

// TestAsyncWriter_WaitsAgainOnceTheStoreRecords: a store that stalled and came
// back gets its burst whole.
func TestAsyncWriter_WaitsAgainOnceTheStoreRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		down := time.Now().Add(20 * time.Second)
		s := &batchStore{take: func(ctx context.Context, e []Event) error {
			if time.Now().Before(down) {
				return ErrUnavailable
			}
			return slowly(20*time.Millisecond)(ctx, e)
		}}
		w := NewAsyncWriter(s)
		logN(t, w, 0, 5000)
		lost := w.Dropped()
		assert.Positive(t, lost)
		time.Sleep(30 * time.Second)
		logN(t, w, 5000, 5000)
		require.NoError(t, w.Close(t.Context()))
		assert.Equal(t, lost, w.Dropped(), "a store that records again loses nothing")
		eachOnce(t, s, 10_000-int(lost))
	})
}

// TestAsyncWriter_ARefusedEventIsLostAlone: one event the store cannot take
// does not cost the others in its batch theirs, and no other is tried for long.
func TestAsyncWriter_ARefusedEventIsLostAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &batchStore{take: func(_ context.Context, events []Event) error {
			for _, e := range events {
				if e.ID == "evt_77" {
					return errors.New("invalid byte sequence")
				}
			}
			return nil
		}}
		w := NewAsyncWriter(s)
		began := time.Now()
		logN(t, w, 0, maxBatch)
		require.NoError(t, w.Close(t.Context()))
		eachOnce(t, s, maxBatch-1)
		assert.False(t, s.stored["evt_77"])
		assert.Equal(t, int64(1), w.Dropped())
		assert.Zero(t, time.Since(began), "an answer about the event is not waited on")
	})
}

// TestAsyncWriter_ARestartLosesNothing: the events of a database restart are
// recorded once it is back, one of them written before the connection broke.
func TestAsyncWriter_ARestartLosesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := time.Now().Add(40 * time.Second)
		s := &batchStore{take: func(context.Context, []Event) error {
			if time.Now().Before(up) {
				return fmt.Errorf("inserting: %w: the database system is shutting down", ErrUnavailable)
			}
			return nil
		}}
		w := NewAsyncWriter(s)
		logN(t, w, 0, 900)
		require.NoError(t, w.Flush(t.Context()))
		eachOnce(t, s, 900)
		require.NoError(t, w.Close(t.Context()))
		assert.Zero(t, w.Dropped())
		assert.Less(t, s.writes, 60, "the tries are spaced out")
	})
}

// TestAsyncWriter_GivesUpOnAStoreThatStaysAway: past the retry time the batch is
// lost and counted, and the events after it are tried.
func TestAsyncWriter_GivesUpOnAStoreThatStaysAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := time.Now().Add(DefaultAsyncRetryFor + 10*time.Second)
		s := &batchStore{take: func(context.Context, []Event) error {
			if time.Now().Before(up) {
				return ErrUnavailable
			}
			return nil
		}}
		w := NewAsyncWriter(s)
		logN(t, w, 0, 1)
		synctest.Wait()
		logN(t, w, 1, 5)
		require.NoError(t, w.Close(t.Context()))
		eachOnce(t, s, 5)
		assert.False(t, s.stored["evt_0"])
		assert.Equal(t, int64(1), w.Dropped())
	})
}

// TestAsyncWriter_SplitsABatchThatTakesTooLong: a store that cannot write a
// whole batch in time gets it in parts.
func TestAsyncWriter_SplitsABatchThatTakesTooLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &batchStore{take: func(ctx context.Context, events []Event) error {
			if len(events) > 60 {
				return hangs(ctx, events)
			}
			return nil
		}}
		w := NewAsyncWriter(s)
		logN(t, w, 0, maxBatch)
		require.NoError(t, w.Close(t.Context()))
		eachOnce(t, s, maxBatch)
		assert.Zero(t, w.Dropped())
	})
}

// TestAsyncWriter_ShutdownDuringABurst writes what is queued and releases the
// calls that wait for room.
func TestAsyncWriter_ShutdownDuringABurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &batchStore{take: slowly(500 * time.Millisecond)}
		w := NewAsyncWriter(s)
		var wg sync.WaitGroup
		const waiting = 300
		for i := range maxBatch + DefaultAsyncQueueCapacity + waiting {
			wg.Go(func() { logN(t, w, i, 1) })
		}
		synctest.Wait()
		began := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		require.NoError(t, w.Close(ctx))
		wg.Wait()
		assert.Less(t, time.Since(began), 10*time.Second)
		assert.Equal(t, maxBatch+DefaultAsyncQueueCapacity+waiting, len(s.stored)+int(w.Dropped()), "every event is recorded or counted")
		assert.GreaterOrEqual(t, len(s.stored), DefaultAsyncQueueCapacity, "what was queued is recorded")
	})
}

// TestAsyncWriter_LateFollowingWorkIsLeft: work after the events that hangs
// holds the writer for one write timeout, not one per event.
func TestAsyncWriter_LateFollowingWorkIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &batchStore{follow: func(ctx context.Context) { <-ctx.Done() }}
		w := NewAsyncWriter(s)
		began := time.Now()
		logN(t, w, 0, maxBatch)
		require.NoError(t, w.Close(t.Context()))
		assert.Equal(t, maxBatch, len(s.stored))
		assert.LessOrEqual(t, time.Since(began), 2*DefaultAsyncWriteTimeout)
	})
}

// TestLosses_FewLinesAndEveryOneCounted: 10,000 lost events are a handful of
// log lines that add up, and 10,000 on the metric.
func TestLosses_FewLinesAndEveryOneCounted(t *testing.T) {
	m, err := observability.New(observability.Config{Enabled: true, ListenAddr: ":0"})
	require.NoError(t, err)
	defer func() { _ = m.Shutdown(context.Background()) }()
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)

	synctest.Test(t, func(t *testing.T) {
		w := NewAsyncWriter(&batchStore{take: hangs}, WithQueueCapacity(1), WithMetrics(m), WithRetryFor(time.Hour))
		for i := 0; w.Dropped() < 10_000; i++ {
			logN(t, w, i, 1)
			if i%1000 == 0 {
				time.Sleep(5 * time.Second)
			}
		}
		w.losses.flush()
		lines := strings.Split(strings.TrimSpace(log.String()), "\n")
		assert.LessOrEqual(t, len(lines), 5)
		said := 0
		for _, line := range lines {
			var n int
			_, after, found := strings.Cut(line, " lost=")
			require.True(t, found, line)
			_, err := fmt.Sscan(after, &n)
			require.NoError(t, err)
			said += n
		}
		assert.Equal(t, 10_000, said)

		rec := httptest.NewRecorder()
		m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		body, err := io.ReadAll(rec.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), `audit_events_dropped_total{reason="queue_full"} 10000`)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_ = w.Close(ctx)
		synctest.Wait()
	})
}

// TestLogBatch_WithALoggerThatTakesNone records one event after another, and
// its Log already did what follows.
func TestLogBatch_WithALoggerThatTakesNone(t *testing.T) {
	plain := &recordingLogger{}
	require.NoError(t, LogBatch(t.Context(), plain, []Event{numbered(1), numbered(2)}))
	Follow(t.Context(), plain, numbered(1))
	assert.Equal(t, 2, plain.count())

	refused := errors.New("refused")
	failing := &fakeLogger{fn: func(context.Context, Event) error { return refused }}
	require.ErrorIs(t, LogBatch(t.Context(), failing, []Event{numbered(1)}), refused)
}
