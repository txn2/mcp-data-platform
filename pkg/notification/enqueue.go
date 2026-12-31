package notification

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// Per-actor enqueue caps. Sharing is human-paced: the burst covers a
// collection shared with a large team in one action, while the sustained
// rate bounds the outbound-mail primitive an authenticated account
// represents (attacker-chosen recipient and message text).
const (
	// actorRatePerMinute is the sustained per-actor enqueue rate.
	actorRatePerMinute = 6
	// actorBurst is the per-actor burst allowance.
	actorBurst = 30
)

// Enqueuer is the trigger-side entry point: it writes the row that puts a
// notification in the recipient's Inbox, and consults their preferences for
// whether, and when, it is also emailed (#2906).
//
// Enqueue is a single cheap DB insert; callers on a request path must log a
// returned error and continue — a share or comment never fails because its
// notification could not be queued.
type Enqueuer struct {
	prefs PrefsStore
	queue QueueStore
	daily DailyAt
	now   func() time.Time
	// limiter caps enqueues per actor so one authenticated account is not
	// an unbounded outbound-mail primitive. Per-process; multi-replica
	// deployments multiply the cap by replica count, which still bounds it.
	limiter *ratelimit.Limiter
}

// Guard decides what recipient is given of p (#2907): the link they are
// given in place of p.Link, a page they open, and whether they are told at
// all. Every notification's link must open a page its recipient can open,
// and a person is not told about what their portal areas keep from them.
type Guard func(ctx context.Context, recipient string, p Payload) (link string, tell bool)

// guard is the Guard every Enqueuer in the process writes a person's row
// through; nil writes every row as the caller made it. It is one per process
// rather than one per Enqueuer because an Enqueuer is built where it is used,
// the script worker's and the notify tool's before the portal the guard
// judges by exists, so each reads it at every write.
var guard atomic.Pointer[Guard]

// SetGuard installs the guard every Enqueuer in the process writes a
// person's row through, those built before it included. A nil guard removes
// it.
func SetGuard(g Guard) {
	if g == nil {
		guard.Store(nil)
		return
	}
	guard.Store(&g)
}

// NewEnqueuer creates an Enqueuer. daily is when daily digests are scheduled
// for. Close releases the limiter's
// background goroutine.
func NewEnqueuer(prefs PrefsStore, queue QueueStore, daily DailyAt) *Enqueuer {
	return &Enqueuer{
		prefs:   prefs,
		queue:   queue,
		daily:   daily,
		now:     time.Now,
		limiter: ratelimit.New(ratelimit.Config{RequestsPerMinute: actorRatePerMinute, BurstSize: actorBurst}),
	}
}

// Close stops the limiter's background eviction goroutine. Nil-safe.
func (e *Enqueuer) Close() {
	if e == nil || e.limiter == nil {
		return
	}
	e.limiter.Close()
}

// Notify writes one notification for recipient and reports whether a row was
// written. The row reaches the recipient's Inbox; their preference for its
// category decides whether it is also emailed. Events targeting nobody (empty
// recipient), the actor themselves, or an address that is not a mailbox are
// dropped silently, as are events over the actor's rate limit; all of those
// return queued=false with a nil error. A nil Enqueuer (feature not wired,
// e.g. no database) drops everything.
//
// Callers that fan one event out across several categories must branch on
// queued rather than on the error: a recipient who was dropped here has been
// told nothing, so the caller may still owe them a different notification.
func (e *Enqueuer) Notify(ctx context.Context, recipient, category string, p Payload) (queued bool, err error) {
	return e.NotifyAt(ctx, recipient, category, p, time.Time{})
}

// NotifyAt is Notify for a notification the Inbox shows, and email sends, no
// sooner than visibleAt: a status change's notice waits out the window in
// which the change can be undone (#2908). A zero visibleAt is now.
func (e *Enqueuer) NotifyAt(ctx context.Context, recipient, category string, p Payload, visibleAt time.Time) (queued bool, err error) {
	if e == nil {
		return false, nil
	}
	if !e.allowActor(p.Actor, recipient) {
		return false, nil
	}
	return e.enqueue(ctx, recipient, category, p, row{email: true, visibleAt: visibleAt})
}

