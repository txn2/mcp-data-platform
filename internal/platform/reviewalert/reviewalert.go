// Package reviewalert pushes an operator alert when a review queue crosses its
// staleness threshold (#803, extended to managed scripts by #1287).
//
// #764 made knowledge review debt visible to anyone who looks: bulk_review,
// platform_info, and the portal all report the pending count and its age. This
// package supplies the signal for everyone who does not look. It reads a
// lightweight rollup on a timer and, when the queue crosses the operator's
// threshold, enqueues a digest through the notification substrate
// (pkg/notification) rather than sending mail of its own.
//
// Two queues are watched by one mechanism rather than by two copies of it: the
// knowledge insight queue and the managed-script review queue. What differs
// between them is named by a Target (which settings section holds the
// configuration, which state row records the last alert, what the email says
// and where it points) and read by a Source (what is pending, and how old the
// oldest is). Everything else — the threshold model, the recipient list, the
// cooldown, and the single-winner claim — is one implementation.
//
// Three pieces, none of which the substrate already owned:
//
//	Settings   the operator's threshold, cooldown, and recipient list,
//	           stored in the platform_settings section the admin API writes
//	StateStore the last-alert marker, claimed with one conditional UPDATE so
//	           a persistently stale queue alerts once per cooldown and only
//	           one replica's check wins a given window
//	Checker    the timer that joins them
//
// It must not import pkg/platform: the HTTP composition root supplies the
// queue sources, the enqueuer, and the portal base URL it holds already.
package reviewalert

