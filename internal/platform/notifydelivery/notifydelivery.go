// Package notifydelivery assembles the email-notification substrate into one
// startable handle: the settings, preference, and queue stores, the
// trigger-side enqueuer, the renderer and SMTP sender, and the send worker
// with its LISTEN/NOTIFY wakeup adapter.
//
// It is the only place that names every layer of the substrate at once. Each
// layer is a package of its own (pkg/notification for the domain,
// pkg/notification/smtp for the mail-server settings, internal/notification/*
// for persistence, rendering, transport and the worker) and knows only the
// layers below it; the composition happens here.
//
// The package must not import pkg/platform. The composition root (the HTTP
// server, which owns the portal and admin surfaces the feature serves)
// passes in the *sql.DB, DSN, encryptor, and branding values it already
// holds, and brackets Start/Stop around its serve loop.
package notifydelivery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/notification/notifypost"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyworker"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// logKeyError is the structured-logging key for an error value.
const logKeyError = "error"

// Config carries everything the substrate needs. No platform types.
type Config struct {
	// DB is the shared platform database pool. Required.
	DB *sql.DB
	// DSN is the raw database DSN for the LISTEN connection. Empty disables
	// LISTEN/NOTIFY; the worker degrades to poll-only.
	DSN string
	// Encryptor protects the SMTP password at rest. Required (may be a
	// nil-wrapping passthrough when encryption is disabled).
	Encryptor smtp.StringEncryptor
	// Branding is the deployment identity emails render with.
	Branding notifyrender.Branding
	// Daily is when daily digests are scheduled for.
	Daily notification.DailyAt
	// InboxRetention is how long a notification addressed to a person is
	// kept in their Inbox (#2906). Zero is 90 days.
	InboxRetention time.Duration
	// UnsubscribeURL builds the no-login unsubscribe link for a recipient
	// address (#1001) and the category its email is of, "" for an email of
	// several (#2906). nil omits the footer link from notification emails.
	UnsubscribeURL func(email, category string) string
	// ChannelUpstream resolves the api connection a chat or webhook channel
	// delivers through to its authorized transport (#1720). nil leaves the
	// three HTTP channel kinds undeliverable -- their rows stay pending, as
	// email rows do with no mail server -- while email channels, which need
	// no connection, keep working.
	//
	// It is a function rather than a toolkit because this package must not
	// import the api gateway: the composition root, which already walks the
	// live toolkit registry, resolves the name.
	ChannelUpstream notifypost.UpstreamFunc
	// Attachments reads a channel document's files at delivery. nil sends
	// every attachment as its link.
	Attachments notifyworker.AttachmentLoader
}

// listenerControl narrows the LISTEN adapter to the two calls the handle
// makes, so the degraded-startup path is testable without a live Postgres.
type listenerControl interface {
	Start(ctx context.Context) error
	Stop()
}

// Handle owns the running substrate.
type Handle struct {
	settings smtp.SettingsStore
	prefs    *notifyprefs.PostgresStore
	queue    notification.QueueStore
	// history is the same PostgreSQL queue store narrowed to its read
	// contract, held separately so the accessor cannot hand a caller the
	// worker's write path.
	history notification.HistoryStore
	// activity is the same store's per-channel activity read.
	activity channelActivityReader
	// inbox is the same store's read state of each person's own rows
	// (#2512), and retract its removal of a deleted message's text (#2514).
	inbox   notification.InboxStore
	retract EventRetractor
	// drop removes an item's unsent notices of one kind (#2725).
	drop PendingDropper
	// withdraw deletes an undone status change's notice (#2908).
	withdraw StatusWithdrawer
	enqueuer *notification.Enqueuer
	renderer *notifyrender.Renderer
	sender   notifysend.Sender
	worker   *notifyworker.Worker
	listener listenerControl
	// channels holds the operator's channel records; channelSenders is the
	// transport for the three HTTP kinds, nil when no upstream resolver was
	// supplied.
	channels       notification.ChannelStore
	channelSenders *notifypost.Senders
	// personas is whether a persona exists and who it reaches, for an alert
	// routed to one (#2909).
	personasMu sync.RWMutex
	personas   notifyalert.Personas
	// told judge a row again before it is sent, each that TellOnly was given.
	toldMu sync.RWMutex
	told   []judge
}

