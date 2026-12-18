// Package resultwrite writes what became of a run to the database, trying
// again while the database is briefly unavailable (#3177).
//
// A run whose work is done and whose outcome was not written reads as running
// until its lease ends, and is then executed a second time by the worker that
// takes it over. One dropped connection or a primary that is switching over
// must not cost that, so the write is repeated until it lands, the lease ends,
// or the worker is stopped.
package resultwrite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	// firstWait and maxWait bound the pause between two tries. The longest is
	// a running run's own report interval, so a run whose write is being
	// repeated is heard from as often as one that is executing.
	firstWait = 100 * time.Millisecond
	maxWait   = 2 * time.Second
)

// Writer repeats a write for as long as the run is still this worker's to
// decide.
type Writer struct {
	// Runs takes the report made between two tries, which is what keeps the
	// run from reading as one whose worker is gone.
	Runs script.RunStore
	// Stopping is done when the worker is stopped, and Grace is how long after
	// that the write may still be tried.
	Stopping context.Context //nolint:containedctx // the worker's lifetime, observed rather than passed on
	Grace    time.Duration
}

// Write calls write until it succeeds, fails for a reason that is not a
// database briefly unavailable, or may no longer be tried: the run's lease has
// ended, or the worker was stopped longer than Grace ago. The error it returns
// is the last write's. write is fenced on the lease, so a run another worker
// took over refuses it with script.ErrLeaseLost, which ends the tries.
func (w Writer) Write(run *script.Run, write func(context.Context) error) error {
	ctx, cancel := w.window(run)
	defer cancel()
	for wait := firstWait; ; wait = min(wait*2, maxWait) {
		err := write(ctx)
		if err == nil || !Unavailable(err) || ctx.Err() != nil {
			return err
		}
		slog.Warn("scripts: the database was unavailable for a run's result; trying again", // #nosec G706 -- structured slog call; error sanitized
			"run_id", run.ID, "attempt", run.Attempt, "error", logsan.SanitizeForLog(err.Error()))
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return err
		}
		// The next try answers whatever this one is refused with.
		_, _, _ = w.Runs.RecordProgress(ctx, run.Lease(), script.RunLive{Unchanged: true})
	}
}

// window is the time a run's outcome may be written in: until its lease ends,
// and Grace past the worker being stopped.
func (w Writer) window(run *script.Run) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(w.Stopping))
	endLease := func() bool { return true }
	if run.LockedUntil != nil {
		endLease = time.AfterFunc(time.Until(*run.LockedUntil), cancel).Stop
	}
	stop := context.AfterFunc(w.Stopping, func() {
		timer := time.NewTimer(w.Grace)
		defer timer.Stop()
		select {
		case <-timer.C:
			cancel()
		case <-ctx.Done():
		}
	})
	return ctx, func() {
		stop()
		endLease()
		cancel()
	}
}

// unavailableStates are the SQLSTATEs of a server that is not taking this
// statement now and will shortly: shutting down, starting up or recovering,
// failing over to a primary, or out of connections. Class 08, the connection
// exceptions, is matched by its prefix.
var unavailableStates = map[string]bool{
	"57P01": true, // admin_shutdown
	"57P02": true, // crash_shutdown
	"57P03": true, // cannot_connect_now
	"53300": true, // too_many_connections
	"25006": true, // read_only_sql_transaction: a primary that became a standby
}

// connectionClass is the SQLSTATE class of the connection exceptions.
const connectionClass = "08"

// Unavailable reports whether err is a database that could not be reached or
// was not taking statements, which the same write meets no longer a moment
// later. Anything the server answered about the statement itself is not.
func Unavailable(err error) bool {
	if answered, ok := errors.AsType[*pq.Error](err); ok {
		return unavailableStates[string(answered.Code)] || string(answered.Code.Class()) == connectionClass
	}
	for _, dropped := range []error{
		driver.ErrBadConn, sql.ErrConnDone, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed,
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE,
	} {
		if errors.Is(err, dropped) {
			return true
		}
	}
	var network net.Error
	return errors.As(err, &network)
}
