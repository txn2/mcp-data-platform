// Package notifyworker drains the notification queue: it claims due rows under
// a lease, renders them, delivers them over SMTP or a channel's own transport,
// and resolves each batch to sent, retried, or failed.
//
// It owns the delivery policy — which transports can deliver right now, the
// retry budget and its backoff, and the retention purge that bounds the table
// — and holds the rendering and transport layers behind the collaborators in
// Config.
package notifyworker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/notification/notifypost"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// logKeyError is the structured-logging key for an error value.
const logKeyError = "error"

// Worker defaults.
const (
	// DefaultPollEvery is the fallback poll interval when LISTEN/NOTIFY does
	// not wake the worker.
	DefaultPollEvery = 30 * time.Second
	// DefaultLease bounds one delivery attempt; an expired lease returns the
	// row to claimable state for crash recovery.
	DefaultLease = 2 * time.Minute
	// DefaultMaxAttempts is the delivery attempt budget per row.
	DefaultMaxAttempts = 5
	// retryBackoffBase seeds the exponential retry backoff.
	retryBackoffBase = 30 * time.Second
	// maxBackoffShift caps the exponential backoff doubling (30s * 2^6 = 32m).
	maxBackoffShift = 6
	// DefaultResolvedRetention keeps a channel destination's sent/failed
	// rows for operator inspection before the purge removes them. A row
	// addressed to a person is kept for the Inbox's retention.
	DefaultResolvedRetention = 30 * 24 * time.Hour
	// DefaultPendingTTL bounds how long an undelivered row stays relevant.
	// Beyond it the email is stale (nobody wants a share email from last
	// month when SMTP is finally configured): the purge marks a person's row
	// failed, keeping it in their Inbox, and drops a channel's.
	DefaultPendingTTL = 7 * 24 * time.Hour
	// DefaultInboxRetention keeps a row addressed to a person in their
	// Inbox when notifications.inbox_retention_days is unset (#2906).
	DefaultInboxRetention = 90 * 24 * time.Hour
	// DefaultPurgeEvery throttles the worker's table-retention pass.
	DefaultPurgeEvery = time.Hour
)

// Config configures the send worker.
type Config struct {
	Queue    notification.QueueStore
	Settings smtp.SettingsStore
	Renderer *notifyrender.Renderer
	Sender   notifysend.Sender
	// Channels reads the destination a channel row names. nil disables
	// channel delivery: those rows stay pending, as email rows do on a
	// deployment with no mail server.
	Channels notification.ChannelStore
	// ChannelSenders delivers to the three HTTP channel kinds. nil disables
	// channel delivery with Channels.
	//
	// It is an interface rather than *notifypost.Senders so the worker's
	// own behavior -- which transport a row goes to, and how a failure
	// resolves -- is testable without standing up an upstream for each kind.
	ChannelSenders ChannelSender
	// Attachments reads a document's files at delivery. nil sends every
	// attachment as its link.
	Attachments AttachmentLoader
	// Address returns the mailbox a person's email goes to: the address they
	// chose, else their primary (#2883). nil, or an empty answer, sends to the
	// recipient the row names.
	Address func(ctx context.Context, recipient string) string
	// KeepAddress notes the address a message goes to when Address gave
	// another one than the message names. Nil notes nothing.
	KeepAddress func(ctx context.Context, ids []int64, address string) error
	// Told reports whether the recipient of a row may still be told of it: a
	// person who left a project since is not told what was said there (#3596).
	// A row they may not is not sent, and Withhold leaves it out of the queue.
	// An error is no answer: PutBack has the row judged again after a wait, and
	// the delivery attempt is not counted. Nil tells everybody.
	Told     func(ctx context.Context, n notification.Notification) (bool, error)
	Withhold func(ctx context.Context, ids []int64) error
	PutBack  func(ctx context.Context, ids []int64, wait time.Duration) error
	// InboxRetention keeps a row addressed to a person, whatever its
	// status. Zero is DefaultInboxRetention.
	InboxRetention time.Duration
	// PollEvery, Lease, MaxAttempts and PurgeEvery default to the package
	// constants when zero.
	PollEvery   time.Duration
	Lease       time.Duration
	MaxAttempts int
	// PurgeEvery is how often the retention pass runs at most. A local stack
	// shortens it so a criterion on what the pass keeps need not wait an hour.
	PurgeEvery time.Duration
}

