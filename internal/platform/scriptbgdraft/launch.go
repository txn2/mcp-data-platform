package scriptbgdraft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// keyRunID names a background draft's run in its answer and its log lines.
const keyRunID = "run_id"

// reportEvery is how often a running draft's log and progress are written.
const reportEvery = 2 * time.Second

// grace is how long past its deadline a draft still reads as running: the
// time its replica takes to write how it ended. A draft its replica has not
// written for as long reads as stopped too, since a running draft is written
// every reportEvery.
const grace = time.Minute

// graceInterval is grace as Postgres reads an interval.
const graceInterval = "1 minute"

// PerPerson is how many background drafts one person may have running at
// once (#3246), on every replica together.
const PerPerson = 2

// ErrTooMany is a background draft refused because its owner has PerPerson
// running already.
var ErrTooMany = fmt.Errorf("you have %d background drafts running, the most one person may; "+
	"read them with get_run, or stop one with cancel_run, and start the next when one ends", PerPerson)

// MaxBackground is how many background drafts one replica runs at once. A
// draft is an administrator's, but each holds a run's memory for up to an
// hour, so the next one waits for a slot rather than piling on.
const MaxBackground = 4

// ErrBusy is a background draft refused because the replica runs
// MaxBackground already.
var ErrBusy = fmt.Errorf("%d background drafts are already running on this replica; "+
	"read one with get_run and start the next when it ends", MaxBackground)

// Execution runs one draft with long's id, reporter and time limit, and
// returns what run_draft would have answered inline and whether the script
// failed. err is the platform's own failure.
type Execution func(ctx context.Context, long scriptdraft.Long) (draft map[string]any, failed bool, err error)

// Launcher starts background drafts and reads them back.
type Launcher struct {
	store    *Store
	cfg      Config
	settings *Settings
	every    time.Duration
	active   atomic.Int32
}

// NewLauncher returns the launcher over store under cfg, or nil without a
// store: a deployment with nowhere to keep a background draft runs every
// draft inline, held to the default limit.
// kindDraft is the kind get_run and the run listings name a background draft.
const kindDraft = "draft"

// keyStatus is where an answer says how a draft stands.
const keyStatus = "status"

func NewLauncher(store *Store, cfg Config) *Launcher {
	if store == nil {
		return nil
	}
	settings := NewSettings(store.db, cfg)
	if settings == nil {
		settings = &Settings{cfg: cfg}
	}
	return &Launcher{store: store, cfg: cfg, settings: settings, every: reportEvery}
}

// WithSettings is the launcher reading the personas allowed longer drafts
// from s (#3246).
func (l *Launcher) WithSettings(s *Settings) *Launcher {
	if l != nil && s != nil {
		l.settings = s
	}
	return l
}

// allowed is how long persona's members may run a draft, zero for the
// default.
func (l *Launcher) allowed(ctx context.Context, persona string) time.Duration {
	if l == nil {
		return 0
	}
	return l.settings.For(ctx, persona)
}

// config is the launcher's scripts.draft section, the default without one.
func (l *Launcher) config() Config {
	if l == nil {
		return Config{}
	}
	return l.cfg
}

// Plan is Decide under the launcher's configuration and the limit an
// administrator set for persona. A deployment with nowhere to keep a
// background draft runs every draft inline.
func (l *Launcher) Plan(ctx context.Context, seconds int, admin bool, persona string) (limit time.Duration, background bool, note string) {
	limit, background, note = l.config().Decide(seconds, admin, l.allowed(ctx, persona), persona)
	return limit, background && l != nil, note
}

// Max is the longest a draft may run here.
func (l *Launcher) Max() time.Duration { return l.config().Max() }

// Own is the longest the caller may run a draft for (#3246).
func (l *Launcher) Own(ctx context.Context, admin bool, persona string) time.Duration {
	if l == nil {
		return scriptrun.DraftTimeout
	}
	return l.config().Own(admin, l.allowed(ctx, persona))
}

