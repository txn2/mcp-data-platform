package whimap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/mailtrust"
	"github.com/txn2/mcp-data-platform/internal/webhook/receiver"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whwrite"
)

// Tick is how often the poller looks for a source whose poll is due.
const Tick = 15 * time.Second

// The fields several log lines name a source and a failure by.
const (
	logKeySource = "source"
	logKeyError  = "error"
)

// maxPerPoll bounds the messages one poll of one folder files; the rest wait
// for the next poll, oldest first.
const maxPerPoll = 200

// headerBatch is how many messages' headers one FETCH asks for.
const headerBatch = 100

// OutcomeUnreadable is a message skipped because the mail client could not
// read the server's answer about it (#2459), as the source's rejections list
// and webhook_requests_total name it.
const OutcomeUnreadable = "unreadable"

// sessionTimeout bounds one source's whole poll.
const sessionTimeout = 5 * time.Minute

// maxPollBytes is how much message content one poll of a folder reads before it
// files what it has and leaves the rest to the next (#3038): a message may
// carry as much as max_total_bytes, and a poll that ran out of time would file
// none of them.
const maxPollBytes = 128 << 20

// dialTimeout bounds reaching the source's server.
const dialTimeout = 30 * time.Second

// Config assembles a poller.
type Config struct {
	Sources    Sources
	Objects    Objects
	Bucket     string
	Recorder   Recorder
	RawWindows RawWindows
	Marks      MarkStore
	Files      Files
	// Rejections and Metrics record a message skipped as unreadable, and Counts
	// what was filed and skipped by time; any may be nil.
	Rejections Rejections
	Metrics    Metrics
	Counts     Counts
	Lock       Lock
	// Repair is the one-time repair of a source's attachments (#2836), run
	// before a source's first poll after the upgrade; nil runs none.
	Repair *Repairer
	// Rereads are the administrators' re-reads of a folder from a day
	// (#3096), and Events the stored events a re-read skips; a nil Rereads
	// takes up none.
	Rereads RereadStore
	Events  EventReader
	Replica string
	Logger  *slog.Logger
	// Open opens a session; nil is imapmail.Open.
	Open func(ctx context.Context, a imapmail.Account) (*imapmail.Session, error)
	Now  func() time.Time
}

// Poller polls every imap source on its interval.
type Poller struct {
	cfg    Config
	writer *whwrite.Writer
	stop   chan struct{}
	wg     sync.WaitGroup
	// runCtx bounds the re-reads under way, ended by Stop.
	runCtx    context.Context // the background re-reads' lifetime
	runCancel context.CancelFunc

	// maxReread is MaxRereadMessages.
	maxReread int

	mu   sync.Mutex
	last map[string]time.Time
}

// SetStored is what is told each written segment's events from here on: the
// hook the runs of an automation naming the source are enqueued through
// (#2332). It is set before the poller starts.
func (p *Poller) SetStored(fn func(ctx context.Context, source string, events []whevent.Event)) {
	p.writer.SetStored(fn)
}

// New returns a poller, nil when a dependency is missing.
func New(cfg Config) *Poller {
	if cfg.Sources == nil || cfg.Objects == nil || cfg.Recorder == nil || cfg.Marks == nil || cfg.Files == nil || cfg.Lock == nil {
		return nil
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Open == nil {
		cfg.Open = imapmail.Open
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	w := whwrite.New(whwrite.Config{
		Objects: cfg.Objects, Bucket: cfg.Bucket, Recorder: cfg.Recorder, RawWindows: cfg.RawWindows,
		Writer: "imap-" + cfg.Replica, Logger: cfg.Logger, Now: cfg.Now,
	})
	runCtx, runCancel := context.WithCancel(context.Background())
	return &Poller{
		cfg: cfg, writer: w, stop: make(chan struct{}), last: map[string]time.Time{},
		runCtx: runCtx, runCancel: runCancel, maxReread: MaxRereadMessages,
	}
}

// Start runs the poll loop until Stop.
func (p *Poller) Start(ctx context.Context) {
	if p == nil {
		return
	}
	p.wg.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameWebhookIMAPPoll, Every: Tick, Stop: p.stop, Body: p.Pass})
	})
}

