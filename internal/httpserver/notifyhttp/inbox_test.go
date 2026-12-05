package notifyhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// fakeInbox records which recipient each call was scoped to.
type fakeInbox struct {
	among     map[int64]bool
	marked    int64
	err       error
	recipient string
	ids       []int64
	itemID    string
}

func (f *fakeInbox) UnreadAmong(_ context.Context, r string, ids []int64) (map[int64]bool, error) {
	f.recipient, f.ids = r, ids
	return f.among, f.err
}

func (f *fakeInbox) MarkRead(_ context.Context, r string, ids []int64) (int64, error) {
	f.recipient, f.ids = r, ids
	return f.marked, f.err
}

func (f *fakeInbox) MarkReadAbout(_ context.Context, r, itemID string) (int64, error) {
	f.recipient, f.itemID = r, itemID
	return f.marked, f.err
}

// inboxCall is one request to the inbox routes.
type inboxCall struct{ caller, method, target, body string }

func serveInbox(inbox notification.InboxStore, store notification.HistoryStore, c inboxCall) *httptest.ResponseRecorder {
	return serveInboxAs(context.Background(), inbox, store, c)
}

// serveInboxAs is serveInbox on a request whose context is ctx: the access
// gate's permissions, when a test puts them there.
func serveInboxAs(ctx context.Context, inbox notification.InboxStore, store notification.HistoryStore, c inboxCall) *httptest.ResponseRecorder {
	caller, method, target, body := c.caller, c.method, c.target, c.body
	api := &HistoryAPI{Store: store, Inbox: inbox, UserEmail: func(*http.Request) string { return caller }}
	mux := http.NewServeMux()
	api.Register(mux)
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	mux.ServeHTTP(w, req)
	return w
}

func TestUnreadCount_IsTheCallersOwn(t *testing.T) {
	store := &fakeHistoryStore{total: 4}
	w := serveInbox(&fakeInbox{}, store, inboxCall{"Bob <BOB@example.com>", http.MethodGet, "/api/v1/portal/notifications/unread-count", ""})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var got UnreadCountResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if f := store.lastCount; got.Unread != 4 || f.Recipient != "bob@example.com" || !f.Unread || !f.Inbox {
		t.Errorf("got %+v for %+v", got, f)
	}
	if w := serveInbox(&fakeInbox{}, store, inboxCall{"", http.MethodGet, "/api/v1/portal/notifications/unread-count", ""}); w.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated = %d", w.Code)
	}
	store.countErr = errors.New("boom")
	if w := serveInbox(&fakeInbox{}, store, inboxCall{"b@x.io", http.MethodGet, "/api/v1/portal/notifications/unread-count", ""}); w.Code != http.StatusInternalServerError {
		t.Errorf("store error = %d", w.Code)
	}
}

// TestInbox_LeavesThreadsOutForAPersonaWithoutFeedback: the Inbox's list and
// its unread count leave out every thread kind for a caller whose portal
// areas read no thread, and leave nothing out for one whose areas do (#2907).
func TestInbox_LeavesThreadsOutForAPersonaWithoutFeedback(t *testing.T) {
	off := false
	without := persona.FullPortalAccess()
	without.Feedback = &off
	for _, tc := range []struct {
		name   string
		access persona.PortalAccess
		want   []string
	}{
		{"with Feedback", persona.FullPortalAccess(), nil},
		{"without Feedback", without, notification.ThreadKinds()},
	} {
		ctx := portalperm.WithAccess(context.Background(), tc.access)
		for _, target := range []string{"/api/v1/portal/notifications", "/api/v1/portal/notifications/unread-count"} {
			store := &fakeHistoryStore{}
			if w := serveInboxAs(ctx, &fakeInbox{}, store, inboxCall{"b@x.io", http.MethodGet, target, ""}); w.Code != http.StatusOK {
				t.Fatalf("%s %s: %d", tc.name, target, w.Code)
			}
			if got := store.lastCount.ExceptKinds; !slices.Equal(got, tc.want) {
				t.Errorf("%s %s: left out %v, want %v", tc.name, target, got, tc.want)
			}
		}
	}
}

