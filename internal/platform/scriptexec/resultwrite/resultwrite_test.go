package resultwrite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// reports is a run store that only counts the reports made.
type reports struct {
	script.RunStore
	made int
}

func (r *reports) RecordProgress(_ context.Context, _ script.RunLease, live script.RunLive) (requested bool, by string, err error) {
	if !live.Unchanged {
		return false, "", errors.New("a report between two tries must leave the run's log alone")
	}
	r.made++
	return false, "", nil
}

// errShuttingDown is what a primary being switched over answers.
var errShuttingDown = fmt.Errorf("finish script run: %w", &pq.Error{Code: "57P03", Message: "the database system is shutting down"})

// leased is a claimed run whose lease ends after d.
func leased(d time.Duration) *script.Run {
	until := time.Now().Add(d)
	return &script.Run{ID: "run_a", Attempt: 1, LockedBy: "w", LockedUntil: &until}
}

// TestWrite_RepeatsUntilTheDatabaseAnswers: the write is tried again while the
// database is unavailable, and the run is reported on between the tries.
func TestWrite_RepeatsUntilTheDatabaseAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &reports{}
		tries := 0
		err := Writer{Runs: r, Stopping: t.Context(), Grace: time.Second}.Write(leased(time.Hour), func(context.Context) error {
			tries++
			if tries < 5 {
				return errShuttingDown
			}
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 5, tries)
		assert.Equal(t, 4, r.made)
	})
}

// TestWrite_EndsWithTheLease: past the lease the run is another worker's to
// decide, so nothing is tried after it, and the last refusal is the answer.
func TestWrite_EndsWithTheLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := leased(time.Minute)
		var last time.Time
		err := Writer{Runs: &reports{}, Stopping: t.Context(), Grace: time.Second}.Write(run, func(context.Context) error {
			last = time.Now()
			return errShuttingDown
		})
		require.ErrorIs(t, err, errShuttingDown)
		assert.False(t, last.After(*run.LockedUntil))
		assert.Equal(t, time.Now(), *run.LockedUntil, "it waits no longer than the lease")
	})
}

// TestWrite_EndsGraceAfterTheStop: a worker stopped before or during the tries
// has Grace left for them and no more, and the stop itself cancels nothing.
func TestWrite_EndsGraceAfterTheStop(t *testing.T) {
	for _, after := range []time.Duration{0, 10 * time.Second} {
		synctest.Test(t, func(t *testing.T) {
			stopping, stop := context.WithCancel(t.Context())
			if after == 0 {
				stop()
			} else {
				time.AfterFunc(after, stop)
			}
			start := time.Now()
			tries := 0
			err := Writer{Runs: &reports{}, Stopping: stopping, Grace: time.Second}.Write(leased(time.Hour), func(ctx context.Context) error {
				tries++
				if tries == 1 {
					require.NoError(t, ctx.Err(), "a stopped worker can still write what happened")
				}
				return errShuttingDown
			})
			require.ErrorIs(t, err, errShuttingDown)
			assert.Equal(t, after+time.Second, time.Since(start))
		})
	}
}

// TestWrite_AHungWriteIsCutOff: a write the database never answers ends with
// the grace of a stopped worker.
func TestWrite_AHungWriteIsCutOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopping, stop := context.WithCancel(t.Context())
		stop()
		start := time.Now()
		err := Writer{Runs: &reports{}, Stopping: stopping, Grace: time.Second}.Write(leased(time.Hour), func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, time.Second, time.Since(start))
	})
}

// TestWrite_AnAnswerIsFinal: a refusal the database gave about the write is
// not repeated, a lost lease among them.
func TestWrite_AnAnswerIsFinal(t *testing.T) {
	for _, refusal := range []error{script.ErrLeaseLost, &pq.Error{Code: "22P02"}} {
		tries := 0
		err := Writer{Runs: &reports{}, Stopping: t.Context(), Grace: time.Second}.Write(&script.Run{}, func(context.Context) error {
			tries++
			return refusal
		})
		require.ErrorIs(t, err, refusal)
		assert.Equal(t, 1, tries)
	}
}

// TestUnavailable separates a database that is not there from one that
// answered.
func TestUnavailable(t *testing.T) {
	for _, err := range []error{
		errShuttingDown, &pq.Error{Code: "57P01"}, &pq.Error{Code: "57P02"}, &pq.Error{Code: "08006"},
		&pq.Error{Code: "53300"}, &pq.Error{Code: "25006"},
		driver.ErrBadConn, sql.ErrConnDone, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, syscall.ECONNRESET,
		&net.OpError{Op: "dial", Err: errors.New("no route to host")},
	} {
		assert.True(t, Unavailable(err), "%v", err)
	}
	for _, err := range []error{
		errors.New("marshal run metrics"), script.ErrLeaseLost, context.Canceled,
		&pq.Error{Code: "23505"}, &pq.Error{Code: "57014"},
	} {
		assert.False(t, Unavailable(err), "%v", err)
	}
}
