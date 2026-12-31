package projectrun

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
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

const (
	// every is how often what happened is looked at, and lateEvery how often work
	// that became late is looked for.
	every     = 2 * time.Second
	lateEvery = time.Minute
	// quiet is how long nothing more of a call has to have come before its run
	// starts: a call that changes many items does it in a transaction for each.
	// One that goes on for longest starts a run for what there is.
	quiet   = 2 * time.Second
	longest = time.Minute
	// callsEach and callsAll are how many calls of one handler, and of all of
	// them, one look deals with, and changesEach how many changes one run is told.
	callsEach   = 10
	callsAll    = 200
	changesEach = 1000
	// MaxSteps is how many handlers in a row may have led to a change that starts
	// another run: two that change each other's work items end there.
	MaxSteps = 5
	// MaxInAnHour is how many runs one project may start in an hour.
	MaxInAnHour = 300
)

// Events starts the runs.
type Events struct {
	DB      *sql.DB
	Scripts scriptevents.Scripts
	Reader  scriptevents.Reader
	Rules   *Rules
	Late    *happened.Late
	// Quiet and MaxInAnHour are the constants above, where they are 0.
	Quiet       time.Duration
	MaxInAnHour int

	stop  chan struct{}
	ended []chan struct{}
}

// New is the loop over db.
func New(db *sql.DB, scripts scriptevents.Scripts, environments appenv.Resolver, rules *Rules, today func() time.Time) *Events {
	return &Events{
		DB: db, Scripts: scripts, Rules: rules, Late: &happened.Late{DB: db, Today: today},
		Reader: scriptevents.Reader{Environments: environments, Saved: scripts}, Quiet: quiet, MaxInAnHour: MaxInAnHour,
	}
}

// Start begins looking for what happened.
func (e *Events) Start(ctx context.Context) {
	if e == nil || e.stop != nil {
		return
	}
	e.stop, e.ended = make(chan struct{}), nil
	for _, l := range []bgloop.Loop{
		{Name: bgloop.NameScriptProjectEvents, Every: every, Body: e.Pass},
		{Name: bgloop.NameLateWork, Every: lateEvery, Immediate: true, Body: e.Late.Pass},
	} {
		l.Stop = e.stop
		ended := make(chan struct{})
		e.ended = append(e.ended, ended)
		go func() {
			defer close(ended)
			bgloop.Run(ctx, l)
		}()
	}
}

// Stop ends the loops and waits for the look in progress.
func (e *Events) Stop() {
	if e == nil || e.stop == nil {
		return
	}
	close(e.stop)
	for _, ended := range e.ended {
		<-ended
	}
	e.stop = nil
}

// readySQL is the calls that are over, some of each handler's, the first ones
// first. One whose script has as many runs waiting as it may is left where it is.
const readySQL = `
	WITH calls AS (
		SELECT handler_id, call_id, min(id) AS first FROM project_handler_events GROUP BY handler_id, call_id
		HAVING max(changed_at) <= clock_timestamp() - $1 * INTERVAL '1 millisecond' OR min(changed_at) <= clock_timestamp() - $2 * INTERVAL '1 millisecond'
	), each AS (SELECT *, row_number() OVER (PARTITION BY handler_id ORDER BY first) AS n FROM calls)
	SELECT e.handler_id, e.call_id FROM each e LEFT JOIN script_project_handlers h ON h.id = e.handler_id
	 WHERE e.n <= $3 AND (h.id IS NULL OR $5 > (
	       SELECT COUNT(*) FROM script_runs r WHERE r.script_id = h.script_id AND r.trigger_kind = '` + runstate.TriggerProject + `' AND r.status = 'pending'))
	 ORDER BY e.n, e.first LIMIT $4`

// call is what one call did that one handler runs for.
type call struct{ handler, id string }