// New composes the substrate. Returns nil when cfg.DB is nil (no database:
// the feature is unavailable and every accessor degrades gracefully).
func New(cfg Config) (*Handle, error) {
	if cfg.DB == nil {
		return nil, nil //nolint:nilnil // nil handle = feature unavailable
	}
	renderer, err := notifyrender.NewRenderer(cfg.Branding)
	if err != nil {
		return nil, fmt.Errorf("building notification renderer: %w", err)
	}
	renderer.SetDirectory(Directory(cfg.DB))
	if cfg.UnsubscribeURL != nil {
		renderer.SetUnsubscribeURLFn(cfg.UnsubscribeURL)
	}
	queue := notifyqueue.NewPostgresStore(cfg.DB)
	h := &Handle{
		settings: smtp.NewPostgresStore(cfg.DB, cfg.Encryptor),
		prefs:    notifyprefs.NewPostgresStore(cfg.DB),
		queue:    queue,
		history:  queue,
		activity: queue,
		inbox:    queue,
		retract:  queue,
		drop:     queue,
		withdraw: queue,
		renderer: renderer,
		sender:   notifysend.NewSMTPSender(),
	}
	h.channels = notifychannel.NewPostgresStore(cfg.DB)
	if cfg.ChannelUpstream != nil {
		h.channelSenders = notifypost.NewSenders(cfg.ChannelUpstream, cfg.Branding.Name)
	}
	h.enqueuer = notification.NewEnqueuer(h.prefs, h.queue, cfg.Daily)
	h.worker = notifyworker.New(notifyworker.Config{
		Queue:          h.queue,
		InboxRetention: cfg.InboxRetention,
		Settings:       h.settings,
		Renderer:       renderer,
		Sender:         h.sender,
		Channels:       h.channels,
		ChannelSenders: h.channelSenders,
		Attachments:    cfg.Attachments,
		Address:        mailbox(cfg.DB),
		KeepAddress:    queue.KeepAddress,
		Told:           h.MayTell,
		Withhold:       queue.Withhold,
		PutBack:        queue.PutBack,
		PurgeEvery:     PurgeInterval(os.Getenv(EnvPurgeInterval)),
	})
	if cfg.DSN != "" {
		h.listener = notifyqueue.NewListener(cfg.DSN, h.worker)
	}
	return h, nil
}

// judge reports whether the person a message is addressed to may be told of it.
// An error is no answer.
type judge = func(ctx context.Context, n notification.Notification) (bool, error)

// TellOnly has each message judged again before it is sent: one still names a
// person who may be told of it. Each judge knows its own messages, and one that
// any of them refuses is not sent. One that a judge could not judge waits, and
// is judged again. Nil-safe.
func (h *Handle) TellOnly(who judge) {
	if h == nil {
		return
	}
	h.toldMu.Lock()
	defer h.toldMu.Unlock()
	h.told = append(h.told, who)
}

// MayTell reports whether a message may still be told to its recipient, as every
// judge that TellOnly was given sees it now.
func (h *Handle) MayTell(ctx context.Context, n notification.Notification) (bool, error) {
	h.toldMu.RLock()
	judges := slices.Clone(h.told)
	h.toldMu.RUnlock()
	for _, may := range judges {
		if told, err := may(ctx, n); err != nil || !told {
			return false, err
		}
	}
	return true, nil
}

// Start launches the send worker and, when configured, the LISTEN adapter.
// A LISTEN failure (e.g. missing privilege) degrades to poll-only delivery
// rather than failing startup. Nil-safe.
func (h *Handle) Start(ctx context.Context) {
	if h == nil {
		return
	}
	h.worker.Start(ctx)
	registerQueueGauge(bgloop.Metrics(), h.queue)
	if h.listener == nil {
		return
	}
	if err := h.listener.Start(ctx); err != nil {
		slog.WarnContext(ctx, "notification: LISTEN unavailable; falling back to polling", logKeyError, err)
		h.listener = nil
	}
}

