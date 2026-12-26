package whimap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// The re-read of one folder from a day (#3096).
//
// A poll reads a folder from its watermark, so a message the sender rules held
// back is never read again, even after allow_senders names its sender. A
// re-read reads one folder's messages since a day an administrator chooses,
// under the source's rules as they are now (judge, the one a poll applies),
// files the ones they allow and skips each whose event is already stored. It
// leaves the folder's watermark and counts where they are.
//
// The request records the re-read as waiting; the poller of every replica
// looks for one on each pass and takes it up under the source's poll lock, so
// a re-read never runs beside a poll of its source, wherever the request
// landed. It runs in the background, records its progress after each batch,
// and ends finished or failed with a sentence of the platform's own: nothing
// a mail server says reaches the re-read's record, so the mailbox's sign-in
// never does either.

// MaxRereadDays is how far back a re-read may start.
const MaxRereadDays = 365

// MaxRereadMessages is the most messages one re-read reads, oldest first.
const MaxRereadMessages = 10_000

// rereadTimeout bounds one re-read.
const rereadTimeout = 2 * time.Hour

// storedSlack widens the windows read for stored events past the re-read's
// day: a server's SINCE compares days in its own time zone.
const storedSlack = 48 * time.Hour

// RereadStore is where the re-reads are kept.
type RereadStore interface {
	Owed(ctx context.Context) ([]Reread, error)
	// Record writes how r stands, and reports whether it is to stop: somebody
	// asked for it, or a newer re-read of the source replaced it.
	Record(ctx context.Context, r Reread) (stop bool, err error)
}

// The sentences a re-read that stopped records.
const (
	stopSignIn   = "The mailbox rejected the sign-in."
	stopReach    = "The mailbox server did not respond."
	stopAnswer   = "The mailbox stopped responding while the folder was being read."
	stopTime     = "The import was stopped after two hours."
	stopFiling   = "A message could not be saved. See the server log for details."
	stopStored   = "The existing messages could not be loaded. See the server log for details."
	stopTurnOff  = "The source was turned off."
	stopNoFolder = "This folder is no longer part of the source."
	stopNotIMAP  = "The source is not a mailbox source."
)

// errStopAsked ends a re-read somebody stopped, or that another replaced (#3495).
var errStopAsked = errors.New("the re-read was asked to stop")

// rereadError is a re-read that stopped: the sentence it records and the
// cause, which only the server log is told.
type rereadError struct {
	say   string
	cause error
}

func (e *rereadError) Error() string { return e.say + ": " + e.cause.Error() }
func (e *rereadError) Unwrap() error { return e.cause }

// stopped wraps cause with the sentence a re-read records for it.
func stopped(say string, cause error) error {
	if errors.Is(cause, context.DeadlineExceeded) {
		say = stopTime
	}
	return &rereadError{say: say, cause: cause}
}

// rereads takes up every re-read owed to an imap source this replica can lock
// now: each runs in the background holding the source's poll lock. A source
// another replica or a poll holds is left for a later pass.
func (p *Poller) rereads(ctx context.Context, list []whsource.Source) error {
	if p.cfg.Rereads == nil {
		return nil
	}
	owed, err := p.cfg.Rereads.Owed(ctx)
	if err != nil {
		return fmt.Errorf("listing imap re-reads: %w", err)
	}
	sources := make(map[string]whsource.Source, len(list))
	for _, src := range list {
		sources[src.Name] = src.WithDefaults()
	}
	var errs []error
	for _, r := range owed {
		if err := p.takeUp(ctx, sources, r); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("taking up imap re-reads: %w", err)
	}
	return nil
}

// takeUp starts r when its source can be locked, or records why it cannot
// run at all.
func (p *Poller) takeUp(ctx context.Context, sources map[string]whsource.Source, r Reread) error {
	src, ok := sources[r.Source]
	if refusal := rereadRefusal(src, ok, r.Folder); refusal != "" {
		return p.finish(ctx, &r, &rereadError{say: refusal, cause: errors.New(refusal)})
	}
	release, ok, err := p.cfg.Lock(ctx, src.Name)
	if err != nil {
		return fmt.Errorf("locking imap source %s for its re-read: %w", src.Name, err)
	}
	if !ok {
		return nil
	}
	p.wg.Go(func() {
		defer release()
		_ = p.Reread(p.runCtx, src, r)
	})
	return nil
}

