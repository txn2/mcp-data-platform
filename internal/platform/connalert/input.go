package connalert

import (
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Input bounds. They keep a typo from turning the escalation into a mail loop
// or an unreachable window, not to express policy.
const (
	// maxEscalateAfterHours is a sanity bound on the window (30 days).
	maxEscalateAfterHours = 720
)

// NoRecipientsWarning is reported for a configuration that saves cleanly and
// escalates nowhere. It is a warning rather than a validation error because
// that configuration is the default and a reasonable choice: the person who
// authorized the connection is still told, and nobody else is.
const NoRecipientsWarning = "no people, personas or channels are configured, so only the person who authorized a connection is told when it is revoked"

// SettingsInput is the write shape for the admin alert configuration.
type SettingsInput struct {
	Enabled            bool `json:"enabled" example:"true"`
	EscalateAfterHours int  `json:"escalate_after_hours" example:"24"`
	// Recipients is who the escalation is sent to (#2909). A list left out
	// keeps the stored one; an empty list clears it.
	Recipients *notification.RoutingInput `json:"recipients,omitempty"`
}

// Validate fills the default window and returns a non-empty message when it
// is out of bounds. The recipients are checked by Settings.
func (in *SettingsInput) Validate() string {
	if in.EscalateAfterHours == 0 {
		in.EscalateAfterHours = DefaultEscalateAfterHours
	}
	if in.EscalateAfterHours < 1 || in.EscalateAfterHours > maxEscalateAfterHours {
		return fmt.Sprintf("escalate_after_hours must be between 1 and %d", maxEscalateAfterHours)
	}
	return ""
}

// Settings maps the validated input over the stored recipients to the
// settings to store, or the reason its recipients are invalid. Whether each
// persona and channel exists is checked by the admin route, which holds them.
func (in *SettingsInput) Settings(stored notification.Routing) (Settings, error) {
	recipients, err := in.Recipients.Apply(stored)
	if err != nil {
		return Settings{}, err //nolint:wrapcheck // the message is the refusal the route answers with
	}
	return Settings{Enabled: in.Enabled, EscalateAfterHours: in.EscalateAfterHours, Recipients: recipients}, nil
}

// SettingsView is the read shape for the admin alert configuration.
type SettingsView struct {
	Enabled            bool                 `json:"enabled" example:"true"`
	EscalateAfterHours int                  `json:"escalate_after_hours" example:"24"`
	Recipients         notification.Routing `json:"recipients"`
	UpdatedBy          string               `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt          time.Time            `json:"updated_at"`
	// Warnings describes a configuration that saves cleanly but escalates
	// nowhere. They never block a save; they exist so the operator sees what
	// the setting does at the surface where it was chosen.
	Warnings []string `json:"warnings,omitempty"`
}

// View maps stored settings to the read shape.
func (s Settings) View() SettingsView {
	return SettingsView{
		Enabled:            s.Enabled,
		EscalateAfterHours: s.EscalateAfterHours,
		Recipients:         s.Recipients.Normalized(),
		UpdatedBy:          s.UpdatedBy,
		UpdatedAt:          s.UpdatedAt,
		Warnings:           s.warnings(),
	}
}

// warnings reports an enabled configuration that escalates nowhere.
func (s Settings) warnings() []string {
	if !s.Enabled || !s.Recipients.Empty() {
		return nil
	}
	return []string{NoRecipientsWarning}
}
