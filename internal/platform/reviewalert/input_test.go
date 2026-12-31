package reviewalert

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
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
		{"a period below never is refused", SettingsInput{RemindPersonDays: new(-1)}, "remind_person_days must be between 0 and 365"},
		{"a period of over a year is refused", SettingsInput{ShowOthersDays: new(maxPersonDays + 1)}, "show_others_days must be between 0 and 365"},
		{"never is a period", SettingsInput{RemindPersonDays: new(0), ShowOthersDays: new(maxPersonDays)}, ""},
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
	routing := notification.Routing{People: []string{"old@example.com"}, Personas: []string{"ops"}, Channels: []string{"chat"}}
	stored, queue := Settings{Recipients: routing}, ApprovalsTarget()
	in := SettingsInput{
		Enabled: true, PendingThreshold: 25, OldestPendingDays: 14, CooldownHours: 6,
		Recipients: &notification.RoutingInput{People: &[]string{"Ops Lead <Ops@Example.com>", " ops@example.com ", "second@example.com"}},
	}
	require.Empty(t, in.Validate())
	s, err := in.Settings(queue, stored)
	require.NoError(t, err)
	assert.True(t, s.Enabled)
	assert.Equal(t, 25, s.PendingThreshold)
	assert.Equal(t, 14, s.OldestPendingDays)
	assert.Equal(t, 6, s.CooldownHours)
	assert.Equal(t, notification.Routing{People: []string{"ops@example.com", "second@example.com"}, Personas: []string{"ops"}, Channels: []string{"chat"}}, s.Recipients,
		"one person listed twice is told once, and the lists left out are kept")

	cleared, err := (&SettingsInput{Recipients: &notification.RoutingInput{Channels: &[]string{}}}).Settings(queue, stored)
	require.NoError(t, err)
	assert.Equal(t, []string{}, cleared.Recipients.Channels, "an empty list clears")
	kept, err := (&SettingsInput{}).Settings(queue, stored)
	require.NoError(t, err)
	assert.Equal(t, routing, kept.Recipients, "no recipients keeps every list")

	_, err = (&SettingsInput{Recipients: &notification.RoutingInput{People: &[]string{"not-an-address"}}}).Settings(queue, stored)
	require.ErrorContains(t, err, `"not-an-address" is not an email address`)
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("p%d@example.com", i)
	}
	_, err = (&SettingsInput{Recipients: &notification.RoutingInput{People: &many}}).Settings(queue, stored)
	require.ErrorContains(t, err, "at most 50 people")
}

// TestPersonPeriods: the periods of requests that wait on a person (#3710)
// are the approvals queue's alone. They are 2 and 5 days where nobody set
// them, a saved zero is never, one left out keeps its value, and nobody is
// reminded while the reminders are off.
func TestPersonPeriods(t *testing.T) {
	queue := ApprovalsTarget()
	assert.Equal(t, holding.Days{Remind: 2, Show: 5}, queue.DefaultSettings().Days())
	assert.Equal(t, holding.Days{Remind: 2, Show: 5}, queue.complete(Settings{Enabled: true}).Days(), "settings stored before there were periods")
	assert.Equal(t, holding.Days{Show: 5}, queue.complete(Settings{}).Days(), "the reminders are off")

	saved, err := (&SettingsInput{Enabled: true, RemindPersonDays: new(0)}).Settings(queue, Settings{ShowOthersDays: new(9)})
	require.NoError(t, err)
	assert.Equal(t, holding.Days{Remind: 0, Show: 9}, saved.Days())
	assert.Equal(t, holding.Days{Remind: 0, Show: 9}, queue.complete(saved).Days(), "zero is not read as unset")

	other, err := (&SettingsInput{Enabled: true, RemindPersonDays: new(3)}).Settings(KnowledgeTarget(), Settings{})
	require.NoError(t, err)
	assert.Nil(t, other.RemindPersonDays, "suggestions wait on nobody by name")
	assert.Equal(t, holding.Days{}, KnowledgeTarget().DefaultSettings().Days())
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
