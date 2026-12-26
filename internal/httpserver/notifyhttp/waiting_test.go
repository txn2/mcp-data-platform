package notifyhttp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// asked is a request whose portal areas are a, as the access gate leaves them.
func asked(a persona.PortalAccess) *http.Request {
	return httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), a), http.MethodGet, waiting.Route, http.NoBody)
}

// TestMentionSource_IsTheUnreadMentions holds the mention entries (#2907):
// the caller's unread mention rows in the Inbox, each naming the thread a
// reply is posted to and who wrote it.
func TestMentionSource_IsTheUnreadMentions(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	store := &fakeHistoryStore{total: 1, rows: []notification.Notification{{
		ID: 41, Category: notification.CategoryMention, VisibleAt: at,
		Payload: notification.Payload{Kind: notification.KindMention, Actor: "lee@example.com", ItemID: "thr_1", ItemTitle: "Q3 revenue", Message: "@you see row 4"},
	}}}
	api := &HistoryAPI{Store: store, UserEmail: func(*http.Request) string { return "Sam <SAM@example.com>" }}

	got, err := entriesOf(api.MentionSource().Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"}, waiting.DefaultLimit))
	require.NoError(t, err)
	require.Len(t, got, 1)
	e := got[0]
	assert.Equal(t, waiting.KindMention, e.Kind)
	assert.Equal(t, "41", e.ID)
	assert.Equal(t, "lee@example.com", e.AskedBy)
	assert.Equal(t, &waiting.About{Type: "thread", ID: "thr_1", Title: "Q3 revenue"}, e.About)
	assert.True(t, e.Since.Equal(at))
	assert.Equal(t, "/portal/feedback#thread-thr_1", e.Link)
	assert.NotEmpty(t, e.Title)
	item, ok := e.Record.(HistoryItem)
	require.True(t, ok)
	assert.True(t, item.Unread)
	assert.Equal(t, "thr_1", item.ItemID)

	f := store.lastList
	assert.Equal(t, "sam@example.com", f.Recipient, "the caller's own rows, by the normalized address")
	assert.Equal(t, notification.CategoryMention, f.Category)
	assert.True(t, f.Unread)
	assert.True(t, f.Inbox)
	assert.Equal(t, notification.MaxHistoryLimit, f.Limit)
}

// TestMentionSource_FollowsTheFeedbackArea shows no mention to a persona
// without the Feedback area, which reads no thread, and none to a caller with
// no address; a store that cannot be read is reported.
func TestMentionSource_FollowsTheFeedbackArea(t *testing.T) {
	off := false
	noFeedback := persona.FullPortalAccess()
	noFeedback.Feedback = &off
	store := &fakeHistoryStore{total: 1, rows: []notification.Notification{{ID: 1}}}
	api := &HistoryAPI{Store: store, UserEmail: func(*http.Request) string { return "sam@example.com" }}
	got, err := entriesOf(api.MentionSource().Waiting(asked(noFeedback), &access.User{}, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Empty(t, store.lastList.Recipient, "the store was not asked")

	api.UserEmail = func(*http.Request) string { return "" }
	got, err = entriesOf(api.MentionSource().Waiting(asked(persona.FullPortalAccess()), &access.User{}, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = entriesOf((&HistoryAPI{Store: store}).MentionSource().Waiting(asked(persona.FullPortalAccess()), &access.User{}, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)

	store.listErr = assert.AnError
	api.UserEmail = func(*http.Request) string { return "sam@example.com" }
	_, err = api.MentionSource().Waiting(asked(persona.FullPortalAccess()), &access.User{}, waiting.DefaultLimit)
	require.Error(t, err)
}

// entriesOf is what a source lists, once its number was checked against it.
func entriesOf(found waiting.Found, err error) ([]waiting.Entry, error) {
	if err == nil && found.Total != len(found.Entries) {
		return nil, fmt.Errorf("a source lists %d entries and counts %d", len(found.Entries), found.Total)
	}
	return found.Entries, err
}
