package reviewalert

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// DefaultInterval is how often a queue is evaluated. The thresholds are
// measured in days, so an hourly check is already far finer than the signal
// they watch; the cooldown, not the interval, decides how often mail goes out.
const DefaultInterval = time.Hour

// logKeyError is the structured-logging key for an error value.
const logKeyError = "error"

// Source reports what one review queue is holding. It is the only part of a
// check that differs between queues beyond the strings in the Target.
type Source interface {
	// Pending returns the queue's rollup as of now: how much is waiting and how
	// old the oldest of it is.
	Pending(ctx context.Context, now time.Time) (notification.ReviewQueue, error)
}

// Config carries the checker's dependencies. All are required; New returns
// nil when any is missing, which is how the composition root expresses "this
// deployment has no database" without a second flag.
type Config struct {
	// Target names the queue being watched.
	Target Target
	// Settings holds the operator's threshold and recipients.
	Settings SettingsStore
	// State holds the re-alert marker.
	State StateStore
	// Source reports what is pending.
	Source Source
	// Enqueuer is the notification substrate's trigger-side entry point.
	Enqueuer *notification.Enqueuer
	// Channels sends the alert to the channels the settings name. nil sends
	// it to recipients alone.
	Channels *notifyalert.Sender
	// BaseURL is the portal's public base URL, for the alert's deep link.
	BaseURL string
	// Interval overrides DefaultInterval. Testing hook.
	Interval time.Duration
	// Now overrides time.Now. Testing hook.
	Now func() time.Time
}

// Checker evaluates one pending review queue on a timer and alerts the
// configured recipients when it crosses the threshold.
type Checker struct {
	cfg      Config
	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// New builds a Checker, or nil when a dependency is absent (no database, or
// notifications disabled). A nil Checker's methods are no-ops, so the caller
// brackets Start/Stop unconditionally.
func New(cfg Config) *Checker {
	if cfg.Settings == nil || cfg.State == nil || cfg.Source == nil ||
		cfg.Enqueuer == nil || cfg.Target.Queue == "" {
		return nil
	}
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Checker{cfg: cfg, stopCh: make(chan struct{})}
}

// Start runs the check loop until ctx is canceled or Stop is called. The
// first check runs one interval in rather than at startup, keeping it clear
// of boot: the signal it watches is measured in days, so nothing is lost by
// waiting. What bounds repeat mail is the cooldown claim, which is in the
// database and so survives a restart. Nil-safe.
func (c *Checker) Start(ctx context.Context) {
	if c == nil {
		return
	}
	c.wg.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameReviewQueueAlert, Every: c.cfg.Interval, Stop: c.stopCh,
			Body: func(ctx context.Context) error {
				err := c.Check(ctx)
				if err != nil {
					slog.WarnContext(ctx, "review queue alert check failed", // #nosec G706 -- structured slog call; error sanitized
						"queue", c.cfg.Target.Queue,
						logKeyError, logsan.SanitizeForLog(err.Error()))
				}
				return err
			},
		})
	})
}

// Stop ends the check loop and waits for an in-flight check. Nil-safe and
// idempotent.
func (c *Checker) Stop() {
	if c == nil {
		return
	}
	c.stopOnce.Do(func() { close(c.stopCh) })
	c.wg.Wait()
}

// Check evaluates the queue once and enqueues the alert when it has crossed
// the threshold and the cooldown allows. It is the whole behavior of the
// package; Start only supplies the clock.
func (c *Checker) Check(ctx context.Context) error {
	settings, err := SettingsOf(ctx, c.cfg.Settings, c.cfg.Target)
	if err != nil {
		return err
	}
	if !settings.Deliverable() {
		return nil
	}
	rollup, err := c.cfg.Source.Pending(ctx, c.cfg.Now())
	if err != nil {
		return fmt.Errorf("checking the %s alert queue: %w", c.cfg.Target.Queue, err)
	}
	if !settings.Crossed(rollup.Pending, rollup.OldestAgeDays) {
		// Back under threshold: drop the marker so the next crossing is
		// reported as news rather than waiting out this one's cooldown.
		return c.cfg.State.Clear(ctx) //nolint:wrapcheck // store errors already name their operation
	}
	claimed, err := c.cfg.State.ClaimAlert(ctx, settings.Cooldown(), c.cfg.Now())
	if err != nil {
		return fmt.Errorf("checking the %s alert queue: %w", c.cfg.Target.Queue, err)
	}
	if !claimed {
		return nil
	}
	c.deliver(ctx, settings, rollup)
	return nil
}

// deliver enqueues the alert for every configured recipient. A failure for one
// address is logged and the rest still go out: the claim has already been
// stamped, so a caller that gave up here would suppress the whole cooldown
// window over one bad row.
func (c *Checker) deliver(ctx context.Context, settings Settings, q notification.ReviewQueue) {
	recipients := c.cfg.Channels.People(ctx, settings.Recipients)
	payload := notification.Payload{
		Kind:      c.cfg.Target.Kind,
		ItemTitle: c.cfg.Target.Title,
		Link:      notification.PortalLink(c.cfg.BaseURL, c.cfg.Target.Route),
		Review:    &q,
	}
	queued := 0
	for _, recipient := range recipients {
		// No actor: the platform raised this, not a person. The enqueuer then
		// rate-limits per recipient, which is the right bucket for an alert
		// nobody addressed by hand.
		wrote, err := c.cfg.Enqueuer.Notify(ctx, recipient, c.cfg.Target.Category, payload)
		if err != nil {
			slog.WarnContext(ctx, "review queue alert enqueue failed", // #nosec G706 -- structured slog call; error sanitized
				"queue", c.cfg.Target.Queue,
				logKeyError, logsan.SanitizeForLog(err.Error()))
			continue
		}
		if wrote {
			queued++
		}
	}
	// queued is what was actually written, not what was attempted: a
	// recipient who opted out, or whose enqueue failed, must not read as
	// notified in the log an operator checks after a silent alert.
	// The queue's own key: a channel's repeat window applies to a queue that
	// crosses again soon after its cooldown.
	channels := c.cfg.Channels.Send(ctx, settings.Recipients.Channels, c.cfg.Target.Queue, payload)
	slog.InfoContext(ctx, "review queue alert enqueued",
		"queue", c.cfg.Target.Queue,
		"pending", q.Pending, "oldest_age_days", q.OldestAgeDays,
		"recipients", len(recipients), "queued", queued,
		"channels", len(settings.Recipients.Channels), "channels_queued", channels)
}