// Pass starts the runs of what happened. A call that fails is left for the next
// look, and the rest go on.
func (e *Events) Pass(ctx context.Context) error {
	calls, err := e.ready(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range calls {
		if err := e.one(ctx, c); err != nil {
			slog.WarnContext(ctx, "scripts: starting the run of a project handler failed; it is tried again",
				"handler", c.handler, "error", logsan.SanitizeForLog(err.Error()))
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("starting the runs of what happened in projects: %w", err)
	}
	return nil
}

func (e *Events) ready(ctx context.Context) ([]call, error) {
	const reading = "listing what happened in projects: %w"
	rows, err := e.DB.QueryContext(ctx, readySQL, e.Quiet.Milliseconds(), longest.Milliseconds(), callsEach, callsAll, scriptevents.DefaultMaxQueued)
	if err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	defer func() { _ = rows.Close() }()
	var out []call
	for rows.Next() {
		var c call
		if err := rows.Scan(&c.handler, &c.id); err != nil {
			return nil, fmt.Errorf(reading, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	return out, nil
}

// change is a row with what the run that made it was: the script it ran and the
// handlers that had led to it.
type change struct {
	happened.Row
	script string
	led    []string
}

const changesSQL = `
	SELECT e.id, e.event, e.action, e.project_id, COALESCE(e.change_id, 0), e.subject_kind, e.subject_id, e.item_id, e.from_value, e.to_value,
	       e.value_before, e.value_after, e.actor, e.by_agent, e.run_id, e.changed_at, COALESCE(r.script_id::text, ''), COALESCE(r.data_handlers, '{}')
	  FROM project_handler_events e LEFT JOIN script_runs r ON e.run_id <> '' AND r.id = e.run_id
	 WHERE e.handler_id = $1 AND e.call_id = $2 ORDER BY e.id LIMIT $3`

func (e *Events) changes(ctx context.Context, c call) ([]change, error) {
	const reading = "reading what happened: %w"
	rows, err := e.DB.QueryContext(ctx, changesSQL, c.handler, c.id, changesEach)
	if err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	defer func() { _ = rows.Close() }()
	var out []change
	for rows.Next() {
		var w change
		if err := rows.Scan(&w.ID, &w.Event, &w.Action, &w.Project, &w.Change, &w.SubjectKind, &w.Subject, &w.Item, &w.From, &w.To,
			&w.Before, &w.After, &w.Actor, &w.ByAgent, &w.Run, &w.At, &w.script, pq.Array(&w.led)); err != nil {
			return nil, fmt.Errorf(reading, err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	return out, nil
}

// one deals with one call for one handler: what it comes to is worked out first,
// and written with the call's rows gone.
func (e *Events) one(ctx context.Context, c call) error {
	took, err := e.changes(ctx, c)
	if err != nil || len(took) == 0 {
		return err
	}
	h, err := (&Store{DB: e.DB}).Handler(ctx, c.handler)
	if errors.Is(err, scriptevents.ErrHandlerNotFound) {
		h, err = &Handler{ID: c.handler}, nil
	}
	if err != nil {
		return err
	}
	d := &decision{}
	if h.Enabled {
		if d, err = e.decide(ctx, h, took); err != nil {
			return err
		}
	}
	return e.settle(ctx, h, took, d)
}

// decision is what a call comes to for a handler: a run, a reason for none, or
// the end of the handler. All of them empty is nothing to say: what happened was
// none of the handler's.
type decision struct {
	stop    string
	why     string
	reason  string
	script  *script.Script
	version *script.Version
	params  []byte
	told    []happened.Happened
	led     []string
}

// The kinds of reason a call started no run. The first two are kept for a day
// though the handler runs again: they are what somebody has to see.
const (
	whyChain  = "chain"
	whyLimit  = "limit"
	whyScript = "script"
	whyAccess = "access"
)

func (e *Events) decide(ctx context.Context, h *Handler, took []change) (*decision, error) {
	stop, err := e.Rules.gone(ctx, h)
	if err != nil || stop != "" {
		return &decision{stop: stop}, err
	}
	// What the script's own run changed is not news to it.
	others := slices.DeleteFunc(slices.Clone(took), func(w change) bool { return w.script == h.ScriptID })
	if len(others) == 0 {
		return &decision{}, nil
	}
	sc, err := e.Scripts.GetByID(ctx, h.ScriptID)
	if err != nil {
		return nil, fmt.Errorf("reading the script: %w", err)
	}
	v, params, err := e.Reader.Resolve(ctx, sc, h.Environment)
	if err != nil {
		r := schedulefire.Refused(err)
		if r == nil {
			return nil, err
		}
		return &decision{why: whyScript, reason: r.Reason}, nil
	}
	d := &decision{script: sc, version: v}
	if d.params, err = json.Marshal(params); err != nil {
		return nil, fmt.Errorf("encoding what a project run is given: %w", err)
	}
	return d, e.tell(ctx, h, others, d)
}

// tell reads the changes as the run's author, and keeps those the handler runs
// for. A change that five handlers in a row led to starts nothing.
func (e *Events) tell(ctx context.Context, h *Handler, changes []change, d *decision) error {
	author := e.Rules.Person(d.version.Author, d.version.AuthorRoles)
	rows, led := make([]happened.Row, len(changes)), map[string][]string{}
	for i := range changes {
		rows[i] = changes[i].Row
		led[changes[i].Run] = changes[i].led
	}
	told, err := e.Rules.Happened.Tell(ctx, author, rows)
	if err != nil {
		return err
	}
	told = slices.DeleteFunc(told, func(t happened.Happened) bool { return !t.Meets(h.OnlyWhen) })
	if len(told) == 0 {
		return e.unread(ctx, author, h, d)
	}
	for i := range told {
		if by := led[told[i].Run()]; len(by) > len(d.led) {
			d.led = by
		}
	}
	if len(d.led) >= MaxSteps {
		d.why, d.reason = whyChain, fmt.Sprintf("a chain of automations stopped after %d steps: each of them ran for what the one before it changed", MaxSteps)
		return nil
	}
	d.told = told
	return nil
}

// unread says that the run's author does not open the project the handler is of,
// which is why it starts nothing.
func (e *Events) unread(ctx context.Context, author project.Actor, h *Handler, d *decision) error {
	ok, err := e.Rules.opens(ctx, author, h)
	if err == nil && !ok {
		d.why, d.reason = whyAccess, "whoever saved the automation last does not open the project"
	}
	return err
}

const (
	// takeSQL removes what was dealt with. Another replica that dealt with the
	// same waits here, removes nothing, and leaves it at that.
	takeSQL = `DELETE FROM project_handler_events WHERE id = ANY($1)`
	restSQL = `DELETE FROM project_handler_events WHERE handler_id = $1`
	stopSQL = `UPDATE script_project_handlers SET enabled = FALSE, stopped = $2, updated_at = NOW() WHERE id = $1 AND enabled AND set_by = $3`
	// missedSQL counts events that started no run, from the start again a day
	// after the last one.
	missedSQL = `UPDATE script_project_handlers
	    SET not_run_count = $2 + CASE WHEN not_run_at > NOW() - INTERVAL '1 day' THEN not_run_count ELSE 0 END, not_run_at = NOW(), not_run_why = $3, not_run_reason = $4
	  WHERE id = $1`
	ranSQL = `UPDATE script_project_handlers SET not_run_count = 0, not_run_at = NULL, not_run_why = '', not_run_reason = ''
	  WHERE id = $1 AND not_run_count > 0 AND (not_run_why NOT IN ('` + whyChain + `', '` + whyLimit + `') OR not_run_at < NOW() - INTERVAL '1 day')`

	insertRunSQL = `
		INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind,
		                         status, params, requested_by, fire_time, scheduled_for,
		                         state_revision, state_read, exclusive, queued,
		                         project_event, data_handlers, environment)
		VALUES ($1, $2, $3, $4, '` + runstate.TriggerProject + `', 'pending', $5, $6, NOW(), NOW(),
		        ` + scriptstore.StateAtCreation + `, FALSE,
		        COALESCE((SELECT exclusive_mode <> 'off' FROM scripts WHERE id = $2), FALSE),
		        $7, $8, $9)`
	ofProjectSQL = `INSERT INTO script_project_runs (run_id, project_id, handler_id) SELECT $1, p, $3 FROM unnest($2::text[]) p`
	// oneAtATimeSQL has the runs of a project counted one after the other.
	oneAtATimeSQL = `SELECT pg_advisory_xact_lock(hashtext('script_project_runs'), hashtext(p)) FROM unnest($1::text[]) p ORDER BY hashtext(p)`
	fullSQL       = `SELECT EXISTS (SELECT 1 FROM unnest($1::text[]) p
	  WHERE (SELECT COUNT(*) FROM script_project_runs r WHERE r.project_id = p AND r.started_at > NOW() - INTERVAL '1 hour') >= $2)`
)

// settle writes what d says, once: whoever removes the call's rows does it.
func (e *Events) settle(ctx context.Context, h *Handler, took []change, d *decision) error {
	ids := make([]int64, len(took))
	for i := range took {
		ids[i] = took[i].ID
	}
	started := false
	err := e.within(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, takeSQL, pq.Array(ids))
		if err != nil {
			return fmt.Errorf("taking what happened: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || int(n) != len(ids) {
			return errTaken
		}
		started, err = e.write(ctx, tx, h, len(took), d)
		return err
	})
	if errors.Is(err, errTaken) {
		return nil
	}
	if err == nil && started {
		_, _ = e.DB.ExecContext(ctx, `SELECT pg_notify($1, $2)`, scriptstore.NotifyChannel, h.ScriptID)
	}
	return err
}

// errTaken is a call that another replica dealt with, or that more came of.
var errTaken = errors.New("another replica has it")

func (e *Events) write(ctx context.Context, tx *sql.Tx, h *Handler, count int, d *decision) (started bool, err error) {
	if d.stop != "" {
		slog.InfoContext(ctx, "scripts: a project handler was stopped: whoever set it may not have it any more", "handler", h.ID)
		return false, all(ctx, tx, statement{stopSQL, []any{h.ID, d.stop, h.SetBy}}, statement{restSQL, []any{h.ID}})
	}
	if len(d.told) > 0 {
		full, err := e.full(ctx, tx, d.projects())
		if err != nil {
			return false, err
		}
		if !full {
			return true, d.start(ctx, tx, h)
		}
		d.why, d.reason = whyLimit, fmt.Sprintf("the project started %d runs in the last hour, the most it may", e.MaxInAnHour)
	}
	if d.why == "" {
		return false, nil
	}
	slog.InfoContext(ctx, "scripts: what happened in a project started no run", "handler", h.ID, "events", count, "reason", logsan.SanitizeForLog(d.reason))
	return false, all(ctx, tx, statement{missedSQL, []any{h.ID, count, d.why, d.reason}})
}

func (e *Events) full(ctx context.Context, tx *sql.Tx, projects []string) (full bool, err error) {
	if err = all(ctx, tx, statement{oneAtATimeSQL, []any{pq.Array(projects)}}); err == nil {
		err = tx.QueryRowContext(ctx, fullSQL, pq.Array(projects), e.MaxInAnHour).Scan(&full)
	}
	if err != nil {
		return false, fmt.Errorf("counting the runs of the project: %w", err)
	}
	return full, nil
}

// projects is the projects a run is told of, each once, in one order.
func (d *decision) projects() []string {
	out := make([]string, len(d.told))
	for i := range d.told {
		out[i] = d.told[i].Project.ID
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// The keys run.project_event carries.
const (
	KeyHandler = "handler"
	KeyChanges = "changes"
)

// start writes the run.
func (d *decision) start(ctx context.Context, tx *sql.Tx, h *Handler) error {
	run, err := pkgsession.GenerateScriptSessionID()
	if err != nil {
		return fmt.Errorf("minting a run id: %w", err)
	}
	told, err := json.Marshal(map[string]any{KeyHandler: h.ID, KeyChanges: d.told})
	if err != nil {
		return fmt.Errorf("encoding what happened: %w", err)
	}
	// Nobody asked for the run; its owner is who hears about it, as with an
	// event's.
	return all(ctx, tx,
		statement{insertRunSQL, []any{
			run, d.script.ID, d.version.ID, d.version.Version, d.params, d.script.OwnerEmail,
			told, pq.Array(append(slices.Clone(d.led), h.ID)), h.Environment,
		}},
		statement{ofProjectSQL, []any{run, pq.Array(d.projects()), h.ID}},
		statement{ranSQL, []any{h.ID}})
}

type statement struct {
	query string
	args  []any
}

func all(ctx context.Context, tx *sql.Tx, list ...statement) error {
	for _, s := range list {
		if _, err := tx.ExecContext(ctx, s.query, s.args...); err != nil {
			return fmt.Errorf("writing what came of an event: %w", err)
		}
	}
	return nil
}

func (e *Events) within(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting the run of an event: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("starting the run of an event: %w", err)
	}
	return nil
}