// Stop ends the loop and the re-reads under way, and waits for a poll in
// progress. A re-read stopped here is taken up again by a poller once it has
// recorded nothing for a while.
func (p *Poller) Stop() {
	if p == nil {
		return
	}
	close(p.stop)
	p.runCancel()
	p.wg.Wait()
}

// Pass polls every imap source whose interval has passed.
func (p *Poller) Pass(ctx context.Context) error {
	list, err := p.cfg.Sources.List(ctx)
	if err != nil {
		return fmt.Errorf("listing webhook sources: %w", err)
	}
	var errs []error
	for _, src := range list {
		src = src.WithDefaults()
		if !src.Enabled || !src.IsIMAP() || !p.due(src) {
			continue
		}
		if err := p.pollLocked(ctx, src); err != nil {
			errs = append(errs, err)
		}
	}
	if err := p.rereads(ctx, list); err != nil {
		errs = append(errs, err)
	}
	return joined("every source", errs)
}

// joined reports the failed polls of what as one error, nil when there are
// none.
func joined(what string, errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("imap poll of %s: %w", what, errors.Join(errs...))
}

func (p *Poller) due(src whsource.Source) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	last, ok := p.last[src.Name]
	return !ok || p.cfg.Now().Sub(last) >= time.Duration(src.Config.IMAP.PollSeconds)*time.Second
}

func (p *Poller) polled(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last[name] = p.cfg.Now()
}

// pollLocked polls a source under its one-replica lock; a source another
// replica is polling is left to it.
func (p *Poller) pollLocked(ctx context.Context, src whsource.Source) error {
	release, ok, err := p.cfg.Lock(ctx, src.Name)
	if err != nil {
		return fmt.Errorf("locking imap source %s: %w", src.Name, err)
	}
	if !ok {
		return nil
	}
	defer release()
	p.polled(src.Name)
	p.repair(ctx, src)
	return p.Poll(ctx, src)
}

