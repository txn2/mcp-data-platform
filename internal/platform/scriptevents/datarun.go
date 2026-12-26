package scriptevents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// dataEvery is how often new versions are looked for, and dataBatch how many
// handlers one look and versions one handler are dealt with at a time.
const (
	dataEvery = 3 * time.Second
	dataBatch = 50
)

// DataEvents starts a run of a script for each new version of a file one of
// its data event handlers watches (#2439).
//
// It reads the versions the stores already keep rather than being told of one:
// a version saved while every replica was down, or by a write path nobody
// thought of, starts its run all the same, and a version is not pruned until it
// has been dealt with (held_file_versions). Each handler has a cursor, moved in
// the transaction that writes the runs, so a version starts one run however
// many replicas look.
//
// A version saved by a run this same handler led to, directly or through runs
// other handlers started in between, starts nothing: a script that rewrites the
// file it watches would otherwise never stop.
type DataEvents struct {
	db      *sql.DB
	scripts Scripts
	reader  Reader
	every   time.Duration
	stop    chan struct{}
	done    chan struct{}
}

// NewDataEvents is the loop over db, nil without one.
func NewDataEvents(db *sql.DB, scripts Scripts, environments appenv.Resolver) *DataEvents {
	if db == nil {
		return nil
	}
	return &DataEvents{db: db, scripts: scripts, reader: Reader{Environments: environments, Saved: scripts}, every: dataEvery}
}

// Start begins looking for new versions.
func (d *DataEvents) Start(ctx context.Context) {
	if d == nil || d.stop != nil {
		return
	}
	d.stop, d.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(d.done)
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameScriptDataEvents, Every: d.every, Immediate: true, Stop: d.stop, Body: d.Pass})
	}()
}

// Stop ends the loop and waits for the look in progress.
func (d *DataEvents) Stop() {
	if d == nil || d.stop == nil {
		return
	}
	close(d.stop)
	<-d.done
	d.stop = nil
}

// dueDataSQL are the handlers whose file has a version they have not dealt
// with. It looks each handler's file up: a join with stored_files reads every
// file of the installation on each pass.
const dueDataSQL = `SELECT h.id FROM script_data_handlers h
	 WHERE h.enabled AND h.seen_version < (SELECT f.version FROM stored_files f WHERE f.kind = h.file_kind AND f.file_id = h.file_id)
	 ORDER BY h.updated_at, h.id LIMIT $1`

// Pass deals with every new version there is. A handler that fails is left for
// the next pass, and the rest go on.
func (d *DataEvents) Pass(ctx context.Context) error {
	ids, err := d.due(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := d.one(ctx, id); err != nil {
			slog.WarnContext(ctx, "scripts: starting the runs of a data event handler failed; it is tried again",
				"handler", id, "error", logsan.SanitizeForLog(err.Error()))
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("starting data event runs: %w", err)
	}
	return nil
}

func (d *DataEvents) due(ctx context.Context) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, dueDataSQL, dataBatch)
	if err != nil {
		return nil, fmt.Errorf("listing the files with new versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("listing the files with new versions: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the files with new versions: %w", err)
	}
	return ids, nil
}

const (
	// takeDataSQL holds a handler for the transaction; one another replica is
	// dealing with is left to it.
	takeDataSQL = `SELECT h.script_id, h.file_kind, h.file_id, h.approvers, h.environment, h.seen_version, f.name, f.version
	  FROM script_data_handlers h JOIN stored_files f ON f.kind = h.file_kind AND f.file_id = h.file_id
	 WHERE h.id = $1 AND h.enabled AND f.version > h.seen_version
	   FOR UPDATE OF h SKIP LOCKED`
	pendingDataSQL = `SELECT COUNT(*) FROM script_runs WHERE script_id = $1 AND trigger_kind = '` + runstate.TriggerData + `' AND status = 'pending'`
	// newVersionsSQL are the versions past the cursor, each with the handlers
	// that led to the run that saved it.
	newVersionsSQL = `SELECT v.version, COALESCE(r.data_handlers, '{}')
	  FROM file_versions v LEFT JOIN script_runs r ON v.written_by_run <> '' AND r.id = v.written_by_run
	 WHERE v.kind = $1 AND v.file_id = $2 AND v.version > $3 ORDER BY v.version LIMIT $4`
	insertDataRunSQL = `
		INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind,
		                         status, params, requested_by, fire_time, scheduled_for,
		                         state_revision, state_read, exclusive, queued,
		                         data, data_handlers, environment)
		VALUES ($1, $2, $3, $4, '` + runstate.TriggerData + `', 'pending', $5, $6, NOW(), NOW(),
		        ` + scriptstore.StateAtCreation + `, FALSE,
		        COALESCE((SELECT exclusive_mode <> 'off' FROM scripts WHERE id = $2), FALSE),
		        $7, $8, $9)`
	// holdDataSQL keeps the version a run was started for until it ends, though
	// newer ones push it out of the file's history.
	holdDataSQL = `INSERT INTO script_run_files (run_id, file_kind, file_id, version) VALUES ($1, $2, $3, $4)`
	// movedDataSQL moves the cursor, and startedDataSQL and missedDataSQL say
	// what came of the versions it passed.
	movedDataSQL   = `UPDATE script_data_handlers SET seen_version = $2 WHERE id = $1`
	startedDataSQL = `UPDATE script_data_handlers SET last_version = $2, last_run_id = $3, last_run_at = NOW(),
	       not_run_count = 0, not_run_version = 0, not_run_at = NULL, not_run_reason = '' WHERE id = $1`
	missedDataSQL = `UPDATE script_data_handlers SET not_run_count = not_run_count + $2, not_run_version = $3,
	       not_run_at = NOW(), not_run_reason = $4 WHERE id = $1`
)