// AttachmentLoader reads one attachment's content. notifyattach.Loader
// implements it.
type AttachmentLoader interface {
	Load(ctx context.Context, att notification.Attachment) (notification.File, error)
}

// ChannelSender posts one document to one channel, dispatching on its kind.
// notifypost.Senders implements it.
type ChannelSender interface {
	Send(ctx context.Context, ch notification.Channel, d notification.Delivery) error
}

// Worker drains the notification queue: it claims due rows, renders them, and
// delivers each over the transport its destination names. It follows the
// indexjobs worker shape (poll ticker + LISTEN/NOTIFY wakeup, lease-based
// claiming, retry with exponential backoff). A transport that cannot deliver
// right now — SMTP unconfigured, or no channel senders wired — is excluded
// from the claim, so its rows stay pending without burning delivery attempts
// while the other transport keeps draining.
type Worker struct {
	cfg      Config
	wakeup   chan struct{}
	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	started  atomic.Bool
	// lastPurge throttles the retention pass to once per PurgeEvery.
	// Only the single run goroutine touches it.
	lastPurge time.Time
}

// New creates a send worker, applying defaults for zero config values.
func New(cfg Config) *Worker {
	if cfg.PollEvery <= 0 {
		cfg.PollEvery = DefaultPollEvery
	}
	if cfg.Lease <= 0 {
		cfg.Lease = DefaultLease
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultMaxAttempts
	}
	if cfg.PurgeEvery <= 0 {
		cfg.PurgeEvery = DefaultPurgeEvery
	}
	return &Worker{
		cfg:    cfg,
		wakeup: make(chan struct{}, 1),
		stopCh: make(chan struct{}),
	}
}

// Notify wakes the worker without waiting for the next poll tick. Safe to
// call from any goroutine; a flurry of calls coalesces into one wakeup.
func (w *Worker) Notify() {
	select {
	case w.wakeup <- struct{}{}:
	default:
	}
}

// Start launches the worker loop. Idempotent. The loop carries ctx's values
// but not its cancellation: it runs until Stop, however short-lived the
// context that started it.
func (w *Worker) Start(ctx context.Context) {
	if !w.started.CompareAndSwap(false, true) {
		return
	}
	w.wg.Add(1)
	go w.run(context.WithoutCancel(ctx))
}

// Stop terminates the worker loop and waits for in-flight work. Idempotent.
// An abandoned claimed row is safe: its lease expires and it is reclaimed.
func (w *Worker) Stop() {
	w.stopOnce.Do(func() { close(w.stopCh) })
	w.wg.Wait()
}

// run is the poll/wakeup loop.
func (w *Worker) run(ctx context.Context) {
	defer w.wg.Done()
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameNotifyWorker, Every: w.cfg.PollEvery, Immediate: true,
		Wake: w.wakeup, Stop: w.stopCh, SpanPerUnit: true,
		Body: w.drain,
	})
}