// NotifyEither is Notify for a row that is emailed when the recipient wants
// either category emailed: a mention of a person the comment would reach
// anyway is one Inbox row, "mentioned you", and turning Mention email off
// must not cost them the Feedback email they would have had without being
// named.
func (e *Enqueuer) NotifyEither(ctx context.Context, recipient, category, orCategory string, p Payload) (queued bool, err error) {
	if e == nil {
		return false, nil
	}
	if !e.allowActor(p.Actor, recipient) {
		return false, nil
	}
	return e.enqueue(ctx, recipient, category, p, row{email: true, orCategory: orCategory})
}

// NotifyFanout writes p for every recipient of an audience the actor did not
// choose one by one -- the people a target is already shared with, the
// members of a persona -- and returns the recipients a row was written for.
//
// It charges the actor's rate limit once for the whole fan-out rather than
// once per recipient: the size of this audience is a property of the item,
// not something the actor picked, so a comment on a widely-shared asset must
// not exhaust the budget that bounds the addresses they DO pick. Email is
// bounded instead by maxFanout: past it a recipient gets the Inbox row only,
// and the cut is logged with both counts (#2906).
func (e *Enqueuer) NotifyFanout(ctx context.Context, recipients []string, category string, p Payload) []string {
	return e.NotifyFanoutAt(ctx, recipients, category, p, time.Time{})
}

// NotifyFanoutAt is NotifyFanout for rows the Inbox shows, and email sends,
// no sooner than visibleAt (#2908). A zero visibleAt is now.
func (e *Enqueuer) NotifyFanoutAt(ctx context.Context, recipients []string, category string, p Payload, visibleAt time.Time) []string {
	if e == nil || len(recipients) == 0 {
		return nil
	}
	if !e.allowActor(p.Actor, firstOf(recipients)) {
		return nil
	}
	if len(recipients) > maxFanout {
		slog.Warn("notification: fan-out past the email cap; the rest reach the Inbox only", // #nosec G706 -- structured slog call; counts only
			"category", category, "recipients", len(recipients), "emailed", maxFanout)
	}
	var sent []string
	for i, recipient := range recipients {
		queued, err := e.enqueue(ctx, recipient, category, p, row{email: i < maxFanout, visibleAt: visibleAt})
		if err != nil {
			slog.Warn("notification: fan-out enqueue failed", // #nosec G706 -- structured slog call; error sanitized
				"error", logsan.SanitizeForLog(err.Error()))
			continue
		}
		if queued {
			sent = append(sent, recipient)
		}
	}
	return sent
}

// maxFanout bounds how many people one event may email through NotifyFanout.
// It is far above a normal share list and exists so a single comment cannot
// become an unbounded mail amplifier; past it the rest reach the Inbox only.
const maxFanout = 200

// row is how one recipient's row is written: whether it may be emailed at all
// (a fan-out past maxFanout may not), when the Inbox shows it, and a second
// category whose email choice also sends it.
type row struct {
	email      bool
	visibleAt  time.Time
	orCategory string
}

// enqueue writes the recipient's row, reporting whether one was written. It
// performs no rate limiting: that is the caller's choice of per-recipient
// (Notify) or per-event (NotifyFanout).
func (e *Enqueuer) enqueue(ctx context.Context, recipient, category string, p Payload, how row) (bool, error) {
	n, tell, err := e.rowFor(ctx, recipient, category, p, how)
	if err != nil || !tell {
		return false, err
	}
	if err := e.queue.Enqueue(ctx, n); err != nil {
		return false, fmt.Errorf("enqueueing %s notification for %s: %w",
			n.Category, logsan.SanitizeForLog(n.Recipient), err)
	}
	return true, nil
}

// Prepare is the row Notify would write for a notification nobody caused, and
// whether it would write one, for a caller that writes it in the transaction of
// what it reports (#3738). A nil Enqueuer tells nobody.
func (e *Enqueuer) Prepare(ctx context.Context, recipient, category string, p Payload) (n Notification, tell bool, err error) {
	if e == nil {
		return n, false, nil
	}
	return e.rowFor(ctx, recipient, category, p, row{email: true})
}

