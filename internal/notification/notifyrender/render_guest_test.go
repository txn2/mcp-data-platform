package notifyrender

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func TestRenderGuestLink(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data", BaseURL: "https://platform.example.com"})
	require.NoError(t, err)

	link := "https://platform.example.com/portal/view/tok1/guest?otk=abc123"
	stop := "https://platform.example.com/portal/notifications/unsubscribe?tok=x"
	email, err := r.RenderGuestLink(GuestLink{
		To: "bob@example.com", URL: link, StopURL: stop, Item: "Store traffic", Kind: "asset",
		SharedBy: "Lena Fischer", SharedByEmail: "lena@example.com", Until: time.Date(2026, 12, 22, 16, 25, 0, 0, time.UTC), Again: true,
	})
	require.NoError(t, err)

	assert.Equal(t, "bob@example.com", email.To)
	assert.Equal(t, "Lena Fischer via ACME Data", email.SenderName(""))
	assert.Equal(t, "Your link to “Store traffic”", email.Subject)
	for _, body := range []string{email.Text, htmlWords(email.HTML)} {
		for _, want := range []string{
			"Lena Fischer (lena@example.com) shared this asset with you.", "The link can be used once, until 4:25 PM, UTC.",
			"You requested more than one link. Each link can be used once.", "If the link has expired or was already used, open it to request a new one.",
			"If you did not request it, you can ignore this email.", "Manage other emails from this portal",
		} {
			assert.Contains(t, body, want)
		}
	}
	for _, body := range []string{email.Text, email.HTML} {
		assert.Contains(t, body, link)
		assert.Contains(t, body, stop)
	}
	assert.Empty(t, email.UnsubURL, "a transactional send must not trigger List-Unsubscribe headers")

	email, err = r.RenderGuestLink(GuestLink{To: "bob@example.com", URL: link})
	require.NoError(t, err)
	assert.Equal(t, "ACME Data", email.SenderName(""))
	assert.Contains(t, email.Text, "Someone shared this item with you.")
	assert.NotContains(t, email.Text, "Manage other emails")
}

func TestRenderIncludesUnsubscribeFooter(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data", BaseURL: "https://platform.example.com"})
	require.NoError(t, err)
	r.SetUnsubscribeURLFn(func(email, category string) string {
		return "https://platform.example.com/portal/notifications/unsubscribe?tok=TOK-" + email + "&c=" + category
	})

	email, err := r.Render([]notification.Notification{{
		Recipient: "bob@example.com",
		Category:  notification.CategoryShare,
		CreatedAt: time.Now(),
		Payload: notification.Payload{
			Kind: notification.KindAsset, ItemID: "a1", ItemTitle: "Report",
			Actor: "alice@example.com", Link: "https://platform.example.com/portal/view/tok1",
		},
	}})
	require.NoError(t, err)

	for _, body := range []string{email.HTML, email.Text} {
		assert.Contains(t, body, "/portal/notifications/unsubscribe?tok=TOK-bob@example.com")
	}
	assert.Equal(t, "https://platform.example.com/portal/notifications/unsubscribe?tok=TOK-bob@example.com&c=share",
		email.UnsubURL, "the sender needs the link to emit List-Unsubscribe headers, naming the email's category")
}

// TestRenderUnsubscribeNamesOneCategory (#2906): a digest of one category's
// rows names it, so a one-click turns that category off; a digest of several,
// or of a category no one chooses email for, names none.
func TestRenderUnsubscribeNamesOneCategory(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data", BaseURL: "https://platform.example.com"})
	require.NoError(t, err)
	r.SetUnsubscribeURLFn(func(_, category string) string { return "https://p.example.com/u?c=" + category })
	row := func(category, kind string) notification.Notification {
		return notification.Notification{
			Recipient: "bob@example.com", Category: category, CreatedAt: time.Now(),
			Payload: notification.Payload{Kind: kind, ItemTitle: "Report", Actor: "alice@example.com"},
		}
	}
	cases := []struct {
		name string
		rows []notification.Notification
		want string
	}{
		{"one category", []notification.Notification{row(notification.CategoryComment, notification.KindComment), row(notification.CategoryComment, notification.KindComment)}, "comment"},
		{"several", []notification.Notification{row(notification.CategoryComment, notification.KindComment), row(notification.CategoryShare, notification.KindAsset)}, ""},
	}
	for _, tc := range cases {
		e, err := r.Render(tc.rows)
		require.NoError(t, err, tc.name)
		assert.Equal(t, "https://p.example.com/u?c="+tc.want, e.UnsubURL, tc.name)
	}
	e, err := r.Render([]notification.Notification{row(notification.CategoryAccount, notification.KindAddressAdded)})
	require.NoError(t, err)
	assert.Empty(t, e.UnsubURL, "an email about how someone signs in is always sent")
	assert.Contains(t, e.Text, "Emails about your account security cannot be turned off.")
}

func TestRenderOmitsUnsubscribeFooterWithoutBuilder(t *testing.T) {
	r, err := NewRenderer(Branding{Name: "ACME Data"})
	require.NoError(t, err)

	email, err := r.Render([]notification.Notification{{
		Recipient: "bob@example.com",
		Category:  notification.CategoryShare,
		Payload:   notification.Payload{Kind: notification.KindAsset, ItemTitle: "Report", Actor: "alice@example.com"},
	}})
	require.NoError(t, err)
	assert.NotContains(t, email.HTML, "stop these emails")
	assert.NotContains(t, email.Text, "Stop these emails")
	assert.Empty(t, email.UnsubURL)
}