func TestMarkRead(t *testing.T) {
	inbox := &fakeInbox{marked: 2}
	w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", `{"ids":[1,2]}`})
	if w.Code != http.StatusOK || inbox.recipient != "b@x.io" || len(inbox.ids) != 2 {
		t.Fatalf("status %d recipient %q ids %v", w.Code, inbox.recipient, inbox.ids)
	}
	var got MarkReadResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.Marked != 2 {
		t.Errorf("marked = %d", got.Marked)
	}
	// No body marks every row read.
	w = serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", ""})
	if w.Code != http.StatusOK || inbox.ids != nil {
		t.Errorf("mark all: %d %v", w.Code, inbox.ids)
	}
	for name, body := range map[string]string{"bad json": "{", "too many": `{"ids":[` + strings.Repeat("1,", maxMarkRead) + `1]}`} {
		if w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", body}); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", name, w.Code)
		}
	}
	if w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"", http.MethodPost, "/api/v1/portal/notifications/read", ""}); w.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated = %d", w.Code)
	}
	inbox.err = errors.New("boom")
	if w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", ""}); w.Code != http.StatusInternalServerError {
		t.Errorf("store error = %d", w.Code)
	}
}

// TestMarkRead_ByItem (#2906): opening an item marks the caller's own rows
// about it read; ids and an item together, or an item id past any the
// platform mints, are refused.
func TestMarkRead_ByItem(t *testing.T) {
	inbox := &fakeInbox{marked: 3}
	w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"Bob <BOB@x.io>", http.MethodPost, "/api/v1/portal/notifications/read", `{"item_id":"thr_1"}`})
	if w.Code != http.StatusOK || inbox.recipient != "bob@x.io" || inbox.itemID != "thr_1" || inbox.ids != nil {
		t.Fatalf("status %d recipient %q item %q ids %v", w.Code, inbox.recipient, inbox.itemID, inbox.ids)
	}
	var got MarkReadResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.Marked != 3 {
		t.Errorf("marked = %d", got.Marked)
	}
	for name, body := range map[string]string{
		"ids and item": `{"ids":[1],"item_id":"thr_1"}`,
		"long item":    `{"item_id":"` + strings.Repeat("x", maxItemIDLen+1) + `"}`,
	} {
		w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", body})
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", name, w.Code)
		}
	}
	inbox.err = errors.New("boom")
	if w := serveInbox(inbox, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodPost, "/api/v1/portal/notifications/read", `{"item_id":"thr_1"}`}); w.Code != http.StatusInternalServerError {
		t.Errorf("store error = %d", w.Code)
	}
}

func TestHistory_MarksUnreadRowsAndFilters(t *testing.T) {
	store := &fakeHistoryStore{rows: []notification.Notification{sentRow()}, total: 1}
	inbox := &fakeInbox{among: map[int64]bool{3: true}}
	w := serveInbox(inbox, store, inboxCall{"bob@example.com", http.MethodGet, "/api/v1/portal/notifications?unread=true", ""})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if !store.lastList.Unread {
		t.Error("unread=true filters the listing")
	}
	var got HistoryResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if len(got.Data) != 1 || !got.Data[0].Unread {
		t.Errorf("rows = %+v", got.Data)
	}
	inbox.err = errors.New("boom")
	w = serveInbox(inbox, store, inboxCall{"bob@example.com", http.MethodGet, "/api/v1/portal/notifications", ""})
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got.Data[0].Unread {
		t.Errorf("a failed read-state lookup still lists, as read: %d %+v", w.Code, got.Data)
	}
}

func TestInboxRoutesNeedAnInbox(t *testing.T) {
	w := serveInbox(nil, &fakeHistoryStore{}, inboxCall{"b@x.io", http.MethodGet, "/api/v1/portal/notifications/unread-count", ""})
	if w.Code != http.StatusNotFound {
		t.Errorf("with no inbox the route is not mounted: %d", w.Code)
	}
}