// rowFor is the recipient's row, and whether they are told at all.
func (e *Enqueuer) rowFor(ctx context.Context, recipient, category string, p Payload, how row) (n Notification, tell bool, err error) {
	// Normalize both sides of the self-check to the bare address: the
	// candidate came from whatever shape a store holds ("Display Name
	// <addr>" is accepted at rest), while the actor is the signed-in
	// caller's address. Comparing the raw strings let an owner recorded in
	// display form receive their own comment (#1100). The normalized form is
	// also what the row stores, so the preference lookup below and the queue
	// key agree on the person.
	recipient = NormalizeAddress(recipient)
	if recipient == "" || (recipient == NormalizeAddress(p.Actor) && !p.OwnAgent) {
		return n, false, nil
	}
	// An address the platform minted for a keyless API key is an identity, not
	// a mailbox (#1345). The check lives here rather than at the trigger sites
	// so it holds for every category -- share, comment, mention, script run,
	// review alert -- through the one seam they all pass through. The drop is
	// silent, like the self-notification drop above: the owner of an
	// agent-saved asset is a recipient of every comment on it, so a warning
	// per event would be its own noise.
	if !Deliverable(recipient) {
		return n, false, nil
	}
	if g := guard.Load(); g != nil {
		link, tell := (*g)(ctx, recipient, p)
		if !tell {
			return n, false, nil
		}
		p.Link = link
	}
	category = categoryFor(p, category)
	n = Notification{Recipient: recipient, Category: category, Payload: p, Status: StatusInbox, VisibleAt: how.visibleAt}
	if how.email {
		mode, err := e.emailMode(ctx, recipient, category, how.orCategory)
		if err != nil {
			return n, false, err
		}
		e.schedule(&n, mode)
	}
	return n, true, nil
}

// emailMode is how recipient chose to be emailed category, or orCategory
// when category is off and orCategory is named.
func (e *Enqueuer) emailMode(ctx context.Context, recipient, category, orCategory string) (string, error) {
	prefs, err := e.prefs.Get(ctx, recipient)
	if err != nil {
		// The recipient is request-supplied and these errors are logged by
		// the trigger sites, so strip control characters before embedding.
		return "", fmt.Errorf("reading notification prefs for %s: %w", logsan.SanitizeForLog(recipient), err)
	}
	mode := prefs.ModeFor(category)
	if mode == ModeOff && orCategory != "" {
		mode = prefs.ModeFor(orCategory)
	}
	return mode, nil
}

// schedule makes n an email by mode: at once (after it becomes visible), in
// the next digest, or not at all.
func (e *Enqueuer) schedule(n *Notification, mode string) {
	switch mode {
	case ModeImmediate:
		n.Status = StatusPending
		n.ScheduledFor = n.VisibleAt
	case ModeDaily:
		n.Status = StatusPending
		n.Digest = true
		n.ScheduledFor = e.daily.Next(laterOf(e.now().UTC(), n.VisibleAt))
	}
}

// laterOf returns the later of two times.
func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// firstOf returns the first entry of a non-empty slice, used as the rate-limit
// fallback key when an event carries no actor.
func firstOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// allowActor applies the per-actor rate limit, logging drops. Actorless
// events fall back to the recipient as the limit key.
func (e *Enqueuer) allowActor(actor, recipient string) bool {
	if e.limiter == nil {
		return true
	}
	key := NormalizeAddress(actor)
	if key == "" {
		key = NormalizeAddress(recipient)
	}
	if e.limiter.Allow(key) {
		return true
	}
	slog.Warn("notification: per-actor rate limit exceeded; dropping", // #nosec G706 -- structured slog call; actor sanitized
		"actor", logsan.SanitizeForLog(key))
	return false
}

// DailyAt is the hour daily digests are sent at, on the clock of Zone; nil is
// UTC.
type DailyAt struct {
	Hour int
	Zone *time.Location
}

// Next returns the next occurrence of the hour strictly after now, in UTC.
func (d DailyAt) Next(now time.Time) time.Time {
	zone := d.Zone
	if zone == nil {
		zone = time.UTC
	}
	now = now.In(zone)
	next := time.Date(now.Year(), now.Month(), now.Day(), d.Hour, 0, 0, 0, zone)
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, d.Hour, 0, 0, 0, zone)
	}
	return next.UTC()
}