// rereadRefusal is why a re-read of folder of src cannot run, "" when it can.
func rereadRefusal(src whsource.Source, found bool, folder string) string {
	switch {
	case !found || !src.IsIMAP():
		return stopNotIMAP
	case !src.Enabled:
		return stopTurnOff
	case !hasFolder(src, folder):
		return stopNoFolder
	}
	return ""
}

func hasFolder(src whsource.Source, folder string) bool {
	return slices.Contains(src.Config.IMAP.Folders, folder)
}

// Reread runs r on src, the caller holding src's poll lock, and returns it as
// it ended. Its state is recorded as it goes.
func (p *Poller) Reread(ctx context.Context, src whsource.Source, r Reread) Reread {
	ctx, cancel := context.WithTimeout(ctx, rereadTimeout)
	defer cancel()
	r.State, r.Error, r.FinishedAt = RereadRunning, "", nil
	r.Read, r.Total, r.Counts, r.Limited, r.ContinueFrom = 0, 0, RereadCounts{}, false, ""
	stop, err := p.cfg.Rereads.Record(ctx, r)
	if stop {
		return r
	}
	if err != nil {
		p.cfg.Logger.WarnContext(ctx, "webhooks: recording an imap re-read", logKeySource, logsan.SanitizeForLog(src.Name),
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
	run := &rereadRun{p: p, src: src, r: &r}
	if err := p.finish(context.WithoutCancel(ctx), &r, run.read(ctx)); err != nil {
		p.cfg.Logger.WarnContext(ctx, "webhooks: recording an imap re-read", logKeySource, logsan.SanitizeForLog(src.Name),
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
	return r
}

// finish records r finished, or failed with err's sentence, and logs it. The
// log line names the source, folder and counts, and the cause with the
// source's sign-in taken out of it.
func (p *Poller) finish(ctx context.Context, r *Reread, err error) error {
	now := p.cfg.Now()
	r.FinishedAt, r.State = &now, RereadFinished
	if errors.Is(err, errStopAsked) {
		r.State, err = RereadStopped, nil
	}
	attrs := []any{
		logKeySource, logsan.SanitizeForLog(r.Source), "folder", logsan.SanitizeForLog(r.Folder), "since", r.Since,
		"read", r.Read, "filed", r.Counts.Filed, "already_filed", r.Counts.AlreadyFiled,
		"not_allowed", r.Counts.NotAllowed, "unauthenticated", r.Counts.Unauthenticated, "unreadable", r.Counts.Unreadable,
	}
	if err != nil {
		r.State, r.Error = RereadFailed, stopAnswer
		if stop, ok := errors.AsType[*rereadError](err); ok {
			r.Error = stop.say
		}
		p.cfg.Logger.WarnContext(ctx, "webhooks: imap re-read stopped",
			append(attrs, "reason", r.Error, logKeyError, logsan.SanitizeForLog(err.Error()))...)
	} else {
		p.cfg.Logger.InfoContext(ctx, "webhooks: imap re-read "+r.State, attrs...)
	}
	if _, rerr := p.cfg.Rereads.Record(ctx, *r); rerr != nil {
		return fmt.Errorf("recording the re-read of %s: %w", r.Source, rerr)
	}
	return nil
}

// rereadRun is one re-read under way.
type rereadRun struct {
	p      *Poller
	src    whsource.Source
	r      *Reread
	fp     *folderPoll
	stored *storedIDs
	events []whevent.Event
}

// read opens the mailbox, lists the folder's messages since the day and
// files them batch by batch.
func (run *rereadRun) read(ctx context.Context) error {
	day, err := run.r.Day()
	if err != nil {
		return stopped(stopAnswer, err)
	}
	run.stored, err = newStoredIDs(ctx, run.p.cfg.Events, run.src, day.Add(-storedSlack))
	if err != nil {
		return stopped(stopStored, err)
	}
	s, err := run.p.cfg.Open(ctx, account(run.src))
	if err != nil {
		if errors.Is(err, imapmail.ErrLogin) {
			return stopped(stopSignIn, run.scrub(err))
		}
		return stopped(stopReach, run.scrub(err))
	}
	defer s.Close() //nolint:errcheck // logout after the re-read
	validity, _, err := s.Examine(run.r.Folder)
	if err != nil {
		return stopped(stopAnswer, run.scrub(err))
	}
	uids, err := s.Search(imapmail.Criteria{Since: day})
	if err != nil {
		return stopped(stopAnswer, run.scrub(err))
	}
	if uids, err = run.within(s, uids); err != nil {
		return stopped(stopAnswer, run.scrub(err))
	}
	run.fp = &folderPoll{s: s, src: run.src, folder: run.r.Folder, validity: validity, policy: policyOf(*run.src.Config.IMAP), mark: &Mark{}}
	for start := 0; start < len(uids); start += headerBatch {
		if err := run.batch(ctx, uids[start:min(start+headerBatch, len(uids))]); err != nil {
			return err
		}
	}
	return nil
}

// within is the messages of uids one re-read reads: all of them, or the
// MaxRereadMessages that arrived first, with the day the first one left out
// arrived as the day to go on from (#3495). It records how many it reads.
func (run *rereadRun) within(s *imapmail.Session, uids []uint32) ([]uint32, error) {
	if len(uids) > run.p.maxReread {
		order, err := s.Arrivals(uids)
		if err != nil {
			return nil, err
		}
		if len(order) > run.p.maxReread {
			run.r.Limited, run.r.ContinueFrom = true, order[run.p.maxReread].At.UTC().Format(time.DateOnly)
			order = order[:run.p.maxReread]
		}
		uids = make([]uint32, 0, len(order))
		for _, a := range order {
			uids = append(uids, a.UID)
		}
		slices.Sort(uids)
	}
	run.r.Total = int64(len(uids))
	return uids, nil
}

// batch reads one batch's messages, files what they allow and records the
// re-read's progress.
func (run *rereadRun) batch(ctx context.Context, uids []uint32) error {
	envs, bad, err := run.fp.s.Headers(uids)
	if err != nil {
		return stopped(stopAnswer, run.scrub(err))
	}
	run.r.Read += int64(len(bad))
	run.r.Counts.Unreadable += int64(len(bad))
	for _, env := range envs {
		if err := run.one(ctx, env); err != nil {
			return err
		}
		if run.fp.received >= maxPollBytes {
			if err := run.flush(ctx); err != nil {
				return err
			}
		}
	}
	if err := run.flush(ctx); err != nil {
		return err
	}
	run.p.count(ctx, run.src.Name, 0, int64(len(bad)))
	stop, err := run.p.cfg.Rereads.Record(ctx, *run.r)
	if err != nil {
		return stopped(stopFiling, err)
	}
	if stop {
		return errStopAsked
	}
	return nil
}

// one applies the poll's rules to one message, skips it when its event is
// stored, and reads it into an event otherwise.
func (run *rereadRun) one(ctx context.Context, env imapmail.Envelope) error {
	run.r.Read++
	h, j, v := run.fp.judge(env)
	switch v {
	case heldNotAllowed:
		run.r.Counts.NotAllowed++
		return nil
	case heldUnauthenticated:
		run.r.Counts.Unauthenticated++
		return nil
	}
	id := eventID(h, run.fp.folder, run.fp.validity, env.UID)
	has, err := run.stored.has(ctx, id, arrivedAt(env, h))
	if err != nil {
		return stopped(stopStored, err)
	}
	if has {
		run.r.Counts.AlreadyFiled++
		return nil
	}
	ev, err := run.p.file(ctx, run.fp, env, h, j)
	if err != nil {
		return stopped(stopFiling, run.scrub(err))
	}
	run.events = append(run.events, ev)
	run.stored.add(id)
	return nil
}

// flush writes the events read so far, counting them filed.
func (run *rereadRun) flush(ctx context.Context) error {
	run.fp.received = 0
	if len(run.events) == 0 {
		return nil
	}
	if err := run.p.write(ctx, run.src, run.events); err != nil {
		return stopped(stopFiling, run.scrub(err))
	}
	run.r.Counts.Filed += int64(len(run.events))
	run.p.count(ctx, run.src.Name, int64(len(run.events)), 0)
	run.events = run.events[:0]
	return nil
}

// minSignInToHide is the shortest username or secret taken out of an error:
// a shorter one says nothing and is part of other words.
const minSignInToHide = 4

// scrub takes the source's username and secret out of an error's text before
// the server log is told it (#3096). A mail server's errors do not repeat a
// password, and a login refusal names the account.
func (run *rereadRun) scrub(err error) error {
	text := err.Error()
	for _, s := range []string{run.src.Auth.Secret, run.src.Auth.PreviousSecret, run.src.Auth.Username} {
		if len(s) >= minSignInToHide {
			text = strings.ReplaceAll(text, s, "(the source's sign-in)")
		}
	}
	return &scrubbed{text: text, err: err}
}

// scrubbed is an error whose text has had the sign-in taken out, still
// matching what it wraps.
type scrubbed struct {
	text string
	err  error
}

func (e *scrubbed) Error() string { return e.text }
func (e *scrubbed) Unwrap() error { return e.err }

// storedIDs is the event ids a source already holds around the times asked
// about, read window by window as a message's time first needs one.
type storedIDs struct {
	events  EventReader
	src     whsource.Source
	windows []whstore.Window
	read    map[time.Time]bool
	ids     map[string]bool
}

// newStoredIDs lists the source's live windows from since on.
func newStoredIDs(ctx context.Context, events EventReader, src whsource.Source, since time.Time) (*storedIDs, error) {
	st := &storedIDs{events: events, src: src, read: map[time.Time]bool{}, ids: map[string]bool{}}
	if events == nil {
		return st, nil
	}
	live, err := events.Live(ctx, src.Name)
	if err != nil {
		return nil, fmt.Errorf("listing the windows of %s: %w", src.Name, err)
	}
	for _, w := range live {
		if !w.Start.Add(w.Length).Before(since) {
			st.windows = append(st.windows, w)
		}
	}
	return st, nil
}

// has reports whether an event with id is stored in a window holding at.
func (st *storedIDs) has(ctx context.Context, id string, at time.Time) (bool, error) {
	for _, w := range st.windows {
		if at.Before(w.Start) || !at.Before(w.Start.Add(w.Length)) || st.read[w.Start] {
			continue
		}
		events, err := st.events.WindowEvents(ctx, st.src, w)
		if err != nil {
			return false, fmt.Errorf("reading the events of %s: %w", st.src.Name, err)
		}
		st.read[w.Start] = true
		for _, e := range events {
			st.ids[e.EventID] = true
		}
	}
	return st.ids[id], nil
}

// add records an event this re-read filed, so a second copy of its message
// in the folder is skipped.
func (st *storedIDs) add(id string) { st.ids[id] = true }

// The states a re-read is in (#3096).
const (
	// RereadWaiting is a re-read asked for and not yet taken up by the
	// replica that polls its source.
	RereadWaiting = "waiting"
	// RereadRunning is a re-read reading its folder.
	RereadRunning = "running"
	// RereadFinished is a re-read that read every message it was to.
	RereadFinished = "finished"
	// RereadFailed is a re-read that stopped; Error says why.
	RereadFailed = "failed"
	// RereadStopped is a re-read an administrator stopped (#3495): what it
	// filed until then stays.
	RereadStopped = "stopped"
)

// rereadStale is how long a running re-read may go without recording its
// progress before it is taken to have stopped with the replica running it,
// and is taken up again. A re-read records its progress after every batch of
// headerBatch messages, which takes far less.
const rereadStale = 10 * time.Minute

// ErrRereadRunning refuses a re-read of a source that has one waiting or
// running.
var ErrRereadRunning = errors.New("a re-read of this source is already running")

// RereadCounts are what a re-read did with each message it read, by reason.
type RereadCounts struct {
	// Filed are the messages the source's rules allow now, filed as events.
	Filed int64 `json:"filed"`
	// AlreadyFiled are the allowed messages whose event was already stored.
	AlreadyFiled int64 `json:"already_filed"`
	// NotAllowed are held back because allow_senders does not name the
	// sender, or the headers could not be read, as a poll holds them back.
	NotAllowed int64 `json:"not_allowed"`
	// Unauthenticated are held back because the receiving server recorded no
	// pass for the sender.
	Unauthenticated int64 `json:"unauthenticated"`
	// Unreadable are the messages the mail client could not read the
	// server's answer about.
	Unreadable int64 `json:"unreadable"`
}

// Reread is the latest re-read of one folder of an imap source: who started
// it, the folder and the day it reads from, its state and its counts. It holds
// nothing of a message and nothing of the mailbox's sign-in.
type Reread struct {
	Source string `json:"source"`
	Folder string `json:"folder"`
	// Since is the day the re-read reads from, YYYY-MM-DD.
	Since      string     `json:"since" example:"2026-12-01"`
	StartedBy  string     `json:"started_by"`
	StartedAt  time.Time  `json:"started_at"`
	State      string     `json:"state" example:"running"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Read is how many messages the re-read has read.
	Read int64 `json:"read"`
	// Total is how many messages it has to read, 0 until it has asked.
	Total  int64        `json:"total"`
	Counts RereadCounts `json:"counts"`
	// Limited is set when the folder held more messages since the day than
	// one re-read reads (MaxRereadMessages): the rest are left.
	Limited bool `json:"limited"`
	// ContinueFrom is the day another re-read goes on from then: messages of
	// that day that are filed already are skipped (#3495).
	ContinueFrom string `json:"continue_from,omitempty" example:"2026-12-09"`
	// Error is why a failed re-read stopped, in the platform's words.
	Error string `json:"error,omitempty"`
}

// Day is the first moment of the day the re-read reads from, UTC.
func (r Reread) Day() (time.Time, error) {
	d, err := time.Parse(time.DateOnly, r.Since)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the re-read's day: %w", err)
	}
	return d, nil
}

// Rereads stores each source's latest re-read in webhook_imap_rereads.
type Rereads struct {
	db  *sql.DB
	now func() time.Time
}

// NewRereads returns the store, nil without a database.
func NewRereads(db *sql.DB) *Rereads {
	if db == nil {
		return nil
	}
	return &Rereads{db: db, now: time.Now}
}

const rereadColumns = `source, folder, to_char(since, 'YYYY-MM-DD'), started_by, started_at, state, updated_at,
	finished_at, read, filed, already_filed, not_allowed, unauthenticated, unreadable, limited, error, total,
	COALESCE(to_char(continue_from, 'YYYY-MM-DD'), '')`

func scanReread(row interface{ Scan(dest ...any) error }) (Reread, error) {
	var r Reread
	c := &r.Counts
	err := row.Scan(&r.Source, &r.Folder, &r.Since, &r.StartedBy, &r.StartedAt, &r.State, &r.UpdatedAt,
		&r.FinishedAt, &r.Read, &c.Filed, &c.AlreadyFiled, &c.NotAllowed, &c.Unauthenticated, &c.Unreadable,
		&r.Limited, &r.Error, &r.Total, &r.ContinueFrom)
	return r, err
}

// Start records a waiting re-read of source, replacing the source's last
// one, unless one is waiting or running: then ErrRereadRunning. A running one
// that has recorded nothing for rereadStale has stopped, and is replaced.
func (s *Rereads) Start(ctx context.Context, r Reread) (Reread, error) {
	row := s.db.QueryRowContext(ctx,
		`INSERT INTO webhook_imap_rereads (source, folder, since, started_by, started_at, state, updated_at)
		 VALUES ($1, $2, $3::date, $4, $5, 'waiting', $5)
		 ON CONFLICT (source) DO UPDATE SET
		   folder = EXCLUDED.folder, since = EXCLUDED.since, started_by = EXCLUDED.started_by,
		   started_at = EXCLUDED.started_at, state = 'waiting', updated_at = EXCLUDED.updated_at,
		   finished_at = NULL, read = 0, filed = 0, already_filed = 0, not_allowed = 0,
		   unauthenticated = 0, unreadable = 0, limited = false, error = '',
		   total = 0, continue_from = NULL, stop_asked = false
		 WHERE webhook_imap_rereads.state NOT IN ('waiting', 'running')
		    OR webhook_imap_rereads.updated_at < $5 - make_interval(secs => $6)
		 RETURNING `+rereadColumns,
		r.Source, r.Folder, r.Since, r.StartedBy, s.now().UTC(), rereadStale.Seconds())
	out, err := scanReread(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Reread{}, ErrRereadRunning
	}
	if err != nil {
		return Reread{}, fmt.Errorf("recording the re-read of %s: %w", r.Source, err)
	}
	return out, nil
}

// Get returns source's latest re-read, nil when it has had none.
func (s *Rereads) Get(ctx context.Context, source string) (*Reread, error) {
	r, err := scanReread(s.db.QueryRowContext(ctx,
		`SELECT `+rereadColumns+` FROM webhook_imap_rereads WHERE source = $1`, source))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no re-read yet
	}
	if err != nil {
		return nil, fmt.Errorf("reading the re-read of %s: %w", source, err)
	}
	return &r, nil
}

// Owed lists the re-reads a poller is to take up: every one waiting, and
// every one running that has recorded nothing for rereadStale.
func (s *Rereads) Owed(ctx context.Context) ([]Reread, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+rereadColumns+` FROM webhook_imap_rereads
		  WHERE state = 'waiting' OR (state = 'running' AND updated_at < $1)
		  ORDER BY started_at`, s.now().UTC().Add(-rereadStale))
	if err != nil {
		return nil, fmt.Errorf("listing the re-reads owed: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []Reread{}
	for rows.Next() {
		r, err := scanReread(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning a re-read: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating the re-reads owed: %w", err)
	}
	return out, nil
}

// ErrNoReread refuses to stop a re-read that is not waiting or running.
var ErrNoReread = errors.New("no re-read of this source is running")

// Stop ends source's re-read (#3495): one still waiting, or whose replica went
// away, is stopped now, and one running at its next batch of messages.
func (s *Rereads) Stop(ctx context.Context, source string) (Reread, error) {
	now := s.now().UTC()
	row := s.db.QueryRowContext(ctx,
		`UPDATE webhook_imap_rereads SET stop_asked = true,
		   state = CASE WHEN state = 'waiting' OR updated_at < $3 THEN 'stopped' ELSE state END,
		   finished_at = CASE WHEN state = 'waiting' OR updated_at < $3 THEN $2::timestamptz ELSE finished_at END
		 WHERE source = $1 AND state IN ('waiting', 'running')
		 RETURNING `+rereadColumns, source, now, now.Add(-rereadStale))
	r, err := scanReread(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Reread{}, ErrNoReread
	}
	if err != nil {
		return Reread{}, fmt.Errorf("stopping the re-read of %s: %w", source, err)
	}
	return r, nil
}

// Record writes a re-read's state, progress and counts, stamping updated_at,
// and reports whether it is to stop. It writes only the re-read started at
// r.StartedAt while that one is not over, so a re-read replaced by a newer one
// or stopped meanwhile overwrites nothing.
func (s *Rereads) Record(ctx context.Context, r Reread) (stop bool, err error) {
	c := r.Counts
	err = s.db.QueryRowContext(ctx,
		`UPDATE webhook_imap_rereads SET
		   state = $3, updated_at = $4, finished_at = $5, read = $6, filed = $7, already_filed = $8,
		   not_allowed = $9, unauthenticated = $10, unreadable = $11, limited = $12, error = $13,
		   total = $14, continue_from = NULLIF($15, '')::date
		 WHERE source = $1 AND started_at = $2 AND state IN ('waiting', 'running')
		 RETURNING stop_asked`,
		r.Source, r.StartedAt, r.State, s.now().UTC(), r.FinishedAt, r.Read, c.Filed, c.AlreadyFiled,
		c.NotAllowed, c.Unauthenticated, c.Unreadable, r.Limited, r.Error, r.Total, r.ContinueFrom).Scan(&stop)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording the re-read of %s: %w", r.Source, err)
	}
	return stop, nil
}
