// Package scriptevents enqueues a run of each automation that names a webhook
// source for every event the source stores (#2332). The webhook receiver
// (posted events and form submissions) and the imap poller hand it a source's
// events once they are durable; each event becomes one run with trigger
// event, carrying the event as run.event, executed by the run queue's
// workers under the script's saved author roles, as a scheduled run is.
//
// Nothing runs inline: the sender was answered when the event was stored, and
// enqueuing is one transaction per script that names the source. Which
// scripts name a source is read from memory (Bindings), so a source none
// names costs a delivery no query (#2480). An event that starts no run never
// fails the delivery, which stored it whatever happens to its runs: the
// handler keeps the reason and how many events it has happened to since the
// last run it started (#3193), and the server log the failure itself.
package scriptevents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// DefaultMaxQueued is how many pending event runs a script may hold when
// scripts.events.max_queued names none; an event past it is recorded as
// skipped_backlog.
const DefaultMaxQueued = 100

// defaultTimeout bounds one source's enqueue.
const defaultTimeout = 10 * time.Second

// The keys run.event carries.
const (
	KeyID         = "id"
	KeyType       = "type"
	KeyKey        = "key"
	KeyReceivedAt = "received_at"
	KeySource     = "source"
	KeyPayload    = "payload"
)

// Store enqueues the runs of a source's events (PostgresStore).
type Store interface {
	EnqueueEvents(ctx context.Context, runs []*script.Run, maxQueued int) (EventEnqueue, error)
	// RecordNotRun keeps events that started no run on the script's handler
	// for source, or on every handler for it when scriptID is empty.
	RecordNotRun(ctx context.Context, source, scriptID string, n NotRun) error
}

// Scripts reads a script and the version a run of it executes
// (scriptstore.Store).
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Enqueuer enqueues the runs of a source's events.
type Enqueuer struct {
	Store Store
	// Bindings names the scripts that run for each source, from memory
	// (#2480).
	Bindings *Bindings
	Scripts  Scripts
	// MaxQueued bounds each script's pending event runs; zero is
	// DefaultMaxQueued.
	MaxQueued int
	// Timeout bounds one source's enqueue; zero is ten seconds.
	Timeout time.Duration
	// Environments resolves the version a handler naming an application
	// environment runs (#2696); nil refuses such a handler's runs.
	Environments appenv.Resolver
}

// handlerEnvironments reads the environment a script's handler for a source
// names (PostgresStore).
type handlerEnvironments interface {
	HandlerEnvironment(ctx context.Context, scriptID, source string) (string, error)
}

// environmentOf is the environment the script's handler for source names,
// "" for the last.
func (e *Enqueuer) environmentOf(ctx context.Context, scriptID, source string) (string, error) {
	he, ok := e.Store.(handlerEnvironments)
	if !ok {
		return "", nil
	}
	return he.HandlerEnvironment(ctx, scriptID, source)
}

// Stored enqueues one run of each script that names source for each of
// events, which the source has made durable. It does not return an error:
// the events are stored, and why one started no run is kept on the handler
// (#3193).
func (e *Enqueuer) Stored(ctx context.Context, source string, events []whevent.Event) {
	if e == nil || len(events) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.timeout())
	defer cancel()
	ids, err := e.Bindings.For(ctx, source)
	if err != nil {
		e.notRun(ctx, source, "", events, err)
		return
	}
	for _, id := range ids {
		if err := e.enqueue(ctx, source, id, events); err != nil {
			e.notRun(ctx, source, id, events, err)
		}
	}
}

// enqueue writes the runs of events for one script.
func (e *Enqueuer) enqueue(ctx context.Context, source, scriptID string, events []whevent.Event) error {
	sc, err := e.Scripts.GetByID(ctx, scriptID)
	if err != nil {
		return fmt.Errorf("reading the script: %w", err)
	}
	env, err := e.environmentOf(ctx, scriptID, source)
	if err != nil {
		return err
	}
	v, params, err := Reader{Environments: e.Environments, Saved: e.Scripts}.Resolve(ctx, sc, env)
	if err != nil {
		return err
	}
	runs := make([]*script.Run, 0, len(events))
	for _, ev := range events {
		id, err := pkgsession.GenerateScriptSessionID()
		if err != nil {
			return fmt.Errorf("minting a run id: %w: %w", errNotQueued, err)
		}
		runs = append(runs, &script.Run{
			ID: id, ScriptID: sc.ID, VersionID: v.ID, Version: v.Version,
			Trigger: runstate.TriggerEvent, Params: params,
			// Nobody asked for an event run; its owner is who hears about
			// it, as a schedule's author is for a fire.
			RequestedBy: sc.OwnerEmail,
			EventSource: source, EventID: ev.EventID, Event: Value(source, ev),
			Environment: env,
		})
	}
	got, err := e.Store.EnqueueEvents(ctx, runs, e.maxQueued())
	if err != nil {
		return fmt.Errorf("the events are stored: %w: %w", errNotQueued, err)
	}
	slog.InfoContext(ctx, "scripts: event runs enqueued", "source", logsan.SanitizeForLog(source), "script_id", sc.ID,
		"enqueued", got.Enqueued, "skipped", got.Skipped, "already", got.Already)
	return nil
}

// Value is ev as run.event reads it: its id, type, key, when it was received
// and from which source, and its payload decoded. A payload that is not JSON,
// which a source never stores, is handed over as its text.
func Value(source string, ev whevent.Event) map[string]any {
	var payload any
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		payload = string(ev.Payload)
	}
	return map[string]any{
		KeyID: ev.EventID, KeyType: ev.EventType, KeyKey: ev.Key,
		KeyReceivedAt: ev.ReceivedAt.UTC().Format(time.RFC3339Nano), KeySource: source, KeyPayload: payload,
	}
}

func (e *Enqueuer) maxQueued() int {
	if e.MaxQueued > 0 {
		return e.MaxQueued
	}
	return DefaultMaxQueued
}

func (e *Enqueuer) timeout() time.Duration {
	if e.Timeout > 0 {
		return e.Timeout
	}
	return defaultTimeout
}
