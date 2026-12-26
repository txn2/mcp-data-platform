//go:build integration

package conversations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

const threadOf = "/api/v1/portal/threads/"

// failing asks for path and holds that the answer is a plain 500 that says
// what could not be done, and nothing about the database.
func (f inbox) failing(who, method, path, says string) {
	f.t.Helper()
	var got struct {
		Detail string `json:"detail"`
	}
	assert.Equal(f.t, http.StatusInternalServerError, f.ask(who, method, path, "", &got), path)
	assert.Equal(f.t, says, got.Detail, path)
}

// TestNobodyIsAnsweredRealDB: every route wants a person.
func TestNobodyIsAnsweredRealDB(t *testing.T) {
	f := newInbox(t)
	for _, route := range []string{
		"GET " + recentPath, "GET " + generalPath, "GET " + generalPath + "/alike?text=store", "GET " + ofPagePath + "?knowledge_page_id=kp",
		"GET " + threadOf + "g-2/conversation", "POST " + threadOf + "g-2/read",
	} {
		method, path, _ := strings.Cut(route, " ")
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))
		assert.Equal(t, http.StatusUnauthorized, rec.Code, route)
		assert.NotContains(t, rec.Body.String(), "g-2", route)
	}
}

// TestWithoutAnAddressRealDB: an API key has no address: it reads, and nothing
// is noted for it, which would be everybody's without one.
func TestWithoutAnAddressRealDB(t *testing.T) {
	f := newInbox(t)
	ctx := access.ContextWithUser(context.Background(), &access.User{UserID: "apikey:etl", Roles: []string{"analyst"}})
	ctx = portalperm.WithAccess(ctx, rights([]string{"analyst"}))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, threadOf+"g-1/read", http.NoBody))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var noted int
	require.NoError(t, f.db.QueryRow(`SELECT count(*) FROM portal_thread_reads`).Scan(&noted))
	assert.Zero(t, noted)
}

// TestWrongQuestionsRealDB: what a list cannot do is said, on each of them.
func TestWrongQuestionsRealDB(t *testing.T) {
	f := newInbox(t)
	for path, says := range map[string]string{
		recentPath + "?f.must=no":                   "must is yes, or left out",
		generalPath + "?f.open=yes&f.open=no":       "open is yes, or left out",
		generalPath + "/alike?text=+":               "text must have 1 to 2000 characters",
		ofPagePath:                                  "knowledge_page_id names the page",
		ofPagePath + "?knowledge_page_id=kp&page=x": "page",
	} {
		var got struct {
			Detail string `json:"detail"`
		}
		assert.Equal(t, http.StatusBadRequest, f.ask("priya", http.MethodGet, path, "", &got), path)
		assert.Contains(t, got.Detail, says, path)
	}
}

// TestAConversationThatCannotBeReadRealDB: a failure is said as one. It is not
// an empty list, and not a conversation that is not there.
func TestAConversationThatCannotBeReadRealDB(t *testing.T) {
	const oneFailed = "the conversation could not be read; try again"
	t.Run("who has access cannot be read", func(t *testing.T) {
		f := newInbox(t)
		f.exec(`ALTER TABLE portal_shares RENAME TO shares_gone`)
		f.failing("guest", http.MethodGet, threadOf+"t-open/conversation", oneFailed)
		f.failing("guest", http.MethodPost, threadOf+"t-open/read", oneFailed)
	})
	t.Run("the page cannot be read", func(t *testing.T) {
		f := newInbox(t)
		f.exec(`ALTER TABLE portal_knowledge_pages RENAME TO pages_gone`)
		f.failing("priya", http.MethodGet, ofPagePath+"?knowledge_page_id=kp", notRead)
	})
	t.Run("the messages cannot be read", func(t *testing.T) {
		f := newInbox(t)
		f.exec(`ALTER TABLE portal_thread_events RENAME TO events_gone`)
		f.failing("priya", http.MethodGet, recentPath, notRead)
		f.failing("priya", http.MethodGet, generalPath, notRead)
		f.failing("priya", http.MethodGet, ofPagePath+"?knowledge_page_id=kp", notRead)
		f.failing("priya", http.MethodGet, generalPath+"/alike?text=store", "the posts could not be read")
		f.failing("priya", http.MethodGet, threadOf+"t-mine/conversation", oneFailed)
	})
	t.Run("only what was said cannot be read", func(t *testing.T) {
		f := newInbox(t)
		f.api.Threads = silent{f.api.Threads}
		f.failing("priya", http.MethodGet, threadOf+"t-mine/conversation", oneFailed)
	})
	t.Run("that it was read cannot be noted", func(t *testing.T) {
		f := newInbox(t)
		f.exec(`ALTER TABLE portal_thread_reads ADD CONSTRAINT refuse CHECK (reader = '')`)
		f.failing("priya", http.MethodPost, threadOf+"t-mine/read", "your message could not be saved; try again")
	})
}

// silent is a store whose messages cannot be read.
type silent struct{ threads.ThreadStore }

func (silent) ListEvents(context.Context, string) ([]threads.ThreadEvent, error) {
	return nil, errors.New("down")
}

// TestAPersonWhoReadsNoPagesRealDB: a conversation about a knowledge page is
// not in the list of someone whose persona has no Knowledge.
func TestAPersonWhoReadsNoPagesRealDB(t *testing.T) {
	f := newInbox(t)
	u := &access.User{UserID: "priya", Email: "priya@example.com", Roles: []string{"analyst"}}
	may := rights(u.Roles)
	may.Knowledge = "none"
	ctx := portalperm.WithAccess(access.ContextWithUser(context.Background(), u), may)
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, recentPath, http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "t-mine")
	assert.NotContains(t, rec.Body.String(), "t-page")
}

// TestDescribeThatFailsRealDB: entries that name no conversation need nothing
// read; for the others a failure is one, whichever part of them failed.
func TestDescribeThatFailsRealDB(t *testing.T) {
	u := &access.User{UserID: "priya", Email: "priya@example.com", Roles: []string{"analyst"}}
	ctx := portalperm.WithAccess(access.ContextWithUser(context.Background(), u), rights(u.Roles))
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)
	other := []waiting.Entry{{Kind: "approval", ID: "x"}}
	mention := func() []waiting.Entry {
		return []waiting.Entry{{Kind: waiting.KindMention, ID: "m", Thread: "t-mine", Message: "e1"}}
	}
	for _, table := range []string{"portal_threads", "portal_shares", "portal_thread_events"} {
		f := newInbox(t)
		f.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		entries := mention()
		require.Error(t, f.api.Describe(r, u, entries), table)
		assert.Nil(t, entries[0].Conversation, table)
		require.NoError(t, f.api.Describe(r, u, other), "nothing of it is about a conversation")
		assert.Nil(t, other[0].Conversation)
	}
}
