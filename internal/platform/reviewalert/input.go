package reviewalert

import (
	"cmp"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Input bounds. They exist to keep a typo from turning the alert into a mail
// loop or an unreadable configuration, not to express policy.
const (
	// maxPendingThreshold is a sanity bound on the count threshold.
	maxPendingThreshold = 1_000_000
	// maxOldestPendingDays is a sanity bound on the age threshold (10 years).
	maxOldestPendingDays = 3650
	// maxCooldownHours is a sanity bound on the re-alert gap (30 days).
	maxCooldownHours = 720
	// maxPersonDays is a sanity bound on the periods of requests that wait on
	// a person (1 year).
	maxPersonDays = 365
)

// Warnings reported by SettingsView for a configuration that saves cleanly but
// delivers nothing. They are warnings rather than validation errors so an
// operator can enable the check and fill in the rest, in either order.
const (
	// NoRecipientsWarning is reported when the check is on with an empty
	// recipient list.
	NoRecipientsWarning = "no people, personas or channels are configured, so no alert will be delivered; add a recipient"
	// NoThresholdWarning is reported when the check is on with both
	// thresholds cleared.
	NoThresholdWarning = "both thresholds are 0, so nothing can cross; set a pending count, an age in days, or both"
)

// SettingsInput is the write shape for the admin alert configuration.
type SettingsInput struct {
	Enabled           bool `json:"enabled" example:"true"`
	PendingThreshold  int  `json:"pending_threshold" example:"25"`
	OldestPendingDays int  `json:"oldest_pending_days" example:"30"`
	CooldownHours     int  `json:"cooldown_hours" example:"24"`
	// Recipients is who the alert is sent to (#2909). A list left out keeps
	// the stored one; an empty list clears it.
	Recipients *notification.RoutingInput `json:"recipients,omitempty"`
	// RemindPersonDays and ShowOthersDays are for approvals alone (#3710):
	// after how many days the person a request waits on is reminded once, and
	// after how many it is among the administrator requests too. 0 is never, and
	// one left out keeps the stored value.
	RemindPersonDays *int `json:"remind_person_days,omitempty" example:"2"`
	ShowOthersDays   *int `json:"show_others_days,omitempty" example:"5"`
}

// Validate fills the default cooldown and returns a non-empty message when a
// number is out of bounds. The recipients are checked by Settings.
func (in *SettingsInput) Validate() string {
	if in.CooldownHours == 0 {
		in.CooldownHours = DefaultCooldownHours
	}
	return in.validateBounds()
}

// validateBounds checks the numeric fields against their sanity bounds.
func (in *SettingsInput) validateBounds() string {
	if in.PendingThreshold < 0 || in.PendingThreshold > maxPendingThreshold {
		return fmt.Sprintf("pending_threshold must be between 0 and %d", maxPendingThreshold)
	}
	if in.OldestPendingDays < 0 || in.OldestPendingDays > maxOldestPendingDays {
		return fmt.Sprintf("oldest_pending_days must be between 0 and %d", maxOldestPendingDays)
	}
	if in.CooldownHours < 1 || in.CooldownHours > maxCooldownHours {
		return fmt.Sprintf("cooldown_hours must be between 1 and %d", maxCooldownHours)
	}
	if outOfPersonDays(in.RemindPersonDays) {
		return fmt.Sprintf("remind_person_days must be between 0 and %d", maxPersonDays)
	}
	if outOfPersonDays(in.ShowOthersDays) {
		return fmt.Sprintf("show_others_days must be between 0 and %d", maxPersonDays)
	}
	return ""
}

func outOfPersonDays(days *int) bool { return days != nil && (*days < 0 || *days > maxPersonDays) }

// Settings maps the validated input over the stored settings to the ones to
// store for the queue t, or the reason its recipients are invalid. Whether each persona and
// channel exists is checked by the admin route, which holds them.
func (in *SettingsInput) Settings(t Target, stored Settings) (Settings, error) {
	recipients, err := in.Recipients.Apply(stored.Recipients)
	if err != nil {
		return Settings{}, err
	}
	return t.complete(Settings{
		Enabled:           in.Enabled,
		PendingThreshold:  in.PendingThreshold,
		OldestPendingDays: in.OldestPendingDays,
		CooldownHours:     in.CooldownHours,
		Recipients:        recipients,
		RemindPersonDays:  cmp.Or(in.RemindPersonDays, stored.RemindPersonDays),
		ShowOthersDays:    cmp.Or(in.ShowOthersDays, stored.ShowOthersDays),
	}), nil
}

// SettingsView is the read shape for the admin alert configuration.
type SettingsView struct {
	Enabled           bool                 `json:"enabled" example:"true"`
	PendingThreshold  int                  `json:"pending_threshold" example:"25"`
	OldestPendingDays int                  `json:"oldest_pending_days" example:"30"`
	CooldownHours     int                  `json:"cooldown_hours" example:"24"`
	Recipients        notification.Routing `json:"recipients"`
	// RemindPersonDays and ShowOthersDays are of approvals alone (#3710): when
	// the person a request waits on is reminded, and when the others see it too.
	RemindPersonDays *int      `json:"remind_person_days,omitempty" example:"2"`
	ShowOthersDays   *int      `json:"show_others_days,omitempty" example:"5"`
	UpdatedBy        string    `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt        time.Time `json:"updated_at"`
	// Warnings describes a configuration that saves cleanly but delivers
	// nothing. They never block a save; they exist so the operator sees the
	// gap at the surface where the setting was chosen.
	Warnings []string `json:"warnings,omitempty"`
}

// View maps stored settings to the read shape.
func (s Settings) View() SettingsView {
	return SettingsView{
		Enabled:           s.Enabled,
		PendingThreshold:  s.PendingThreshold,
		OldestPendingDays: s.OldestPendingDays,
		CooldownHours:     s.CooldownHours,
		Recipients:        s.Recipients.Normalized(),
		RemindPersonDays:  s.RemindPersonDays,
		ShowOthersDays:    s.ShowOthersDays,
		UpdatedBy:         s.UpdatedBy,
		UpdatedAt:         s.UpdatedAt,
		Warnings:          s.warnings(),
	}
}

// warnings reports the ways an enabled configuration can still deliver
// nothing.
func (s Settings) warnings() []string {
	if !s.Enabled {
		return nil
	}
	var out []string
	if s.Recipients.Empty() {
		out = append(out, NoRecipientsWarning)
	}
	if s.PendingThreshold <= 0 && s.OldestPendingDays <= 0 {
		out = append(out, NoThresholdWarning)
	}
	return out
}