// CancelOwn stops caller's running background draft id and answers what
// cancel_run returns. ok is false for anything else -- not a background
// draft, someone else's, or a failed read, which is logged -- so cancel_run
// answers it as it answers any run it cannot stop for the caller.
func (l *Launcher) CancelOwn(ctx context.Context, id, caller string) (map[string]any, bool) {
	out, ok, err := l.Cancel(ctx, id, caller)
	if err != nil && !errors.Is(err, ErrNotFound) {
		slog.ErrorContext(ctx, "failed to cancel a background draft", "run_id", logsan.SanitizeForLog(id),
			"error", logsan.SanitizeForLog(err.Error()))
	}
	return out, ok && err == nil
}

// Cancel stops one of caller's running background drafts. ok is false when
// id is not a background draft, so cancel_run reads its runs as before; a
// draft of someone else's is answered as not found.
func (l *Launcher) Cancel(ctx context.Context, id, caller string) (out map[string]any, ok bool, err error) {
	if l == nil {
		return nil, false, nil
	}
	run, err := l.store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	if run.Owner != caller {
		return nil, true, ErrNotFound
	}
	done, err := l.store.cancel(ctx, id, caller)
	if err != nil {
		return nil, true, err
	}
	out = map[string]any{
		keyRunID: id, "kind": kindDraft, keyStatus: StatusCanceled,
		"message": "The draft stops at its next report, within a few seconds; get_run reads what it had done.",
	}
	if !done {
		settle(run, time.Now())
		out[keyStatus], out["message"] = run.Status, "The draft had already ended."
	}
	return out, true, nil
}

// Start records a draft and runs it in the background for at most limit,
// returning its run id at once.
func (l *Launcher) Start(ctx context.Context, owner, script string, limit time.Duration, exec Execution) (string, error) {
	if l == nil {
		return "", errors.New("this deployment has nowhere to keep a background draft")
	}
	if l.active.Add(1) > MaxBackground {
		l.active.Add(-1)
		return "", ErrBusy
	}
	id, err := pkgsession.GenerateScriptSessionID()
	if err != nil {
		l.active.Add(-1)
		return "", fmt.Errorf("minting a run id: %w", err)
	}
	run := Run{ID: id, Owner: owner, Script: script, Deadline: time.Now().Add(limit)}
	if err := l.store.start(ctx, run, PerPerson); err != nil {
		l.active.Add(-1)
		return "", err
	}
	go l.execute(context.WithoutCancel(ctx), run, limit, exec)
	return id, nil
}

