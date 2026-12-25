package catalogimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// LockKey is the advisory lock a run holds, so two administrators, or two
// replicas, never import at once.
const LockKey int64 = 4713210202

// ErrRunning reports an import already under way.
var ErrRunning = errors.New("an import from DataHub is already running")

// ErrNoSource reports a start that names no DataHub when the configuration
// names none either.
var ErrNoSource = errors.New("the configuration names no DataHub (toolkits.datahub); give its url and token")

// The log keys a run's lines carry.
const (
	logImport = "import"
	logError  = "error"
)

// StartedByUpgrade is who a run the platform started on upgrade is recorded as.
const StartedByUpgrade = "platform (upgrade from DataHub)"

// SourceConfig names the DataHub an import reads.
type SourceConfig struct {
	URL   string
	Token string
}

// SourceFactory opens what an import reads, for the DataHub an administrator
// named.
type SourceFactory func(url, token string) (Source, error)

// Runner starts imports in the background, one at a time across replicas, and
// records each run.
type Runner struct {
	db       *sql.DB
	store    *Store
	importer *Importer
	rewrite  Rewrite
	open     SourceFactory
	// configured is the DataHub the configuration names, or nil.
	configured *SourceConfig

	mu     sync.Mutex
	ctx    context.Context // the lifetime of the runs started by requests
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewRunner builds a runner that imports with importer, rewrites with rw and
// reads the DataHub open returns.
func NewRunner(db *sql.DB, importer *Importer, rw Rewrite, open SourceFactory) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{db: db, store: NewStore(db), importer: importer, rewrite: rw, open: open, ctx: ctx, cancel: cancel}
}

// Configure names the DataHub the configuration names: the one an upgrade
// imports from, and the one a start that names none reads.
func (rn *Runner) Configure(src *SourceConfig) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.configured = src
}

// source is the configured DataHub, or nil.
func (rn *Runner) source() *SourceConfig {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	return rn.configured
}

// StartConfigured begins an import from the DataHub the configuration names,
// answering ErrNoSource when it names none.
func (rn *Runner) StartConfigured(ctx context.Context, by string) (Run, error) {
	src := rn.source()
	if src == nil {
		return Run{}, ErrNoSource
	}
	return rn.Start(ctx, src.URL, src.Token, by)
}

// ImportOnUpgrade begins an import from the DataHub the configuration names
// unless a run against it has finished without error. It is called after
// each catalog scan, so the import reads a catalog that holds the
// deployment's datasets, and a failed import is tried again after the next
// scan. Another replica's run under way is left to finish.
func (rn *Runner) ImportOnUpgrade(ctx context.Context) {
	src := rn.source()
	if src == nil {
		return
	}
	done, err := rn.store.imported(ctx, src.URL)
	if err != nil {
		slog.WarnContext(ctx, "catalog import: reading whether DataHub was imported failed",
			logError, logsan.SanitizeForLog(err.Error()))
		return
	}
	if done {
		return
	}
	run, err := rn.Start(ctx, src.URL, src.Token, StartedByUpgrade)
	switch {
	case errors.Is(err, ErrRunning):
	case err != nil:
		slog.WarnContext(ctx, "catalog import: starting the import from DataHub failed",
			logError, logsan.SanitizeForLog(apiknowledge.Scrub(err.Error(), src.URL)))
	default:
		slog.InfoContext(ctx, "catalog import: importing DataHub into the platform catalog",
			logImport, run.ID, "datahub", logsan.SanitizeForLog(apiknowledge.DisplayURL(src.URL)))
	}
}

// OpenError is a DataHub that cannot be read with the address and the token
// given.
type OpenError struct {
	URL string
	Err error
}

// Error implements the error interface. The address is without its account and
// its query.
func (e *OpenError) Error() string {
	return fmt.Sprintf("opening DataHub at %s: %s", apiknowledge.DisplayURL(e.URL), apiknowledge.Scrub(e.Err.Error(), e.URL))
}

// Unwrap is why.
func (e *OpenError) Unwrap() error { return e.Err }

// Start begins an import from the DataHub at url and returns its run. It
// answers ErrRunning while another run holds the lock, and an error naming
// the problem, an *OpenError, when the DataHub cannot be opened.
func (rn *Runner) Start(ctx context.Context, url, token, by string) (Run, error) {
	src, err := rn.open(url, token)
	if err != nil {
		return Run{}, &OpenError{URL: url, Err: err}
	}
	release, got, err := advisorylock.Try(ctx, rn.db, advisorylock.ID(LockKey))
	if err != nil {
		return Run{}, fmt.Errorf("taking the import's lock: %w", err)
	}
	if !got {
		return Run{}, ErrRunning
	}
	run, err := rn.store.begin(ctx, url, by)
	if err != nil {
		release()
		return Run{}, err
	}
	rn.mu.Lock()
	runCtx := rn.ctx
	rn.wg.Add(1)
	rn.mu.Unlock()
	go func() {
		defer rn.wg.Done()
		defer release()
		rn.execute(runCtx, run.ID, url, src)
	}()
	return run, nil
}

