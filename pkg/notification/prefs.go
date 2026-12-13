package notification

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// EmailCategories are the categories a person chooses email for (#2906), in
// the order the settings page lists them. CategoryAccount is not among them:
// a change to how a person signs in is always emailed, so a change they did
// not make reaches them.
var EmailCategories = []string{
	CategoryShare, CategoryComment, CategoryMention, CategoryApproval, CategoryAlert,
	CategoryScriptRun, CategoryConnectionAuth, CategoryReviewQueue, CategoryVerification,
	CategoryChannel, CategoryMessage,
}

// categoryLabels are the names the settings page and the unsubscribe page
// give each category a person chooses email for.
var categoryLabels = map[string]string{
	CategoryShare:          "Shares",
	CategoryComment:        "Feedback",
	CategoryMention:        "Mentions",
	CategoryApproval:       "Approvals",
	CategoryAlert:          "Alerts",
	CategoryScriptRun:      "Automations",
	CategoryConnectionAuth: "Connections",
	CategoryReviewQueue:    "Knowledge review",
	CategoryVerification:   "Verification",
	CategoryChannel:        "Channels",
	CategoryMessage:        "Messages",
	CategoryAccount:        "Account",
}

// CategoryLabel returns the name a person reads for category, or category
// itself when it has none.
func CategoryLabel(category string) string {
	if l, ok := categoryLabels[category]; ok {
		return l
	}
	return category
}

// Prefs is one person's email preferences: for each category, whether its
// notifications are emailed at once, in a daily digest, or not at all. They
// decide only email. Every notification addressed to the person reaches
// their Inbox whatever they say (#2906).
type Prefs struct {
	Email string `json:"email"`
	// Categories maps each of EmailCategories to ModeImmediate, ModeDaily or
	// ModeOff. A category with no entry is ModeImmediate.
	Categories map[string]string `json:"categories"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

// DefaultPrefs returns the preferences of a person who never chose any:
// every category emailed at once, per the platform's
// important-features-default-on convention.
func DefaultPrefs(email string) Prefs {
	return Prefs{Email: email, Categories: AllCategories(ModeImmediate).Categories}
}

// ModeFor returns how a notification of category is emailed. Account is
// always emailed at once, and a category the person never set is too.
func (p Prefs) ModeFor(category string) string {
	if category == CategoryAccount {
		return ModeImmediate
	}
	if m, ok := p.Categories[category]; ok && ValidMode(m) {
		return m
	}
	return ModeImmediate
}

// AllOff reports whether every category the person chooses is off.
func (p Prefs) AllOff() bool {
	for _, c := range EmailCategories {
		if p.ModeFor(c) != ModeOff {
			return false
		}
	}
	return true
}

// Normalized returns p with an entry for every category, so a reader sees a
// value for each one the settings page lists.
func (p Prefs) Normalized() Prefs {
	out := make(map[string]string, len(EmailCategories))
	for _, c := range EmailCategories {
		out[c] = p.ModeFor(c)
	}
	p.Categories = out
	return p
}

// PrefsUpdate carries the categories a write changes; a category it does not
// name keeps its value.
type PrefsUpdate struct {
	Categories map[string]string `json:"categories,omitempty"`
}

// AllCategories returns the update that sets every category to mode.
func AllCategories(mode string) PrefsUpdate {
	u := PrefsUpdate{Categories: make(map[string]string, len(EmailCategories))}
	for _, c := range EmailCategories {
		u.Categories[c] = mode
	}
	return u
}

// Validate refuses a category that is not one of EmailCategories and a mode
// that is not one of the delivery modes.
func (u PrefsUpdate) Validate() error {
	for c, m := range u.Categories {
		if c == CategoryAccount {
			return errors.New("account email is always sent, so it has no setting")
		}
		if !EmailCategory(c) {
			return fmt.Errorf("unknown category %q", c)
		}
		if !ValidMode(m) {
			return fmt.Errorf("the %s setting must be off, immediate or daily", c)
		}
	}
	return nil
}

// Apply overlays the update's categories onto p, leaving the rest untouched.
// Which fields a partial write may leave alone is a property of the
// preference model rather than of any one backend, so every store applies an
// update the same way by calling this.
func (u PrefsUpdate) Apply(p *Prefs) {
	*p = p.Normalized()
	maps.Copy(p.Categories, u.Categories)
}

// EmailCategory reports whether c is a category a person chooses email for.
func EmailCategory(c string) bool { return slices.Contains(EmailCategories, c) }

// ValidMode reports whether m is one of the delivery modes.
func ValidMode(m string) bool {
	return m == ModeOff || m == ModeImmediate || m == ModeDaily
}

// PrefsStore persists per-user notification preferences.
type PrefsStore interface {
	// Get returns the user's preferences, falling back to DefaultPrefs when
	// no row exists. It never returns an error for an unknown user.
	Get(ctx context.Context, email string) (Prefs, error)
	// Set upserts the user's preferences, applying u over the current values.
	Set(ctx context.Context, email string, u PrefsUpdate) (Prefs, error)
}
