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
	email, err := r.RenderGuestLink("bob@example.com", link)
	require.NoError(t, err)

	assert.Equal(t, "bob@example.com", email.To)
	assert.Equal(t, "ACME Data: your one-time view link", email.Subject)
	for _, body := range []string{email.HTML, email.Text} {
		assert.Contains(t, body, link)
		assert.Contains(t, body, "expires in 15 minutes")
	}
	assert.Contains(t, email.HTML, "Open the shared item", "the guest link button carries its own label")
	assert.NotContains(t, email.HTML, "Unsubscribe", "a transactional send carries no unsubscribe footer")
	assert.Empty(t, email.UnsubURL, "a transactional send must not trigger List-Unsubscribe headers")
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
		{"account", []notification.Notification{row(notification.CategoryAccount, notification.KindAddressAdded)}, ""},
	}
	for _, tc := range cases {
		e, err := r.Render(tc.rows)
		require.NoError(t, err, tc.name)
		assert.Equal(t, "https://p.example.com/u?c="+tc.want, e.UnsubURL, tc.name)
	}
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
	assert.NotContains(t, email.HTML, "unsubscribe")
	assert.NotContains(t, email.Text, "Unsubscribe")
	assert.Empty(t, email.UnsubURL)
}