// repair runs src's attachment repair while it is owed. A failure is logged
// and the poll goes ahead: a source's mail is not held up by it, and the next
// poll tries again.
func (p *Poller) repair(ctx context.Context, src whsource.Source) {
	if p.cfg.Repair == nil {
		return
	}
	owed, err := p.cfg.Repair.Owed(ctx, src)
	if err == nil && owed {
		var r RepairReport
		if r, err = p.cfg.Repair.Repair(ctx, src); err == nil {
			level := slog.LevelInfo
			if len(r.Failed) > 0 {
				level = slog.LevelWarn
			}
			p.cfg.Logger.Log(ctx, level, "webhooks: imap attachments repaired", logKeySource, logsan.SanitizeForLog(src.Name),
				"moved", len(r.Moved), "removed_folders", len(r.Removed), "removed_files", r.RemovedFiles(),
				"collapsed_folders", len(r.Collapsed), "collapsed_files", r.CollapsedFiles(),
				"kept", len(r.Kept), "unmoved", len(r.Unmoved), "failed", len(r.Failed))
		}
	}
	if err != nil {
		p.cfg.Logger.WarnContext(ctx, "webhooks: imap attachment repair failed; polling anyway", logKeySource, logsan.SanitizeForLog(src.Name),
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// Poll reads every folder of one source once.
func (p *Poller) Poll(ctx context.Context, src whsource.Source) error {
	ctx, cancel := context.WithTimeout(ctx, sessionTimeout)
	defer cancel()
	s, err := p.cfg.Open(ctx, account(src))
	if err != nil {
		p.recordError(ctx, src, err)
		return fmt.Errorf("imap source %s: %w", src.Name, err)
	}
	defer s.Close() //nolint:errcheck // logout after the poll
	var errs []error
	for _, folder := range src.Config.IMAP.Folders {
		if err := p.pollFolder(ctx, s, src, folder); err != nil {
			p.cfg.Logger.WarnContext(ctx, "webhooks: imap poll failed", logKeySource, logsan.SanitizeForLog(src.Name),
				"folder", logsan.SanitizeForLog(folder), logKeyError, logsan.SanitizeForLog(err.Error()))
			errs = append(errs, err)
		}
	}
	return joined(src.Name, errs)
}

// recordError notes a failed session on every folder's mark.
func (p *Poller) recordError(ctx context.Context, src whsource.Source, cause error) {
	now := p.cfg.Now()
	for _, folder := range src.Config.IMAP.Folders {
		mk, err := p.cfg.Marks.Get(ctx, src.Name, folder)
		if err != nil {
			continue
		}
		mk.LastPolledAt, mk.LastError = &now, cause.Error()
		_ = p.cfg.Marks.Put(ctx, mk)
	}
}

// folderPoll is one folder of one source being read: the session, the
// folder's UID validity, the sender rules and the mark its counts go on.
type folderPoll struct {
	s        *imapmail.Session
	src      whsource.Source
	folder   string
	validity uint32
	policy   mailtrust.Policy
	mark     *Mark
	// skipped are the messages the poll could not read, recorded once its
	// watermark has moved past them.
	skipped []imapmail.Unreadable
	// received is how much message content the poll has read.
	received int64
}

// enough reports whether the poll has read as much as one does: maxPollBytes,
// or half of the session's time, which leaves the rest to file it in.
func (fp *folderPoll) enough(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return fp.received >= maxPollBytes || (ok && time.Until(deadline) < sessionTimeout/2)
}

// pollFolder files the folder's mail above its watermark, oldest first, and
// moves the watermark past what it read.
func (p *Poller) pollFolder(ctx context.Context, s *imapmail.Session, src whsource.Source, folder string) error {
	mk, err := p.cfg.Marks.Get(ctx, src.Name, folder)
	if err != nil {
		return fmt.Errorf("reading the mark of %s: %w", folder, err)
	}
	validity, _, err := s.Examine(folder)
	if err != nil {
		return p.fail(ctx, mk, err)
	}
	if validity != mk.UIDValidity {
		mk.UIDValidity, mk.LastUID = validity, 0
	}
	uids, err := s.Search(imapmail.Criteria{SinceUID: mk.LastUID})
	if err != nil {
		return p.fail(ctx, mk, err)
	}
	if len(uids) > maxPerPoll {
		uids = uids[:maxPerPoll]
	}
	fp := &folderPoll{s: s, src: src, folder: folder, validity: validity, policy: policyOf(*src.Config.IMAP), mark: &mk}
	events, last, err := p.read(ctx, fp, uids)
	if err != nil {
		return p.fail(ctx, mk, err)
	}
	if err := p.write(ctx, src, events); err != nil {
		return p.fail(ctx, mk, err)
	}
	mk.LastUID = max(mk.LastUID, last)
	now := p.cfg.Now()
	mk.Stored += int64(len(events))
	mk.LastPolledAt, mk.LastError = &now, ""
	if err := p.cfg.Marks.Put(ctx, mk); err != nil {
		return fmt.Errorf("writing the mark of %s: %w", folder, err)
	}
	p.skip(ctx, *fp, now)
	p.count(ctx, src.Name, int64(len(events)), int64(len(fp.skipped)))
	return nil
}

// count adds messages filed and skipped now to the source's counts by time, as
// a posted request is counted (#3490).
func (p *Poller) count(ctx context.Context, source string, filed, unreadable int64) {
	if p.cfg.Counts == nil || filed+unreadable == 0 {
		return
	}
	now := p.cfg.Now()
	counts := make([]whstore.Count, 0, 2)
	for outcome, n := range map[string]int64{receiver.OutcomeAccepted: filed, OutcomeUnreadable: unreadable} {
		if n > 0 {
			counts = append(counts, whstore.Count{Source: source, Minute: now, Outcome: outcome, Status: whstore.NoStatus, Count: n})
		}
	}
	if err := p.cfg.Counts.RecordCounts(ctx, counts); err != nil {
		p.cfg.Logger.WarnContext(ctx, "webhooks: counting an imap source's messages", logKeySource, logsan.SanitizeForLog(source),
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// skip records the messages a poll could not read. It runs once the
// watermark has moved past them, so each is recorded once: logged, kept in
// the source's rejections list with its folder, UID and the client's reason,
// and counted. Nothing of the message itself is kept.
func (p *Poller) skip(ctx context.Context, fp folderPoll, at time.Time) {
	if len(fp.skipped) == 0 {
		return
	}
	rejections := make([]whstore.Rejection, 0, len(fp.skipped))
	for _, u := range fp.skipped {
		reason := fmt.Sprintf("folder %s, message uid %d: the mail client could not read the server's answer about it: %s",
			fp.folder, u.UID, u.Reason)
		p.cfg.Logger.WarnContext(ctx, "webhooks: imap message skipped", logKeySource, logsan.SanitizeForLog(fp.src.Name),
			"folder", logsan.SanitizeForLog(fp.folder), "uid", u.UID, "reason", logsan.SanitizeForLog(u.Reason))
		rejections = append(rejections, whstore.Rejection{
			Source: fp.src.Name, At: at, FirstAt: at, Count: 1, Outcome: OutcomeUnreadable, Reason: reason,
		})
		if p.cfg.Metrics != nil {
			p.cfg.Metrics.WebhookRequest(ctx, fp.src.Name, OutcomeUnreadable)
		}
	}
	if p.cfg.Rejections == nil {
		return
	}
	if err := p.cfg.Rejections.RecordRejections(ctx, rejections); err != nil {
		p.cfg.Logger.WarnContext(ctx, "webhooks: recording an imap source's skipped messages", logKeySource,
			logsan.SanitizeForLog(fp.src.Name), logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// fail records a folder's failed poll, leaving its watermark where it was.
func (p *Poller) fail(ctx context.Context, mk Mark, cause error) error {
	now := p.cfg.Now()
	mk.LastPolledAt, mk.LastError = &now, cause.Error()
	if err := p.cfg.Marks.Put(ctx, mk); err != nil {
		return fmt.Errorf("poll failed: %w; recording it failed: %w", cause, err)
	}
	return cause
}

// read turns the messages at uids into events, counting the ones the sender
// rules withhold, and returns the last UID it dealt with: the last of uids, or
// the one it stopped after once it had read enough.
func (p *Poller) read(ctx context.Context, fp *folderPoll, uids []uint32) (events []whevent.Event, last uint32, err error) {
	for start := 0; start < len(uids); start += headerBatch {
		envs, bad, err := fp.s.Headers(uids[start:min(start+headerBatch, len(uids))])
		if err != nil {
			return nil, 0, err
		}
		fp.skipped = append(fp.skipped, bad...)
		got, stopped, err := p.batch(ctx, fp, envs)
		if err != nil {
			return nil, 0, err
		}
		events = append(events, got...)
		if stopped != 0 {
			fp.skipped = slices.DeleteFunc(fp.skipped, func(u imapmail.Unreadable) bool { return u.UID > stopped })
			return events, stopped, nil
		}
	}
	if len(uids) > 0 {
		last = slices.Max(uids)
	}
	return events, last, nil
}

// batch turns the messages of envs into events. stopped is the UID of the one
// the poll had read enough after, 0 when it goes on.
func (p *Poller) batch(ctx context.Context, fp *folderPoll, envs []imapmail.Envelope) (events []whevent.Event, stopped uint32, err error) {
	for _, env := range envs {
		ev, kept, err := p.one(ctx, fp, env)
		if err != nil {
			return nil, 0, err
		}
		if kept {
			events = append(events, ev)
		}
		if fp.enough(ctx) {
			return events, env.UID, nil
		}
	}
	return events, 0, nil
}

// one reads one message, reporting whether it became an event.
func (p *Poller) one(ctx context.Context, fp *folderPoll, env imapmail.Envelope) (ev whevent.Event, kept bool, err error) {
	h, j, v := fp.judge(env)
	switch v {
	case heldNotAllowed:
		fp.mark.HiddenNotAllowed++
		return whevent.Event{}, false, nil
	case heldUnauthenticated:
		fp.mark.HiddenUnauthenticated++
		return whevent.Event{}, false, nil
	}
	ev, err = p.file(ctx, fp, env, h, j)
	return ev, err == nil, err
}

// verdict is what the sender rules make of a message.
type verdict int

// The verdicts: allowed, or held back and why.
const (
	allowed verdict = iota
	heldNotAllowed
	heldUnauthenticated
)

// judge reads a message's headers and applies the source's sender rules to
// them: a poll and a re-read hold back exactly the same mail (#3096). A
// message whose headers do not parse is held back like an unknown sender.
func (fp *folderPoll) judge(env imapmail.Envelope) (imapmail.Headers, mailtrust.Judgment, verdict) {
	h, err := imapmail.ReadHeaders(env.Header)
	if err != nil {
		return h, mailtrust.Judgment{}, heldNotAllowed
	}
	j := fp.policy.Judge(h.From, h.AuthResults)
	switch j.Verdict {
	case mailtrust.Trusted:
		return h, j, allowed
	case mailtrust.NotAuthenticated:
		return h, j, heldUnauthenticated
	default:
		return h, j, heldNotAllowed
	}
}

// file reads an allowed message whole, or by its parts when it is over
// max_message_bytes, and turns it into its event, saving its attachments.
func (p *Poller) file(ctx context.Context, fp *folderPoll, env imapmail.Envelope, h imapmail.Headers, j mailtrust.Judgment) (whevent.Event, error) {
	m := &message{
		src: fp.src, folder: fp.folder, validity: fp.validity, env: env, headers: h, judgment: j,
		parts: func(lim imapmail.PartLimits, file imapmail.FileFunc) (imapmail.PartText, error) {
			return fp.s.ReadParts(env, lim, file)
		},
	}
	if limit := fp.src.Config.IMAP.MaxMessageBytes; env.Size <= limit {
		raw, err := fp.s.Whole(env.UID, limit)
		if err != nil && !errors.Is(err, imapmail.ErrMessageTooLarge) {
			return whevent.Event{}, err
		}
		m.raw, m.received = raw, int64(len(raw))
	}
	ev, err := m.event(ctx, p.cfg.Files, p.cfg.Replica)
	fp.received += m.received
	return ev, err
}

// write files the events as segments through the shared writer.
func (p *Poller) write(ctx context.Context, src whsource.Source, events []whevent.Event) error {
	return p.writer.Write(ctx, src, events)
}

func policyOf(m whsource.IMAP) mailtrust.Policy {
	return mailtrust.Policy{
		Allow: mailtrust.NewAllowlist(m.AllowSenders), RequireAuth: m.AuthRequired(), AuthServID: m.TrustedAuthServID,
	}
}

// account is how a session reaches the source's server.
func account(src whsource.Source) imapmail.Account {
	m := src.Config.IMAP
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: m.Host}
	if m.TLSCABundlePEM != "" {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(m.TLSCABundlePEM))
		cfg.RootCAs = pool
	}
	return imapmail.Account{
		Host: m.Host, Port: m.Port, TLS: m.TLS, Username: src.Auth.Username, Password: src.Auth.Secret,
		TLSConfig: cfg, DialTimeout: dialTimeout,
	}
}
