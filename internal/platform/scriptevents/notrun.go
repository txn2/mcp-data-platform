package scriptevents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// recordTimeout bounds writing why events started no run. It is its own,
// because what failed may be the enqueue running out of its time.
const recordTimeout = 2 * time.Second

// What a handler says when the platform, and not the script, is why an event
// started no run. The failure's own text is the server log's alone: it can
// repeat what the database was sent.
const (
	reasonNotRead   = "the platform could not read what the run needs; the server log says why"
	reasonNotQueued = "the platform could not queue the run; the server log says why"
)

// errNotQueued marks a failure to write a run, where any other failure is one
// to read what the run needs.
var errNotQueued = errors.New("queuing the event's runs")

// NotRun is the events a webhook handler stored and could not start a run for
// since the last run it did start (#3193): how many, and the last one. Its
// reason is the platform's own sentence. It names a parameter, an environment
// or the script's state, and never holds the event's payload, a stored value
// or a database's error.
type NotRun struct {
	Count      int       `json:"count" example:"3"`
	EventID    string    `json:"event_id" example:"evt_7c1e90"`
	ReceivedAt time.Time `json:"received_at"`
	Reason     string    `json:"reason" example:"the script is disabled"`
}

// Reader resolves what an event run executes. The enqueuer asks it for every
// event, and a handler is checked and described by it, so the three cannot
// disagree.
type Reader struct {
	Environments appenv.Resolver
	Saved        schedulefire.Versions
}

// Resolve is the version an event run of sc executes in env and the parameters
// it is bound with, or a *schedulefire.RefusedError saying why an event starts
// no run.
func (r Reader) Resolve(ctx context.Context, sc *script.Script, env string) (*script.Version, map[string]any, error) {
	version, err := schedulefire.Version(ctx, r.Environments, sc, env)
	if err != nil {
		return nil, nil, err
	}
	return r.At(ctx, sc, version)
}

// At is the version numbered version of sc and the parameters an event run of
// it is bound with, refused as Resolve refuses.
func (r Reader) At(ctx context.Context, sc *script.Script, version int) (*script.Version, map[string]any, error) {
	v, err := r.Saved.GetVersion(ctx, sc.ID, version)
	if err != nil {
		return nil, nil, fmt.Errorf("reading version %d of the script: %w", version, err)
	}
	if v == nil {
		return nil, nil, refuse("version %d of the script is missing from its history", version)
	}
	params, err := bind(v.Params)
	if err != nil {
		return nil, nil, err
	}
	return v, params, nil
}

// bind is the parameters an event run executes with: every one's default,
// since an event passes none. A required parameter with no default refuses
// the run, and so does a default that does not fit its parameter, whose value
// the refusal does not repeat.
func bind(defs []script.Param) (map[string]any, error) {
	var missing []string
	for _, p := range defs {
		if p.Required && p.Default == nil {
			missing = append(missing, "`"+p.Name+"`")
			continue
		}
		if _, err := script.BindParams([]script.Param{p}, nil); err != nil {
			return nil, refuse("the default of `%s` does not fit its type; correct it in the script", p.Name)
		}
	}
	switch len(missing) {
	case 0:
		return script.BindParams(defs, nil)
	case 1:
		return nil, refuse("the script needs a value for %s, and an event gives it none; give %s a default in the script", missing[0], missing[0])
	}
	return nil, refuse("the script needs values for %s, and an event gives it none; give each a default in the script", strings.Join(missing, ", "))
}

func refuse(format string, args ...any) error {
	return &schedulefire.RefusedError{Reason: fmt.Sprintf(format, args...)}
}

// reasonOf is err as a handler shows it.
func reasonOf(err error) string {
	if r := schedulefire.Refused(err); r != nil {
		return r.Reason
	}
	if errors.Is(err, errNotQueued) {
		return reasonNotQueued
	}
	return reasonNotRead
}

// notRun logs why events started no run of a handler and records it on the
// handler; an empty b.ScriptID is every handler the source has.
func (e *Enqueuer) notRun(ctx context.Context, source string, b Bound, events []whevent.Event, err error) {
	scriptID := b.ScriptID
	level := slog.LevelWarn
	if schedulefire.Refused(err) != nil {
		level = slog.LevelInfo
	}
	slog.Log(ctx, level, "scripts: an event's runs were not enqueued; the event is stored",
		"source", logsan.SanitizeForLog(source), "script_id", scriptID, "environment", logsan.SanitizeForLog(b.Environment), "events", len(events), "reason", logsan.SanitizeForLog(err.Error()))
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	last := events[len(events)-1]
	n := NotRun{Count: len(events), EventID: last.EventID, ReceivedAt: last.ReceivedAt, Reason: reasonOf(err)}
	if err := e.Store.RecordNotRun(ctx, source, b, n); err != nil {
		slog.WarnContext(ctx, "scripts: recording why an event started no run failed",
			"source", logsan.SanitizeForLog(source), "script_id", scriptID, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// recordNotRunSQL counts events against the enabled handlers of a source, one
// handler's (a script's, in an environment) or every one's, and keeps the last.
const recordNotRunSQL = `UPDATE script_webhook_handlers
	   SET not_run_count = not_run_count + $3, not_run_event = $4, not_run_received_at = $5, not_run_reason = $6
	 WHERE source = $1 AND enabled AND ($2::uuid IS NULL OR (script_id = $2::uuid AND environment = $7))`

// clearNotRunSQL is what the next run a handler starts does to its count.
const clearNotRunSQL = `UPDATE script_webhook_handlers
	   SET not_run_count = 0, not_run_event = '', not_run_received_at = NULL, not_run_reason = ''
	 WHERE script_id = $1 AND source = $2 AND environment = $3`

// RecordNotRun adds n to what the handler b keeps for source; an empty
// b.ScriptID records it on every enabled handler for the source.
func (s *PostgresStore) RecordNotRun(ctx context.Context, source string, b Bound, n NotRun) error {
	id := sql.NullString{String: b.ScriptID, Valid: b.ScriptID != ""}
	if _, err := s.db.ExecContext(ctx, recordNotRunSQL, source, id, n.Count, n.EventID, n.ReceivedAt, n.Reason, b.Environment); err != nil {
		return fmt.Errorf("recording the events webhook source %s started no run for: %w", source, err)
	}
	return nil
}