// taken is a handler with versions to deal with.
type taken struct {
	id, scriptID, kind, fileID, env, name string
	approvers                             []string
	seen, head                            int
}

// version is one version past a handler's cursor, and the handlers behind it.
type version struct {
	number int
	chain  []string
}

// one deals with one handler's new versions in one transaction.
func (d *DataEvents) one(ctx context.Context, id string) error {
	started := ""
	err := withTx(ctx, d.db, func(tx *sql.Tx) error {
		t := taken{id: id}
		err := tx.QueryRowContext(ctx, takeDataSQL, id).
			Scan(&t.scriptID, &t.kind, &t.fileID, pq.Array(&t.approvers), &t.env, &t.seen, &t.name, &t.head)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // another replica has it, or it changed since
		}
		if err != nil {
			return fmt.Errorf("reading data event handler %s: %w", id, err)
		}
		n, err := d.enqueue(ctx, tx, &t)
		if n > 0 {
			started = t.scriptID
		}
		return err
	})
	if err == nil && started != "" {
		_, _ = d.db.ExecContext(ctx, `SELECT pg_notify($1, $2)`, scriptstore.NotifyChannel, started)
	}
	return err
}

// enqueue writes a run for each version t has not dealt with and moves its
// cursor past them. A script that already has as many data runs waiting as an
// event handler may (DefaultMaxQueued) is left where it is: its versions wait
// in the file's history.
func (d *DataEvents) enqueue(ctx context.Context, tx *sql.Tx, t *taken) (int, error) {
	var pending int
	if err := tx.QueryRowContext(ctx, pendingDataSQL, t.scriptID).Scan(&pending); err != nil {
		return 0, fmt.Errorf("counting the runs that wait: %w", err)
	}
	room := min(DefaultMaxQueued-pending, dataBatch)
	if room <= 0 {
		return 0, nil
	}
	versions, err := newVersions(ctx, tx, t, room)
	if err != nil {
		return 0, err
	}
	last, lost := t.passed(versions, room)
	versions = slices.DeleteFunc(versions, func(v version) bool { return slices.Contains(v.chain, t.id) })
	started, refused, err := d.runs(ctx, tx, t, versions)
	if err != nil {
		return 0, err
	}
	for _, m := range []notRun{lost, refused} {
		if err := missed(ctx, tx, t, m); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, movedDataSQL, t.id, last); err != nil {
		return 0, fmt.Errorf("moving data event handler %s on: %w", t.id, err)
	}
	return started, nil
}

// notKept is why a version that is gone started no run. A version waits in the
// file's history until its run ends (held_file_versions), so this is one that
// something other than that history's own limit removed.
const notKept = "the version was no longer kept when its run could start"

// notRun is versions a handler started no run for.
type notRun struct {
	count, newest int
	reason        string
}

// passed is the version t's cursor moves to once kept, at most limit of the
// versions past it, are dealt with, and which numbers up to it are of versions
// no longer there.
func (t *taken) passed(kept []version, limit int) (last int, lost notRun) {
	last = t.head
	if n := len(kept); n > 0 && (n == limit || kept[n-1].number > last) {
		last = kept[n-1].number
	}
	lost = notRun{count: last - t.seen - len(kept), newest: last, reason: notKept}
	for i := len(kept) - 1; i >= 0 && kept[i].number == lost.newest; i-- {
		lost.newest--
	}
	return last, lost
}

