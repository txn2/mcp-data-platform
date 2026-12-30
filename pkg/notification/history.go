package notification

import (
	"context"
	"time"
)

// HistoryFilter narrows a notification history listing. A zero value lists
// everything, newest first.
//
// Recipient is matched exactly against the stored address, which is always
// NormalizeAddress form, so a caller scoping a listing to one person must
// normalize before filtering. The self-scoped user view depends on that:
// its whole authorization is this one field.
type HistoryFilter struct {
	// Recipient scopes the listing to one address. Empty means every
	// recipient, which only an admin-gated caller may ask for.
	Recipient string
	// Status is one of the Status* constants. Empty means any status.
	Status string
	// Category is one of the Category* constants. Empty means any category.
	Category string
	// Channel scopes the listing to rows sent to one notification channel.
	// Empty means any row.
	Channel string
	// Unread scopes the listing to rows the recipient has not read in the
	// portal (#2512).
	Unread bool
	// Inbox scopes the listing to what the recipient's Inbox shows: rows
	// already visible, leaving out a status change's notice still inside its
	// undo window (#2906).
	Inbox bool
	// ExceptKinds leaves out the rows of these payload kinds: a persona
	// without the Feedback area is shown no thread's notifications (#2907).
	ExceptKinds []string
	// Opened leaves out the rows about what was said on a page the caller on
	// the context cannot open now (#3596).
	Opened bool
	// Emails scopes the listing to rows that were to be emailed or posted,
	// leaving out the rows a recipient chose not to have emailed (#2906):
	// the administrators' delivery history.
	Emails bool
	// Limit bounds the page; zero or negative means DefaultHistoryLimit.
	// Values above MaxHistoryLimit are clamped.
	Limit int
	// Offset is the page start.
	Offset int
}

// History listing bounds.
const (
	// DefaultHistoryLimit is the page size a listing uses when none is asked
	// for.
	DefaultHistoryLimit = 50
	// MaxHistoryLimit caps a caller-supplied page size.
	MaxHistoryLimit = 200
)

// EffectiveLimit resolves the page size the store will apply.
func (f HistoryFilter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultHistoryLimit
	}
	if f.Limit > MaxHistoryLimit {
		return MaxHistoryLimit
	}
	return f.Limit
}

// HistoryStore reads the delivery history the queue leaves behind: what was
// sent, what failed and why, and what is still waiting.
//
// It is a separate contract from QueueStore because it is a separate concern
// with a separate audience. QueueStore is the worker's write path and must
// stay small; this is the read path two UI surfaces sit on -- the admin
// monitoring tab and each user's own activity screen.
//
// What it can show is bounded by the worker's retention pass: resolved rows
// are purged after notifyworker.DefaultResolvedRetention, so this is recent
// history, not an archive. Both surfaces state that window to the reader.
type HistoryStore interface {
	// List returns one page of notifications, newest first.
	List(ctx context.Context, filter HistoryFilter) ([]Notification, error)
	// Count returns how many rows match the filter, ignoring its paging
	// fields.
	Count(ctx context.Context, filter HistoryFilter) (int, error)
	// CountsByStatus returns the per-status row counts for the filter,
	// keyed by the Status* constants. It honors every field of the filter,
	// so a caller wanting the whole breakdown of a status-filtered view
	// clears Status first.
	CountsByStatus(ctx context.Context, filter HistoryFilter) (map[string]int, error)
}

// ChannelActivity is what one channel has done recently: what an operator
// reads beside the channel's settings to tell a quiet channel from a broken
// one, and a channel near its cap from one far below it.
type ChannelActivity struct {
	// LastDeliveredAt is when a row to the channel was last sent.
	LastDeliveredAt *time.Time
	// LastError is the most recent failure recorded on one of the channel's
	// rows still holding one, and LastErrorAt when that row was queued. A
	// delivery clears its row's error, so a channel that recovered reads
	// clean.
	LastError   string
	LastErrorAt *time.Time
	// SentLastHour counts the sends the hourly cap counts.
	SentLastHour int
	// Pending counts rows not yet delivered: waiting, retrying, or in a
	// digest window.
	Pending int
	// Suppressed counts repeats held back across the channel's keys since
	// each key last went through.
	Suppressed int
}

// RunPost is one post a managed script's run made to a channel, read back from
// the queue: what it was titled, where it went, and what became of it. An
// email channel's post is one row per recipient, gathered here into one post.
type RunPost struct {
	// Channel is empty on a post to people, whose rows are in Recipients.
	Channel  string
	Title    string
	QueuedAt time.Time
	// Deliveries counts the queue rows the post became; Sent and Failed how
	// many of them were delivered and how many gave up. The rest are waiting.
	Deliveries int
	Sent       int
	Failed     int
	// LastSentAt is when the last of them was delivered.
	LastSentAt *time.Time
	// LastError is a failure recorded on one of them.
	LastError string
	// OptedOut is how many of an email channel's recipients were not sent
	// the post because they turned email notifications off (#2743).
	OptedOut int
	// ReplyTo, ReplyToFrom and ReplyToRefused are the post's document's
	// Reply-To settlement (#2903): the address its email carried, whose it
	// was, and why the script's own was not used.
	ReplyTo        string
	ReplyToFrom    string
	ReplyToRefused string
	// Recipients are the rows of a message sent to people by name (#3044),
	// one for each person, and NotSent the people it named and did not
	// reach. Both are empty for a post to a channel.
	Recipients []Notification
	NotSent    []PersonNotSent
	// AssetID and AssetVersion are the asset a post to people published.
	// Empty for a message, and for a post to a channel.
	AssetID      string
	AssetVersion int
}

// InboxStore is the read state of a person's own notifications in the portal
// (#2512): the unread count and list work with no mail server at all, so a
// deployment whose email is unset or filtered still tells people that someone
// replied to them or mentioned them.
type InboxStore interface {
	// UnreadAmong reports which of ids are the recipient's unread rows.
	UnreadAmong(ctx context.Context, recipient string, ids []int64) (map[int64]bool, error)
	// MarkRead marks the recipient's rows read: those in ids, or every one
	// when ids is empty. It returns how many changed. Another person's id
	// changes nothing.
	MarkRead(ctx context.Context, recipient string, ids []int64) (int64, error)
	// MarkReadAbout marks the recipient's rows about one item read: an
	// asset, collection or other shared item, or a thread, by the id its
	// rows carry (#2906). It returns how many changed.
	MarkReadAbout(ctx context.Context, recipient, itemID string) (int64, error)
}