import (
	"errors"
	"time"

	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// ErrNotFound is returned by the settings store when the alert has never been
// configured. Callers apply the target's defaults instead.
var ErrNotFound = errors.New("reviewalert: settings not found")

// Default threshold values.
const (
	// DefaultCooldownHours is the default minimum gap between two alerts
	// about a queue that stays over threshold.
	DefaultCooldownHours = 24
	// DefaultKnowledgeOldestDays is the knowledge queue's default age
	// threshold, in days. It matches the platform's existing definition of
	// stale review debt (#764) rather than inventing a second number, so the
	// alert fires on exactly the rows the portal already badges.
	DefaultKnowledgeOldestDays = knowledgekit.PendingStalenessThresholdDays
)

// knowledgeQueueRoute is the portal deep link the alert points at.
const knowledgeQueueRoute = "/knowledge#review"

// approvalsQueueRoute is the portal page the approvals alert points at.
const approvalsQueueRoute = "/approvals"

// DefaultApprovalOldestDays is the approvals queue's default age threshold:
// a held call is someone waiting, so the queue is stale far sooner than a
// knowledge proposal.
const DefaultApprovalOldestDays = 2

// Target names one review queue: where its configuration and its last-alert
// marker live, and what the email it raises says.
//
// It is a value rather than an interface because none of it is behavior. The
// behavior that does differ between queues — what counts as pending — is the
// Source.
type Target struct {
	// Queue is the stable key of this queue: the primary key of its state row
	// and the identifier in logs. It is never derived from a display string,
	// because renaming a queue in the UI must not orphan its cooldown.
	Queue string
	// SettingsSection is the platform_settings section holding the operator's
	// configuration for this queue.
	SettingsSection string
	// Category and Kind are the notification category the alert is enqueued
	// under and the payload kind its renderer dispatches on.
	Category string
	Kind     string
	// Title labels the queue in the email.
	Title string
	// Route is the portal path the alert links to, relative to the portal base
	// URL.
	Route string
	// DefaultOldestDays is the age threshold applied before an operator has
	// configured one.
	DefaultOldestDays int
	// OnPeople is a queue some of whose requests wait on a person by name
	// (#3710), who is reminded apart.
	OnPeople bool
}

// KnowledgeTarget describes the knowledge insight review queue (#803).
//
// Its settings section keeps the name it was written under: the section is a
// stored key, and renaming it would silently strand every deployment's
// configured recipients behind a section nothing reads.
func KnowledgeTarget() Target {
	return Target{
		Queue:             "knowledge_review",
		SettingsSection:   "review_queue_alert",
		Category:          notification.CategoryReviewQueue,
		Kind:              notification.KindReviewQueue,
		Title:             "Knowledge review queue",
		Route:             knowledgeQueueRoute,
		DefaultOldestDays: DefaultKnowledgeOldestDays,
	}
}

// ApprovalsTarget describes the approvals queue (#2437): held calls and
// handler versions waiting for a decision.
func ApprovalsTarget() Target {
	return Target{
		Queue:             "approvals",
		SettingsSection:   "approval_queue_alert",
		Category:          notification.CategoryApproval,
		Kind:              notification.KindApprovalQueue,
		Title:             "Approvals queue",
		Route:             approvalsQueueRoute,
		DefaultOldestDays: DefaultApprovalOldestDays,
		OnPeople:          true,
	}
}

// Settings is the operator's alert configuration for one queue. It is that
// queue's section of the platform_settings table.
type Settings struct {
	// Enabled turns the scheduled check on. A check with no recipients or no
	// threshold delivers nothing regardless; SettingsView reports both as
	// warnings rather than refusing the save.
	Enabled bool `json:"enabled"`
	// PendingThreshold alerts when the pending count reaches it. Zero
	// disables the count condition.
	PendingThreshold int `json:"pending_threshold"`
	// OldestPendingDays alerts when the oldest pending item reaches this age
	// in days. Zero disables the age condition.
	OldestPendingDays int `json:"oldest_pending_days"`
	// CooldownHours is the minimum gap between two alerts while the queue
	// stays over threshold. A queue that drops back under and crosses again
	// alerts immediately: the cooldown suppresses repetition, not news.
	CooldownHours int `json:"cooldown_hours"`
	// Recipients is who the alert is sent to (#2909): people by address,
	// each member of a persona when it is sent, and channels (#1724).
	Recipients notification.Routing `json:"recipients"`
	// RemindPersonDays is after how many days the person a request waits on is
	// reminded of it, once, and ShowOthersDays after how many it is in the
	// queue of the others as well (#3710). Zero is never. Both are nil for a
	// queue that waits on nobody by name, and where nobody set them, until
	// SettingsOf fills in the defaults.
	RemindPersonDays *int `json:"remind_person_days,omitempty"`
	ShowOthersDays   *int `json:"show_others_days,omitempty"`
	// UpdatedBy and UpdatedAt describe the last admin write. They live in the
	// platform_settings audit columns, which are authoritative, so they are
	// excluded from the section value rather than written into it twice.
	UpdatedBy string    `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// DefaultSettings returns the configuration applied before an operator has
// written one for this queue: on, alerting on the queue's own age threshold,
// once a day at most, to nobody yet.
func (t Target) DefaultSettings() Settings {
	return t.complete(Settings{
		Enabled:           true,
		OldestPendingDays: t.DefaultOldestDays,
		CooldownHours:     DefaultCooldownHours,
	})
}

// complete fills in the periods of a queue that waits on people where nobody
// set them, and leaves them out for any other.
func (t Target) complete(s Settings) Settings {
	if !t.OnPeople {
		s.RemindPersonDays, s.ShowOthersDays = nil, nil
		return s
	}
	if s.RemindPersonDays == nil {
		s.RemindPersonDays = new(holding.DefaultRemindDays)
	}
	if s.ShowOthersDays == nil {
		s.ShowOthersDays = new(holding.DefaultShowDays)
	}
	return s
}

// Days are the periods of requests that wait on a person. Nobody is reminded
// while the reminders about the queue are off.
func (s Settings) Days() holding.Days {
	out := holding.Days{}
	if s.RemindPersonDays != nil && s.Enabled {
		out.Remind = *s.RemindPersonDays
	}
	if s.ShowOthersDays != nil {
		out.Show = *s.ShowOthersDays
	}
	return out
}

// Cooldown returns the configured re-alert gap, falling back to the default
// so a zero (or negative) stored value cannot turn every check into a send.
func (s Settings) Cooldown() time.Duration {
	if s.CooldownHours <= 0 {
		return DefaultCooldownHours * time.Hour
	}
	return time.Duration(s.CooldownHours) * time.Hour
}

// Crossed reports whether a queue of pending items whose oldest is
// oldestAgeDays old has crossed the configured threshold. Either condition
// alone is enough; a zero threshold disables its condition, and an empty
// queue never crosses.
func (s Settings) Crossed(pending, oldestAgeDays int) bool {
	if pending <= 0 {
		return false
	}
	if s.PendingThreshold > 0 && pending >= s.PendingThreshold {
		return true
	}
	return s.OldestPendingDays > 0 && oldestAgeDays >= s.OldestPendingDays
}

// Deliverable reports whether a crossing could actually reach anyone: the
// check is on, at least one threshold can fire, and someone or some channel
// is listed.
func (s Settings) Deliverable() bool {
	return s.Enabled && !s.Recipients.Empty() &&
		(s.PendingThreshold > 0 || s.OldestPendingDays > 0)
}