// Stop shuts down the listener, worker, and enqueuer limiter, waiting for
// in-flight sends. Nil-safe and idempotent.
func (h *Handle) Stop() {
	if h == nil {
		return
	}
	if h.listener != nil {
		h.listener.Stop()
	}
	h.worker.Stop()
	h.enqueuer.Close()
}

// Enqueuer returns the trigger-side entry point. Nil-safe: a nil handle
// returns a nil enqueuer, whose Notify drops everything.
func (h *Handle) Enqueuer() *notification.Enqueuer {
	if h == nil {
		return nil
	}
	return h.enqueuer
}

// Inbox returns the read state of each person's own notifications, or nil
// when the feature is unavailable.
func (h *Handle) Inbox() notification.InboxStore {
	if h == nil {
		return nil
	}
	return h.inbox
}

// Prefs returns the preference store, or nil when the feature is unavailable.
func (h *Handle) Prefs() notification.PrefsStore {
	if h == nil {
		return nil
	}
	return h.prefs
}

// Settings returns the settings store, or nil when the feature is unavailable.
func (h *Handle) Settings() smtp.SettingsStore {
	if h == nil {
		return nil
	}
	return h.settings
}

// History returns the delivery-history reader the admin monitoring surface
// and each user's own notification screen read from, or nil when the feature
// is unavailable. It is the same PostgreSQL store the worker writes through,
// narrowed to its read contract.
func (h *Handle) History() notification.HistoryStore {
	if h == nil {
		return nil
	}
	return h.history
}

// HistoryRetention is how long a resolved row survives before the worker's
// purge removes it -- the window History can report on. Both surfaces show it
// so a reader knows the listing is recent history, not an archive.
const HistoryRetention = notifyworker.DefaultResolvedRetention

// InboxRetention is how long the Inbox keeps a notification addressed to a
// person (#2906): days from notifications.inbox_retention_days, or
// notifyworker.DefaultInboxRetention when unset or below one day.
func InboxRetention(days *int) time.Duration {
	if days == nil || *days < 1 {
		return notifyworker.DefaultInboxRetention
	}
	const day = 24 * time.Hour
	return time.Duration(*days) * day
}

// EnvPurgeInterval overrides how often the send worker's retention pass runs
// (default hourly, notifyworker.DefaultPurgeEvery), as a Go duration. It is an
// environment knob beside the other MCP_PLATFORM_* cadences rather than YAML:
// hourly is right for every deployment, and the knob exists so a local stack
// can prove what the pass keeps in seconds rather than an hour.
const EnvPurgeInterval = "MCP_PLATFORM_NOTIFY_PURGE_INTERVAL"

// PurgeInterval reads raw as EnvPurgeInterval's duration, or zero (the
// default) when it is empty or not a positive duration.
func PurgeInterval(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("ignoring "+EnvPurgeInterval+"; it must be a positive duration such as 30s",
			"value", logsan.SanitizeForLog(raw))
		return 0
	}
	return d
}

// Choices is the same store as Prefs, as the page behind an email's
// unsubscribe link changes it (#3533). It is nil without a database.
func (h *Handle) Choices() *notifyprefs.PostgresStore {
	if h == nil {
		return nil
	}
	return h.prefs
}

// SendGuestLink delivers a one-time view link email directly through the
// sender (#1001). The send is transactional: the recipient requested it from
// a share landing page, so it bypasses the queue (no digest deferral) and
// the preference gate (an opted-out recipient still gets the link they asked
// for). It uses the same stored SMTP settings and deliverability gate as
// every other send.
func (h *Handle) SendGuestLink(ctx context.Context, link notifyrender.GuestLink) error {
	if h == nil {
		return errors.New("notifications unavailable: no database configured")
	}
	settings, err := h.smtpSettings(ctx)
	if err != nil {
		return err
	}
	email, err := h.renderer.RenderGuestLink(link)
	if err != nil {
		return fmt.Errorf("rendering guest link email: %w", err)
	}
	if err := h.sender.Send(ctx, *settings, *email); err != nil {
		slog.ErrorContext(ctx, "notification: guest link send failed", logKeyError, notifysend.LogText(err))
		return err
	}
	return nil
}