// execute runs the draft, reporting as it goes, and records how it ended. A
// report that finds the draft canceled stops it.
func (l *Launcher) execute(ctx context.Context, run Run, limit time.Duration, exec Execution) {
	defer l.active.Add(-1)
	live := scriptlive.New(scriptrun.MaxLogBytes, scriptlive.DefaultMaxResultBytes)
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameScriptProgress, Every: l.every, Stop: quit,
			Body: func(ctx context.Context) error { return l.report(ctx, run.ID, live, stop) },
		})
	}()
	draft, failed, err := exec(runCtx, scriptdraft.Long{RunID: run.ID, Live: live, Timeout: limit})
	close(quit)
	<-done

	run.Status = StatusSucceeded
	if failed || err != nil {
		run.Status = StatusFailed
	}
	if err != nil {
		run.Error = err.Error()
	}
	run.Log, _ = live.Log()
	run.Progress = progressJSON(live)
	if draft != nil {
		run.Draft, _ = json.Marshal(draft)
	}
	if err := l.store.finish(ctx, run); err != nil {
		slog.ErrorContext(ctx, "scripts: recording a background draft's end failed", keyRunID, run.ID, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// report writes one snapshot of the draft's log and progress, and stops the
// draft when its owner canceled it.
func (l *Launcher) report(ctx context.Context, id string, live *scriptlive.Live, stop context.CancelFunc) error {
	text, _ := live.Log()
	running, err := l.store.report(ctx, id, text, progressJSON(live))
	if !running {
		stop()
	}
	return err
}

func progressJSON(live *scriptlive.Live) json.RawMessage {
	p := live.Progress()
	if p == nil {
		return nil
	}
	b, _ := json.Marshal(p)
	return b
}

// Read answers get_run for a background draft: ok is false when id is not
// one, so get_run reads its runs as before. A draft is its caller's and an
// administrator's, as an inline draft's answer is the caller's alone.
func (l *Launcher) Read(ctx context.Context, id, caller string, admin bool) (out *Run, ok bool, err error) {
	if l == nil {
		return nil, false, nil
	}
	run, err := l.store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	if run.Owner != caller && !admin {
		return nil, true, ErrNotFound
	}
	settle(run, time.Now())
	return run, true, nil
}

// Begin starts a background draft and renders what run_draft answers: its run
// id and where to read it.
func (l *Launcher) Begin(ctx context.Context, owner, script string, limit time.Duration, exec Execution) (map[string]any, error) {
	id, err := l.Start(ctx, owner, script, limit, exec)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		keyRunID: id, keyStatus: StatusRunning, "timeout_seconds": int(limit / time.Second),
		"message": fmt.Sprintf("The draft runs in the background for up to %s. Read its log and progress with "+
			"command=get_run run_id=%s; once it ends, get_run returns what run_draft would have, its recording among it.", limit, id),
	}, nil
}

// Answer renders get_run for a background draft. ok is false when the run id
// is not one, so get_run reads its runs as before; err is what the caller is
// told instead of an answer.
func (l *Launcher) Answer(ctx context.Context, id, caller string, admin bool) (out map[string]any, ok bool, err error) {
	run, ok, err := l.Read(ctx, id, caller, admin)
	switch {
	case !ok:
		return nil, false, nil
	case errors.Is(err, ErrNotFound):
		return nil, true, errors.New("run not found")
	case err != nil:
		slog.ErrorContext(ctx, "scripts: reading a background draft failed", keyRunID, logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
		return nil, true, errors.New("failed to read the run")
	}
	b, _ := json.Marshal(run)
	_ = json.Unmarshal(b, &out)
	out["kind"] = kindDraft
	return out, true, nil
}

// ByScript answers runs for a name no saved script of the caller's has
// (#3003): the caller's background drafts run under that name, newest first,
// each as get_run reads its status. ok is false when the caller has none, or
// the deployment keeps no background drafts.
func (l *Launcher) ByScript(ctx context.Context, caller, script string, limit int) (out []map[string]any, ok bool, err error) {
	if l == nil {
		return nil, false, nil
	}
	runs, err := l.store.ByScript(ctx, caller, script, limit)
	if err != nil || len(runs) == 0 {
		return nil, false, err
	}
	now := time.Now()
	out = make([]map[string]any, 0, len(runs))
	for i := range runs {
		r := &runs[i]
		settle(r, now)
		row := map[string]any{keyRunID: r.ID, "kind": kindDraft, keyStatus: r.Status, "started_at": r.StartedAt, "deadline": r.Deadline}
		if r.FinishedAt != nil {
			row["finished_at"] = *r.FinishedAt
		}
		if r.Error != "" {
			row["error"] = r.Error
		}
		out = append(out, row)
	}
	return out, true, nil
}

// settle reads a running draft whose replica has stopped as failed.
func settle(run *Run, now time.Time) {
	if run.Status == StatusRunning && stopped(run, now) {
		run.Status, run.Error = StatusFailed, "the replica running the draft stopped before it ended"
	}
}

// stopped reports whether a running draft's replica has stopped: it is past
// its deadline, or has not written the draft for grace.
func stopped(run *Run, now time.Time) bool {
	if now.After(run.Deadline.Add(grace)) {
		return true
	}
	return !run.ReportedAt.IsZero() && now.Sub(run.ReportedAt) > grace
}
