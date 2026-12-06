package connalert

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func TestSettingsInput_Validate(t *testing.T) {
	t.Run("an unset window takes the default", func(t *testing.T) {
		in := SettingsInput{Enabled: true}
		require.Empty(t, in.Validate())
		assert.Equal(t, DefaultEscalateAfterHours, in.EscalateAfterHours)
	})

	t.Run("a window outside its bounds is refused", func(t *testing.T) {
		in := SettingsInput{EscalateAfterHours: -1}
		assert.Contains(t, in.Validate(), "escalate_after_hours must be between")

		over := SettingsInput{EscalateAfterHours: maxEscalateAfterHours + 1}
		assert.Contains(t, over.Validate(), "escalate_after_hours must be between")
	})

	t.Run("the input becomes the stored settings over the stored recipients", func(t *testing.T) {
		stored := notification.Routing{People: []string{"old@example.com"}, Channels: []string{"ops"}}
		in := SettingsInput{
			Enabled: true, EscalateAfterHours: 6,
			Recipients: &notification.RoutingInput{People: &[]string{"Ops <OPS@Example.com>", "ops@example.com", "oncall@example.com"}},
		}
		require.Empty(t, in.Validate())
		got, err := in.Settings(stored)
		require.NoError(t, err)
		assert.Equal(t, Settings{
			Enabled: true, EscalateAfterHours: 6,
			Recipients: notification.Routing{People: []string{"ops@example.com", "oncall@example.com"}, Personas: []string{}, Channels: []string{"ops"}},
		}, got, "one person listed in two shapes is one recipient, and the channels left out are kept")
	})

	t.Run("an unparseable address or too many people is refused", func(t *testing.T) {
		_, err := (&SettingsInput{Recipients: &notification.RoutingInput{People: &[]string{"not-an-address"}}}).Settings(notification.Routing{})
		require.ErrorContains(t, err, "is not an email address")
		many := make([]string, 11)
		for i := range many {
			many[i] = string(rune('a' + i))
		}
		_, err = (&SettingsInput{Recipients: &notification.RoutingInput{Channels: &many}}).Settings(notification.Routing{})
		require.ErrorContains(t, err, "at most 10 channels")
	})

	t.Run("channels alone keep the escalation from going nowhere", func(t *testing.T) {
		s := Settings{Enabled: true, Recipients: notification.Routing{Channels: []string{"ops"}}}
		assert.Empty(t, s.View().Warnings)
		assert.Equal(t, []string{"ops"}, s.View().Recipients.Channels)
		assert.Equal(t, []string{}, Settings{}.View().Recipients.Channels)
	})
}

func TestSettings_View(t *testing.T) {
	t.Run("an enabled configuration with nobody to escalate to warns", func(t *testing.T) {
		view := Settings{Enabled: true, EscalateAfterHours: 24}.View()
		assert.Equal(t, []string{NoRecipientsWarning}, view.Warnings)
		assert.Equal(t, notification.Routing{People: []string{}, Personas: []string{}, Channels: []string{}}, view.Recipients,
			"never null, so the editor has one empty state")
	})

	t.Run("a configured escalation does not warn", func(t *testing.T) {
		view := Settings{Enabled: true, Recipients: notification.Routing{Personas: []string{"ops"}}}.View()
		assert.Empty(t, view.Warnings)
	})

	t.Run("a disabled alert does not warn about recipients it will not use", func(t *testing.T) {
		assert.Empty(t, Settings{Enabled: false}.View().Warnings)
	})

	t.Run("the audit columns are carried through", func(t *testing.T) {
		at := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
		view := Settings{UpdatedBy: "admin@example.com", UpdatedAt: at}.View()
		assert.Equal(t, "admin@example.com", view.UpdatedBy)
		assert.Equal(t, at, view.UpdatedAt)
	})
}

func TestSettings_EscalateAfter(t *testing.T) {
	assert.Equal(t, 6*time.Hour, Settings{EscalateAfterHours: 6}.EscalateAfter())
	assert.Equal(t, DefaultEscalateAfterHours*time.Hour, Settings{}.EscalateAfter(),
		"an unset window is the default, not no window at all")
	assert.Equal(t, DefaultEscalateAfterHours*time.Hour, Settings{EscalateAfterHours: -3}.EscalateAfter())
}
