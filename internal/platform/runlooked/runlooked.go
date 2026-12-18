// Package runlooked records that somebody looked at a failed run (#3170):
// who, when, and what they found. A script whose latest failed run was looked
// at no longer counts as failing, and its next failed run starts a new
// failure, which its owner is told of as a first one.
//
// manage_script mark_looked_at and the run's page in the portal both record
// it here, so who may and what is kept cannot differ between them.
package runlooked

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Command is the manage_script command that records it.
const Command = "mark_looked_at"

// MaxNote is the most characters a note holds.
const MaxNote = 2000

// Why a run was not recorded as looked at. Each reads as the answer to the
// caller.
var (
	ErrNotFound  = errors.New("run not found")
	ErrForbidden = errors.New("only the script's owner or an administrator can mark its runs as looked at")
	ErrNotFailed = errors.New("only a failed run is marked as looked at")
	ErrNote      = fmt.Errorf("note is required: say what you found, in at most %d characters", MaxNote)
	ErrOff       = errors.New("this deployment keeps no script runs")
)

// Request is one run to record as looked at.
type Request struct {
	RunID string
	// ScriptID, when set, is the script the run must belong to.
	ScriptID string
	Note     string
	// By is who looked, as the platform identified them.
	By string
	// May reports whether the caller may change the script.
	May func(*script.Script) bool
	// Visible is set where the caller is already shown that the run exists,
	// so a refusal says they may not rather than that there is no such run.
	Visible bool
}

// Runs reads a run.
type Runs interface {
	GetRun(ctx context.Context, id string) (*script.Run, error)
}

// Scripts reads the script a run belongs to.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
}

// Service records runs as looked at. A nil Service has nowhere to.
type Service struct {
	runs    Runs
	scripts Scripts
	db      *sql.DB
}

// New is the service over db, or nil where there is no database or no run
// history.
func New(db *sql.DB, runs Runs, scripts Scripts) *Service {
	if db == nil || runs == nil || scripts == nil {
		return nil
	}
	return &Service{runs: runs, scripts: scripts, db: db}
}

// Mark records the run as looked at and returns it as it now stands. Marking
// a run again replaces who, when and the note.
func (s *Service) Mark(ctx context.Context, req Request) (*script.Run, *script.Script, error) {
	if s == nil {
		return nil, nil, ErrOff
	}
	note, err := noteText(req.Note)
	if err != nil {
		return nil, nil, err
	}
	run, sc, err := s.markable(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	at, err := s.record(ctx, run.ID, req.By, note)
	if err != nil {
		return nil, nil, err
	}
	run.Looked = &runstate.Looked{At: at, By: req.By, Note: note}
	return run, sc, nil
}

// noteText is the note as it is kept: required, bounded, and text.
func noteText(note string) (string, error) {
	note = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(note, "\x00", ""), ""))
	if note == "" || utf8.RuneCountInString(note) > MaxNote {
		return "", ErrNote
	}
	return note, nil
}

// markable is the run req names and its script, when the caller may change
// the script and the run failed.
func (s *Service) markable(ctx context.Context, req Request) (*script.Run, *script.Script, error) {
	run, err := s.runs.GetRun(ctx, req.RunID)
	if errors.Is(err, script.ErrRunNotFound) || (err == nil && req.ScriptID != "" && run.ScriptID != req.ScriptID) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reading the run: %w", err)
	}
	sc, err := s.scripts.GetByID(ctx, run.ScriptID)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the run's script: %w", err)
	}
	if sc == nil {
		return nil, nil, ErrNotFound
	}
	if refused := req.refusal(run, sc); refused != nil {
		return nil, nil, refused
	}
	return run, sc, nil
}

// refusal is why the caller may not mark run, a run of sc. Somebody who may
// not change the script is told so only of a run they already know exists: one
// they asked for, or are shown.
func (r Request) refusal(run *script.Run, sc *script.Script) error {
	if !r.May(sc) {
		if r.Visible || (r.By != "" && run.RequestedBy == r.By) {
			return ErrForbidden
		}
		return ErrNotFound
	}
	if run.Status != script.RunStatusFailed {
		return ErrNotFailed
	}
	return nil
}

// lookedSQL records who looked at a failed run and, when no later run of the
// script has failed unlooked at, ends the script's open failure incident, in
// one statement: its next failed run then opens another and is told as a
// first failure.
const lookedSQL = `
WITH looked AS (
    UPDATE script_runs
       SET looked_at = NOW(), looked_by = $2, looked_note = $3, updated_at = NOW()
     WHERE id = $1 AND status = 'failed'
    RETURNING id, script_id, created_at, looked_at),
ended AS (
    DELETE FROM script_failure_incidents i
     USING looked l
     WHERE i.script_id = l.script_id
       AND NOT EXISTS (
           SELECT 1 FROM script_runs r
            WHERE r.script_id = l.script_id AND r.status = 'failed' AND r.looked_at IS NULL
              AND (r.created_at, r.id) > (l.created_at, l.id)))
SELECT looked_at FROM looked`

func (s *Service) record(ctx context.Context, runID, by, note string) (time.Time, error) {
	var at time.Time
	err := s.db.QueryRowContext(ctx, lookedSQL, runID, by, note).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return at, ErrNotFailed
	}
	if err != nil {
		return at, fmt.Errorf("recording a run as looked at: %w", err)
	}
	return at.UTC(), nil
}

// Refused reports whether err is an answer to the caller rather than the
// platform failing.
func Refused(err error) bool {
	for _, answer := range []error{ErrNotFound, ErrForbidden, ErrNotFailed, ErrNote, ErrOff} {
		if errors.Is(err, answer) {
			return true
		}
	}
	return false
}

// Fields adds who looked at a run, when, and what they found to out, a run as
// a tool reports it; nothing for a run nobody has looked at.
func Fields(out map[string]any, looked *runstate.Looked) {
	if looked == nil {
		return
	}
	out["looked_at"], out["looked_by"], out["looked_note"] = looked.At.UTC(), looked.By, looked.Note
}

// Answer is Mark as mark_looked_at answers it: the run, the record and what it
// changes, or the refusal.
func (s *Service) Answer(ctx context.Context, req Request) (out map[string]any, refusal string) {
	run, sc, err := s.Mark(ctx, req)
	if Refused(err) {
		return nil, err.Error()
	}
	if err != nil {
		slog.ErrorContext(ctx, "failed to record a run as looked at",
			"run_id", logsan.SanitizeForLog(req.RunID), "error", logsan.SanitizeForLog(err.Error()))
		return nil, "failed to record the run as looked at"
	}
	out = map[string]any{
		"name": sc.Name, "run_id": run.ID, "status": run.Status,
		"message": "Recorded on the run. The script no longer counts as failing for this run; its next failed run starts a new failure.",
	}
	Fields(out, run.Looked)
	return out, ""
}

// Properties is the command's own schema property.
func Properties() map[string]any {
	return map[string]any{"note": map[string]any{
		"type": "string",
		"description": fmt.Sprintf("For %s: what you found and did about the failed run, as plain text, at most %d characters. "+
			"It stays on the run, and get_run shows it with who and when.", Command, MaxNote),
	}}
}