// missed records on the handler versions it started no run for.
func missed(ctx context.Context, tx *sql.Tx, t *taken, m notRun) error {
	if m.count <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, missedDataSQL, t.id, m.count, m.newest, m.reason); err != nil {
		return fmt.Errorf("recording why a version started no run: %w", err)
	}
	return nil
}

func newVersions(ctx context.Context, tx *sql.Tx, t *taken, limit int) ([]version, error) {
	rows, err := tx.QueryContext(ctx, newVersionsSQL, t.kind, t.fileID, t.seen, limit)
	if err != nil {
		return nil, fmt.Errorf("listing the new versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []version
	for rows.Next() {
		var v version
		if err := rows.Scan(&v.number, pq.Array(&v.chain)); err != nil {
			return nil, fmt.Errorf("listing the new versions: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the new versions: %w", err)
	}
	return out, nil
}

// runs writes a run for each of versions, or, for a script that cannot run,
// answers them and why as refused.
func (d *DataEvents) runs(ctx context.Context, tx *sql.Tx, t *taken, versions []version) (started int, refused notRun, err error) {
	if len(versions) == 0 {
		return 0, notRun{}, nil
	}
	sc, err := d.scripts.GetByID(ctx, t.scriptID)
	if err != nil {
		return 0, notRun{}, fmt.Errorf("reading the script: %w", err)
	}
	v, params, err := d.reader.Resolve(ctx, sc, t.env)
	newest := versions[len(versions)-1].number
	switch reason := cannotRun(err); {
	case reason != "":
		return 0, notRun{count: len(versions), newest: newest, reason: reason}, nil
	case err != nil:
		return 0, notRun{}, err
	}
	given, err := json.Marshal(params)
	if err != nil {
		return 0, notRun{}, fmt.Errorf("encoding what a data event run is given: %w", err)
	}
	var run string
	for i := range versions {
		r := dataRun{taken: t, script: sc, version: v, params: given, saved: &versions[i]}
		if run, err = r.insert(ctx, tx); err != nil {
			return 0, notRun{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, startedDataSQL, t.id, newest, run); err != nil {
		return 0, notRun{}, fmt.Errorf("recording the run a version started: %w", err)
	}
	return len(versions), notRun{}, nil
}

// dataRun is one run to write: the handler it is of, the script and version it
// runs with what params, and the saved version of the file it is started for.
type dataRun struct {
	*taken
	script  *script.Script
	version *script.Version
	params  []byte
	saved   *version
}

// insert writes the run and answers its id.
func (r dataRun) insert(ctx context.Context, tx *sql.Tx) (string, error) {
	run, err := pkgsession.GenerateScriptSessionID()
	if err != nil {
		return "", fmt.Errorf("minting a run id: %w", err)
	}
	data, err := json.Marshal(DataValue(r.id, approval.File{Kind: r.kind, ID: r.fileID, Name: r.name, Version: r.saved.number}, r.approvers))
	if err != nil {
		return "", fmt.Errorf("encoding what a data event run is given: %w", err)
	}
	// Nobody asked for the run; its owner is who hears about it, as with an
	// event's.
	if _, err := tx.ExecContext(ctx, insertDataRunSQL, run, r.script.ID, r.version.ID, r.version.Version, r.params, r.script.OwnerEmail,
		data, pq.Array(append(slices.Clone(r.saved.chain), r.id)), r.env); err != nil {
		return "", fmt.Errorf("enqueue data event run: %w", err)
	}
	if _, err := tx.ExecContext(ctx, holdDataSQL, run, r.kind, r.fileID, r.saved.number); err != nil {
		return "", fmt.Errorf("keeping the version the run was started for: %w", err)
	}
	return run, nil
}

// The keys run.data carries.
const (
	KeyReference = "reference"
	KeyKind      = "kind"
	KeyName      = "name"
	KeyVersion   = "version"
	KeyHandler   = "handler"
	KeyApprovers = "approvers"
)

// DataValue is what a data event run reads as run.data: the file, the version
// it was started for, and who the handler names to approve it.
func DataValue(handler string, f approval.File, approvers []string) map[string]any {
	if approvers == nil {
		approvers = []string{}
	}
	return map[string]any{
		KeyReference: reference(f.Kind, f.ID), KeyKind: f.Kind, KeyName: f.Name, KeyVersion: f.Version, KeyHandler: handler, KeyApprovers: approvers,
	}
}

// cannotRun is why err says the script cannot run, "" when err is nil or a
// failure to find out.
func cannotRun(err error) string {
	if r := schedulefire.Refused(err); r != nil {
		return r.Reason
	}
	return ""
}