// smtpSettings loads the stored SMTP settings, refusing when the feature is
// unconfigured or disabled. Shared by the direct (non-queued) send paths.
func (h *Handle) smtpSettings(ctx context.Context) (*smtp.Settings, error) {
	settings, err := h.settings.Get(ctx)
	if errors.Is(err, smtp.ErrNotFound) {
		return nil, smtp.ErrNotConfigured
	}
	if err != nil {
		return nil, fmt.Errorf("loading smtp settings: %w", err)
	}
	if !settings.Enabled || settings.Host == "" {
		return nil, smtp.ErrNotConfigured
	}
	return settings, nil
}

// SendTest delivers a test email to the given recipient using the currently
// stored SMTP settings, so an admin can verify the configuration end to end.
//
// The admin API answers a failed test with the kind of failure (#3504), so this
// log is the only place what the mail server said survives. Every failure below
// is therefore recorded, with the host and port that produced it.
func (h *Handle) SendTest(ctx context.Context, to string) error {
	if h == nil {
		return errors.New("notifications unavailable: no database configured")
	}
	// Mirror the worker's deliverability gate: a disabled or hostless
	// configuration refuses the test instead of sending around the switch.
	// smtp.ErrNotConfigured is a configuration state the API reports verbatim,
	// not a failure to investigate, so it is returned unlogged.
	settings, err := h.smtpSettings(ctx)
	if err != nil {
		if !errors.Is(err, smtp.ErrNotConfigured) {
			slog.ErrorContext(ctx, "notification: test send failed", "recipient", to, logKeyError, err)
		}
		return err
	}
	// The recipient is a mail.ParseAddress-validated address and the host is
	// sanitized, so neither can forge a log line.
	if err := h.deliverTest(ctx, *settings, to); err != nil {
		slog.ErrorContext(ctx, "notification: test send failed",
			"recipient", to,
			"smtp_host", logsan.SanitizeForLog(settings.Host),
			"smtp_port", settings.Port,
			logKeyError, notifysend.LogText(err))
		return err
	}
	return nil
}

// deliverTest renders and delivers the test email through settings.
func (h *Handle) deliverTest(ctx context.Context, settings smtp.Settings, to string) error {
	email, err := h.renderer.RenderTest(to)
	if err != nil {
		return fmt.Errorf("rendering test email: %w", err)
	}
	return h.sender.Send(ctx, settings, *email)
}

// mailboxQuery is where a person's email goes (#2883): the address they chose
// while it still signs in to their account, else their primary, else the
// address they are recorded under. An alias recipient is the person it
// belongs to.
const mailboxQuery = `
SELECT CASE WHEN p.notify_email IS NOT NULL AND (p.notify_email = u.email
            OR EXISTS (SELECT 1 FROM user_aliases a WHERE a.alias = p.notify_email AND a.email = u.email))
            THEN p.notify_email ELSE COALESCE(u.primary_email, u.email) END
  FROM users u LEFT JOIN user_notification_prefs p ON p.email = u.email
 WHERE u.email = COALESCE((SELECT email FROM user_aliases WHERE alias = $1), $1)`

// mailbox reads mailboxQuery; a person the directory does not hold, or a
// failed read, keeps the recipient the row names.
func mailbox(db *sql.DB) func(ctx context.Context, recipient string) string {
	return func(ctx context.Context, recipient string) string {
		var to string
		if err := db.QueryRowContext(ctx, mailboxQuery, recipient).Scan(&to); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				slog.WarnContext(ctx, "notification: reading where a person's email goes failed; sending to the address queued",
					logKeyError, logsan.SanitizeForLog(err.Error()))
			}
			return ""
		}
		return to
	}
}