// watchEvery is how often a run says how far it is and looks whether somebody
// asked to stop it, on any replica.
const watchEvery = time.Second

// errStopped ends a run somebody stopped.
var errStopped = errors.New("the import was stopped")

// execute runs one import from the DataHub at url and records how it ended.
func (rn *Runner) execute(ctx context.Context, id, url string, src Source) {
	running, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var at atomic.Pointer[Progress]
	at.Store(&Progress{Steps: importSteps})
	go rn.watch(running, id, &at, cancel)
	report, err := rn.importer.Run(running, src, rn.rewrite, func(p Progress) { at.Store(&p) })
	failure, outcome := "", ""
	switch {
	case err == nil:
		slog.InfoContext(ctx, "catalog import finished", logImport, id,
			"datasets", report.Datasets.Imported, "aspects_written", report.AspectsWritten)
	case errors.Is(context.Cause(running), errStopped):
		failure, outcome = errStopped.Error(), StatusStopped
		slog.InfoContext(ctx, "catalog import stopped", logImport, id)
	case ctx.Err() != nil:
		failure, outcome = interruptedText, StatusInterrupted
	default:
		failure = apiknowledge.Scrub(err.Error(), url)
		slog.ErrorContext(ctx, "catalog import failed", logImport, id, logError, logsan.SanitizeForLog(failure))
	}
	if err := rn.store.finish(context.WithoutCancel(ctx), id, report, failure, outcome); err != nil {
		slog.ErrorContext(ctx, "recording the catalog import's end failed", logImport, id,
			logError, logsan.SanitizeForLog(err.Error()))
	}
}

// watch keeps a run's progress readable and ends the run when it is asked to.
func (rn *Runner) watch(ctx context.Context, id string, at *atomic.Pointer[Progress], cancel context.CancelCauseFunc) {
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameCatalogImportRun, Every: watchEvery, Child: true,
		Body: func(ctx context.Context) error {
			stop, err := rn.store.progress(ctx, id, *at.Load())
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "catalog import: recording the progress failed", logImport, id, logError, logsan.SanitizeForLog(err.Error()))
			}
			if err == nil && stop {
				cancel(errStopped)
				return bgloop.ErrStop
			}
			return err
		},
	})
}

// ErrNoRun reports an import that is not there, or is not running any more.
var ErrNoRun = errors.New("no such import is running")

// StopRun asks a run to stop. Its replica does within a second or two; what it
// imported stays.
func (rn *Runner) StopRun(ctx context.Context, id, by string) error {
	runs, err := rn.List(ctx, id)
	if err != nil {
		return err
	}
	if len(runs) == 0 || !runs[0].Running {
		return ErrNoRun
	}
	asked, err := rn.store.askStop(ctx, id, by)
	if err == nil && !asked {
		return ErrNoRun
	}
	return err
}

// Check asks the DataHub at url, or the configured one when url is empty,
// whether it answers and takes the token.
func (rn *Runner) Check(ctx context.Context, url, token string) error {
	if url == "" {
		src := rn.source()
		if src == nil {
			return ErrNoSource
		}
		url, token = src.URL, src.Token
	}
	src, err := rn.open(url, token)
	if err != nil {
		return fmt.Errorf("opening DataHub at %s: %w", url, err)
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return src.Check(ctx)
}

// checkTimeout is how long a person waits to learn that nothing answers.
const checkTimeout = 15 * time.Second

// List lists every run without what it skipped, or the one id names.
func (rn *Runner) List(ctx context.Context, id string) ([]Run, error) {
	running, err := rn.locked(ctx)
	if err != nil {
		return nil, err
	}
	return rn.store.read(ctx, running, 0, false, id)
}

// Imported reports whether the DataHub the configuration names was imported,
// after which the platform does not import it again by itself.
func (rn *Runner) Imported(ctx context.Context) (bool, error) {
	src := rn.source()
	if src == nil {
		return false, nil
	}
	return rn.store.imported(ctx, src.URL)
}

// Runs lists the latest runs, newest first, saying which is under way.
func (rn *Runner) Runs(ctx context.Context, limit int) ([]Run, error) {
	running, err := rn.locked(ctx)
	if err != nil {
		return nil, err
	}
	return rn.store.Runs(ctx, limit, running)
}

// locked reports whether some replica holds the import's lock.
func (rn *Runner) locked(ctx context.Context) (bool, error) {
	held, err := advisorylock.For(rn.db).Held(ctx, advisorylock.ID(LockKey))
	if err != nil {
		return false, fmt.Errorf("reading the import's lock: %w", err)
	}
	return held, nil
}

// Configured is the address of the DataHub the configuration names, or "".
func (rn *Runner) Configured() string {
	if src := rn.source(); src != nil {
		return src.URL
	}
	return ""
}

// Stop cancels a run under way and waits for it to record its end.
func (rn *Runner) Stop() {
	if rn == nil {
		return
	}
	rn.mu.Lock()
	rn.cancel()
	rn.mu.Unlock()
	rn.wg.Wait()
}
