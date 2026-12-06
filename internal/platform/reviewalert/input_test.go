package reviewalert

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func TestSettingsInputValidate(t *testing.T) {
	tests := []struct {
		name    string
		in      SettingsInput
		wantMsg string
	}{
		{"valid input", SettingsInput{Enabled: true, OldestPendingDays: 30, CooldownHours: 12}, ""},
		{"negative pending threshold is refused", SettingsInput{PendingThreshold: -1}, "pending_threshold must be between 0 and 1000000"},
		{"absurd pending threshold is refused", SettingsInput{PendingThreshold: maxPendingThreshold + 1}, "pending_threshold must be between 0 and 1000000"},
		{"absurd age threshold is refused", SettingsInput{OldestPendingDays: maxOldestPendingDays + 1}, "oldest_pending_days must be between 0 and 3650"},
		{"cooldown below one hour is refused", SettingsInput{CooldownHours: -1}, "cooldown_hours must be between 1 and 720"},
		{"cooldown above the bound is refused", SettingsInput{CooldownHours: maxCooldownHours + 1}, "cooldown_hours must be between 1 and 720"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.in
			assert.Equal(t, tt.wantMsg, in.Validate())
		})
	}
	omitted := SettingsInput{Enabled: true, OldestPendingDays: 30}
	require.Empty(t, omitted.Validate())
	assert.Equal(t, DefaultCooldownHours, omitted.CooldownHours, "an omitted cooldown takes the default")
}

// TestSettingsInputSettings maps the input over the stored recipients
// (#2909): addresses in their compared form and deduplicated, a list left
// out kept, an empty list cleared, and a person that is not an address or
// a list past its bound refused.
func TestSettingsInputSettings(t *testing.T) {
	stored := notification.Routing{People: []string{"old@example.com"}, Personas: []string{"ops"}, Channels: []string{"chat"}}
	in := SettingsInput{
		Enabled: true, PendingThreshold: 25, OldestPendingDays: 14, CooldownHours: 6,
		Recipients: &notification.RoutingInput{People: &[]string{"Ops Lead <Ops@Example.com>", " ops@example.com ", "second@example.com"}},
	}
	require.Empty(t, in.Validate())
	s, err := in.Settings(stored)
	require.NoError(t, err)
	assert.True(t, s.Enabled)
	assert.Equal(t, 25, s.PendingThreshold)
	assert.Equal(t, 14, s.OldestPendingDays)
	assert.Equal(t, 6, s.CooldownHours)
	assert.Equal(t, notification.Routing{People: []string{"ops@example.com", "second@example.com"}, Personas: []string{"ops"}, Channels: []string{"chat"}}, s.Recipients,
		"one person listed twice is told once, and the lists left out are kept")

	cleared, err := (&SettingsInput{Recipients: &notification.RoutingInput{Channels: &[]string{}}}).Settings(stored)
	require.NoError(t, err)
	assert.Equal(t, []string{}, cleared.Recipients.Channels, "an empty list clears")
	kept, err := (&SettingsInput{}).Settings(stored)
	require.NoError(t, err)
	assert.Equal(t, stored, kept.Recipients, "no recipients keeps every list")

	_, err = (&SettingsInput{Recipients: &notification.RoutingInput{People: &[]string{"not-an-address"}}}).Settings(stored)
	require.ErrorContains(t, err, `"not-an-address" is not an email address`)
	many := make([]string, notification.MaxRoutingPeople+1)
	for i := range many {
		many[i] = fmt.Sprintf("p%d@example.com", i)
	}
	_, err = (&SettingsInput{Recipients: &notification.RoutingInput{People: &many}}).Settings(stored)
	require.ErrorContains(t, err, "at most 50 people")
}

func TestSettingsView(t *testing.T) {
	t.Run("carries the stored values and audit columns", func(t *testing.T) {
		updated := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
		v := Settings{
			Enabled: true, PendingThreshold: 25, OldestPendingDays: 30, CooldownHours: 24,
			Recipients: notification.Routing{People: []string{"ops@example.com"}},
			UpdatedBy:  "admin@example.com", UpdatedAt: updated,
		}.View()

		assert.True(t, v.Enabled)
		assert.Equal(t, 25, v.PendingThreshold)
		assert.Equal(t, []string{"ops@example.com"}, v.Recipients.People)
		assert.Equal(t, "admin@example.com", v.UpdatedBy)
		assert.Equal(t, updated, v.UpdatedAt)
		assert.Empty(t, v.Warnings, "a deliverable configuration warns about nothing")
	})

	t.Run("an unset recipient list serializes as empty arrays", func(t *testing.T) {
		v := Settings{}.View()
		assert.Equal(t, notification.Routing{People: []string{}, Personas: []string{}, Channels: []string{}}, v.Recipients)
	})

	t.Run("enabled with no recipients warns", func(t *testing.T) {
		v := Settings{Enabled: true, OldestPendingDays: 30}.View()
		assert.Equal(t, []string{NoRecipientsWarning}, v.Warnings)
	})

	t.Run("enabled with no threshold warns", func(t *testing.T) {
		v := Settings{Enabled: true, Recipients: notification.Routing{Personas: []string{"ops"}}}.View()
		assert.Equal(t, []string{NoThresholdWarning}, v.Warnings)
	})

	t.Run("both gaps warn together", func(t *testing.T) {
		v := Settings{Enabled: true}.View()
		assert.Len(t, v.Warnings, 2)
		assert.True(t, strings.Contains(strings.Join(v.Warnings, " "), "recipient"))
	})

	t.Run("a disabled check warns about nothing", func(t *testing.T) {
		assert.Empty(t, Settings{}.View().Warnings,
			"an operator who turned the check off is not missing a recipient list")
	})
}