// drain processes due rows until none remain or the worker stops. Each
// claimed batch is delivered as a unit of work with its own root span.
func (w *Worker) drain(ctx context.Context) error {
	// Retention runs before the deliverability gate so the table stays
	// bounded even on deployments that never configure SMTP.
	w.maybePurge(ctx)
	settings := w.deliverableSettings(ctx)
	filter := notification.TransportFilter{
		Email:   settings != nil,
		Channel: w.cfg.Channels != nil && w.cfg.ChannelSenders != nil,
	}
	if !filter.Deliverable() {
		return nil
	}
	for !bgloop.Stopped(ctx, w.stopCh) {
		more, err := w.processNext(ctx, settings, filter)
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return nil
}

// maybePurge runs the table-retention pass at most once per PurgeEvery.
func (w *Worker) maybePurge(ctx context.Context) {
	if time.Since(w.lastPurge) < w.cfg.PurgeEvery {
		return
	}
	w.lastPurge = time.Now()
	inbox := w.cfg.InboxRetention
	if inbox <= 0 {
		inbox = DefaultInboxRetention
	}
	purged, err := w.cfg.Queue.PurgeOld(ctx, notification.Retention{
		Resolved: DefaultResolvedRetention, PendingTTL: DefaultPendingTTL, Inbox: inbox,
	})
	if err != nil {
		slog.WarnContext(ctx, "notification: retention purge failed", logKeyError, err)
		return
	}
	bgloop.Purged(ctx, bgloop.NameNotifyWorker, purged)
	if purged > 0 {
		slog.InfoContext(ctx, "notification: retention purge", "rows", purged)
	}
	keys, err := w.cfg.Queue.PurgeChannelKeys(ctx, DefaultResolvedRetention)
	if err != nil {
		slog.WarnContext(ctx, "notification: channel key purge failed", logKeyError, err)
		return
	}
	if keys > 0 {
		slog.InfoContext(ctx, "notification: channel key purge", "keys", keys)
	}
}

// deliverableSettings returns SMTP settings ready for sending, or nil when
// SMTP is unconfigured or disabled (rows stay pending, no attempts burned).
func (w *Worker) deliverableSettings(ctx context.Context) *smtp.Settings {
	settings, err := w.cfg.Settings.Get(ctx)
	if errors.Is(err, smtp.ErrNotFound) {
		return nil
	}
	if err != nil {
		slog.WarnContext(ctx, "notification: reading smtp settings failed", logKeyError, err)
		return nil
	}
	if !settings.Enabled || settings.Host == "" {
		return nil
	}
	return settings
}

// processNext claims and delivers one unit of work (one immediate row or one
// recipient's digest batch). It reports whether more work may remain, and a
// claim that failed.
func (w *Worker) processNext(ctx context.Context, settings *smtp.Settings, filter notification.TransportFilter) (bool, error) {
	batch, err := w.claimNext(ctx, filter)
	if errors.Is(err, notification.ErrNoWork) {
		return false, nil
	}
	if err != nil {
		slog.WarnContext(ctx, "notification: claim failed", logKeyError, err)
		return false, err
	}
	_ = bgloop.Unit(ctx, bgloop.NameNotifyDelivery, func(ctx context.Context) error {
		return w.deliver(ctx, settings, batch)
	})
	return true, nil
}

// claimNext prefers immediate rows, then falls back to digest batches.
// notification.ErrNoWork wraps through so processNext can match it with errors.Is.
func (w *Worker) claimNext(ctx context.Context, filter notification.TransportFilter) ([]notification.Notification, error) {
	n, err := w.cfg.Queue.ClaimImmediate(ctx, w.cfg.Lease, filter)
	if err == nil {
		return []notification.Notification{*n}, nil
	}
	if !errors.Is(err, notification.ErrNoWork) {
		return nil, fmt.Errorf("claiming immediate notification: %w", err)
	}
	batch, err := w.cfg.Queue.ClaimDigest(ctx, w.cfg.Lease, filter)
	if err != nil {
		return nil, fmt.Errorf("claiming digest batch: %w", err)
	}
	return batch, nil
}

// Delivery attempt results, as notification_delivery_attempts_total counts
// them (#1897).
const (
	attemptDelivered = "delivered"
	attemptRetry     = "retry"
	attemptFailed    = "failed"
)

// kindEmail is the transport kind label of a delivery by SMTP; a channel
// delivery is labeled by its channel's kind.
const kindEmail = "email"

// judgeAgainAfter is how long a row waits whose recipient could not be judged.
const judgeAgainAfter = time.Minute

// told is the rows of batch whose recipient may still be told of them. The
// others are not sent, whether or not the queue could be told: one left claimed
// is judged again once its lease ends.
func (w *Worker) told(ctx context.Context, batch []notification.Notification) []notification.Notification {
	if w.cfg.Told == nil {
		return batch
	}
	keep := make([]notification.Notification, 0, len(batch))
	var withheld, unjudged []int64
	for _, n := range batch {
		switch may, err := w.cfg.Told(ctx, n); {
		case err != nil:
			slog.WarnContext(ctx, "notification: whether a person may be told could not be read; judged again later",
				"id", n.ID, logKeyError, logsan.SanitizeForLog(err.Error()))
			unjudged = append(unjudged, n.ID)
		case may:
			keep = append(keep, n)
		default:
			withheld = append(withheld, n.ID)
		}
	}
	w.withhold(ctx, withheld)
	w.putBack(ctx, unjudged)
	return keep
}

// withhold keeps rows from being sent for good.
func (w *Worker) withhold(ctx context.Context, rows []int64) {
	if len(rows) == 0 || w.cfg.Withhold == nil {
		return
	}
	if err := w.cfg.Withhold(ctx, rows); err != nil {
		slog.ErrorContext(ctx, "notification: withholding failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// putBack has rows judged again later.
func (w *Worker) putBack(ctx context.Context, rows []int64) {
	if len(rows) == 0 || w.cfg.PutBack == nil {
		return
	}
	if err := w.cfg.PutBack(ctx, rows, judgeAgainAfter); err != nil {
		slog.ErrorContext(ctx, "notification: putting back failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// deliver sends one claimed batch over the transport its destination names,
// then resolves its rows. The attempt is counted by the transport's kind and
// what became of it; the send's error is returned so the unit is counted as
// one that failed.
func (w *Worker) deliver(ctx context.Context, settings *smtp.Settings, batch []notification.Notification) error {
	if batch = w.told(ctx, batch); len(batch) == 0 {
		return nil
	}
	var (
		kind     = kindEmail
		terminal bool
		err      error
	)
	displayReferences(batch)
	if name, addressed := notification.ChannelName(batch[0].Recipient); addressed {
		kind, terminal, err = w.deliverToChannel(ctx, name, batch)
	} else {
		terminal, err = w.deliverByEmail(ctx, settings, batch)
	}
	m := bgloop.Metrics()
	if err != nil {
		retried := w.resolve(ctx, batch, err, terminal)
		result := attemptFailed
		if retried {
			result = attemptRetry
		}
		m.RecordNotificationAttempt(ctx, kind, result)
		return err
	}
	m.RecordNotificationAttempt(ctx, kind, attemptDelivered)
	if err := w.cfg.Queue.MarkSent(ctx, ids(batch)); err != nil {
		slog.ErrorContext(ctx, "notification: marking sent failed", logKeyError, err)
		return fmt.Errorf("notification: marking sent: %w", err)
	}
	slog.InfoContext(ctx, "notification: sent", "recipient", batch[0].Recipient, "count", len(batch))
	return nil
}

// displayReferences writes the references a batch's documents name under
// the deployment's reference scheme: a message leaves for a person here, and
// what was queued is canonical, whether an agent's notify or a script's
// (#2788). The rows are untouched; only what is sent changes.
func displayReferences(batch []notification.Notification) {
	for i := range batch {
		if doc := batch[i].Payload.Document; doc != nil {
			doc.Title, doc.Body = refscheme.Display(doc.Title), refscheme.Display(doc.Body)
		}
	}
}

// deliverByEmail renders the batch as one branded email and sends it over
// SMTP, reporting whether a failure is terminal. A render failure is
// deterministic, so retrying cannot fix it.
func (w *Worker) deliverByEmail(ctx context.Context, settings *smtp.Settings, batch []notification.Notification) (terminal bool, err error) {
	email, err := w.renderEmail(ctx, batch)
	if err != nil {
		return !scanRetry(err), err
	}
	if w.cfg.Address != nil {
		if to := w.cfg.Address(ctx, email.To); to != "" && to != email.To {
			email.To = to
			w.keepAddress(ctx, batch, to)
		}
	}
	if err := w.cfg.Sender.Send(ctx, *settings, *email); err != nil {
		return false, err
	}
	return false, nil
}

// keepAddress notes where a batch goes. The email is sent whether that is kept
// or not.
func (w *Worker) keepAddress(ctx context.Context, batch []notification.Notification, to string) {
	if w.cfg.KeepAddress == nil {
		return
	}
	if err := w.cfg.KeepAddress(ctx, ids(batch), to); err != nil {
		slog.WarnContext(ctx, "notification: noting where an email goes failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// renderEmail renders a batch as one email. A single channel document carrying
// attachments is rendered with its files read; everything else, a digest
// included, is the ordinary rendering.
func (w *Worker) renderEmail(ctx context.Context, batch []notification.Notification) (*notifyrender.Email, error) {
	if len(batch) != 1 || batch[0].Payload.Document == nil || len(batch[0].Payload.Document.Attachments) == 0 {
		return w.cfg.Renderer.Render(batch)
	}
	files, linked, err := w.loadFiles(ctx, batch[0].Payload.Document.Attachments)
	if err != nil {
		return nil, err
	}
	links := make([]notifyrender.AttachmentLink, 0, len(linked))
	for _, a := range linked {
		links = append(links, notifyrender.AttachmentLink{Name: a.Name, URL: a.Link})
	}
	return w.cfg.Renderer.RenderDocument(batch[0], files, links)
}

// loadFiles reads a document's attachments, returning the files read and the
// attachments that travel as links instead: over the size a file may be, or
// unreadable.
//
// An attachment that cannot be read does not fail the delivery. The message
// still says what it was meant to, and its link still reaches the file, which
// is better than a monitor's alert waiting on a report that was deleted.
//
// An attachment sent with scan true that the file scanner does not find clean
// does fail it (#3032): neither the file nor a link to it is sent.
func (w *Worker) loadFiles(ctx context.Context, atts []notification.Attachment) (files []notification.File, linked []notification.Attachment, err error) {
	for i, a := range atts {
		if w.cfg.Attachments == nil {
			linked = append(linked, a)
			continue
		}
		f, err := w.cfg.Attachments.Load(ctx, a)
		if _, refused := errors.AsType[*filescan.RefusedError](err); refused {
			return nil, nil, fmt.Errorf("attachment %d was not sent: %w", i+1, err)
		}
		if err != nil {
			slog.WarnContext(ctx, "notification: attachment sent as a link", "attachment", a.Name, logKeyError, err)
			linked = append(linked, a)
			continue
		}
		f.Preview = a.Preview
		files = append(files, f)
	}
	return files, linked, nil
}

// scanRetry reports whether a delivery failed on an attachment the scanner
// gave no verdict on, which a later attempt may get.
func scanRetry(err error) bool {
	refusal, refused := errors.AsType[*filescan.RefusedError](err)
	return refused && refusal.Retry()
}

// deliverToChannel posts the batch to the destination it names, reporting the
// channel's kind (channel when it could not be read), the failure and whether
// it is terminal.
//
// A batch is one document per row. A digest batch for one channel posts as one
// bulletin (notifypost.Bulletin); a JSON webhook still receives each document
// as its own delivery.
func (w *Worker) deliverToChannel(ctx context.Context, name string, batch []notification.Notification) (kind string, terminal bool, err error) {
	ch, err := w.cfg.Channels.Get(ctx, name)
	if err != nil {
		// A row naming a channel the operator has since deleted can never be
		// delivered, so it fails rather than retrying five times first.
		if errors.Is(err, notifychannel.ErrChannelNotFound) {
			return kindChannel, true, fmt.Errorf("channel %q no longer exists", name)
		}
		return kindChannel, false, fmt.Errorf("reading channel %q: %w", name, err)
	}
	if !ch.Enabled {
		return ch.Kind, true, fmt.Errorf("channel %q is disabled", name)
	}
	deliveries := make([]notification.Delivery, 0, len(batch))
	for _, n := range batch {
		if n.Payload.Document == nil {
			return ch.Kind, true, fmt.Errorf("notification %d carries no document to post to channel %q", n.ID, name)
		}
		deliveries = append(deliveries, notification.Delivery{ID: DeliveryID(n.ID), OccurredAt: n.CreatedAt, Document: *n.Payload.Document})
	}
	if bulletin(*ch, batch) {
		deliveries = []notification.Delivery{notifypost.Bulletin(*ch, deliveries)}
	}
	for _, d := range deliveries {
		if notification.ChannelCarriesFiles(ch.Kind) {
			if d.Files, d.Linked, err = w.loadFiles(ctx, d.Attachments); err != nil {
				return ch.Kind, !scanRetry(err), err
			}
		}
		if err := w.cfg.ChannelSenders.Send(ctx, *ch, d); err != nil {
			return ch.Kind, errors.Is(err, notifypost.ErrTerminal), err
		}
	}
	return ch.Kind, false, nil
}

// bulletin reports whether a claimed batch posts as one bulletin: a digest
// batch of more than one document, to a channel that shows text to people. A
// JSON webhook is read by a system, which wants each event as its own
// delivery.
func bulletin(ch notification.Channel, batch []notification.Notification) bool {
	return len(batch) > 1 && batch[0].Digest && ch.PayloadFormat() != notification.ChannelFormatJSON
}

// kindChannel labels a channel delivery whose channel could not be read.
const kindChannel = "channel"

// resolve routes a failed batch to retry or permanent failure, reporting
// whether it was retried.
func (w *Worker) resolve(ctx context.Context, batch []notification.Notification, sendErr error, terminal bool) bool {
	attempts := maxAttempts(batch)
	if terminal || attempts >= w.cfg.MaxAttempts {
		slog.ErrorContext(ctx, "notification: delivery failed permanently",
			"recipient", batch[0].Recipient, "attempts", attempts, logKeyError, logsan.SanitizeForLog(mailfail.Raw(sendErr)))
		if err := w.cfg.Queue.Fail(ctx, ids(batch), sendErr.Error()); err != nil {
			slog.ErrorContext(ctx, "notification: recording failure failed", logKeyError, err)
		}
		return false
	}
	backoff := computeBackoff(attempts)
	var asked *notifypost.RetryAfterError
	if errors.As(sendErr, &asked) && asked.After > 0 {
		// The upstream said when to come back; it is honored up to the
		// longest wait this queue's own schedule would make.
		backoff = min(asked.After, maxBackoff)
	}
	slog.WarnContext(ctx, "notification: delivery failed; will retry",
		"recipient", batch[0].Recipient, "attempts", attempts, "backoff", backoff, logKeyError, logsan.SanitizeForLog(mailfail.Raw(sendErr)))
	if err := w.cfg.Queue.Retry(ctx, ids(batch), sendErr.Error(), backoff); err != nil {
		slog.ErrorContext(ctx, "notification: recording retry failed", logKeyError, err)
	}
	return true
}

// ids collects the row IDs of a batch.
func ids(batch []notification.Notification) []int64 {
	out := make([]int64, len(batch))
	for i, n := range batch {
		out[i] = n.ID
	}
	return out
}

// maxAttempts returns the highest attempt count in a batch (digest rows can
// carry different counts when new rows join a retried batch).
func maxAttempts(batch []notification.Notification) int {
	most := 0
	for _, n := range batch {
		if n.Attempts > most {
			most = n.Attempts
		}
	}
	return most
}

// maxBackoff is the longest wait between attempts the queue makes.
const maxBackoff = retryBackoffBase * (1 << maxBackoffShift)

// DeliveryID is the id a channel delivery of queue row id carries: the same on
// every attempt of that row, so a receiver recognizes a retry (#1997).
func DeliveryID(id int64) string {
	return fmt.Sprintf("ntf_%d", id)
}

// computeBackoff returns retryBackoffBase * 2^(attempts-1), capped.
func computeBackoff(attempts int) time.Duration {
	shift := min(max(attempts-1, 0), maxBackoffShift)
	return retryBackoffBase * (1 << shift)
}
