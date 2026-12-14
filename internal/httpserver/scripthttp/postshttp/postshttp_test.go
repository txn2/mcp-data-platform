package postshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type fakePosts struct {
	posts []notification.RunPost
	err   error
	asked string
}

func (f *fakePosts) RunPosts(_ context.Context, runID string) ([]notification.RunPost, error) {
	f.asked = runID
	return f.posts, f.err
}

func serve(h *Handler) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	h.Register(mux, func(next http.Handler) http.Handler { return next })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet,
		"/api/v1/portal/scripts/s1/runs/r1/posts", http.NoBody))
	return w
}

func readable(_ http.ResponseWriter, _ *http.Request) (*script.Run, bool) {
	return &script.Run{ID: "r1"}, true
}

func TestList_EachPostWithWhatBecameOfIt(t *testing.T) {
	sent := time.Date(2026, 10, 10, 9, 0, 5, 0, time.UTC)
	posts := &fakePosts{posts: []notification.RunPost{
		{Channel: "ops-alerts", Title: "Feed stale", Deliveries: 1, Sent: 1, LastSentAt: &sent},
		{Channel: "ops-email", Title: "Weekly", Deliveries: 3, Sent: 1, ReplyTo: "web@example.com", ReplyToFrom: "channel", ReplyToRefused: "held a line break"},
		{Channel: "hook", Title: "Event", Deliveries: 1, Failed: 1, LastError: "upstream answered HTTP 410 Gone"},
	}}
	w := serve(New(Deps{Run: readable, Posts: posts}))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var got postsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if posts.asked != "r1" {
		t.Errorf("read posts for %q", posts.asked)
	}
	want := []string{"sent", "queued", "failed"}
	for i, p := range got.Posts {
		if p.Status != want[i] {
			t.Errorf("post %d (%s) status = %q, want %q", i, p.Channel, p.Status, want[i])
		}
	}
	if got.Posts[0].SentAt == nil || got.Posts[2].LastError == "" {
		t.Errorf("posts = %+v", got.Posts)
	}
	if p := got.Posts[1]; p.ReplyTo != "web@example.com" || p.ReplyToFrom != "channel" || p.ReplyToRefused != "held a line break" {
		t.Errorf("an email post's Reply-To read as %q from %q refused %q (#2903)", p.ReplyTo, p.ReplyToFrom, p.ReplyToRefused)
	}
}

func withAccess(access string) notification.Payload {
	return notification.Payload{People: &notification.PeopleMessage{Access: access}}
}

// A message to people lists each person with their email and access, and who
// it did not reach (#3044).
func TestList_AMessageListsItsPeople(t *testing.T) {
	posts := &fakePosts{posts: []notification.RunPost{{
		Title: "Weekly", Deliveries: 4, Sent: 1, Failed: 1, OptedOut: 1, AssetID: "a1", AssetVersion: 12,
		Recipients: []notification.Notification{
			{Recipient: "a@example.com", Status: notification.StatusSent, Digest: true, Payload: withAccess("held")},
			{Recipient: "b@example.com", Status: notification.StatusPending, Digest: true, Payload: withAccess("given")},
			{Recipient: "c@example.com", Status: notification.StatusInbox},
			{Recipient: "d@example.com", Status: notification.StatusFailed, LastError: "refused"},
			{Recipient: "e@example.com", Status: notification.StatusPending},
		},
		NotSent: []notification.PersonNotSent{{Person: "lee@example.com", Reason: "they cannot open the asset"}},
	}}}
	w := serve(New(Deps{Run: readable, Posts: posts}))
	var got postsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	p := got.Posts[0]
	want := []Recipient{
		{Person: "a@example.com", Email: "sent", Access: "held"},
		{Person: "b@example.com", Email: "daily", Access: "given"},
		{Person: "c@example.com", Email: "off"},
		{Person: "d@example.com", Email: "failed", Error: "refused"},
		{Person: "e@example.com", Email: "queued"},
	}
	if !slices.Equal(p.Recipients, want) {
		t.Errorf("recipients = %+v\nwant %+v", p.Recipients, want)
	}
	if len(p.NotSent) != 1 || p.NotSent[0].Person != "lee@example.com" || p.AssetID != "a1" || p.AssetVersion != 12 || p.Channel != "" {
		t.Errorf("post = %+v", p)
	}
}

func TestList_NoPostsIsAnEmptyList(t *testing.T) {
	w := serve(New(Deps{Run: readable, Posts: &fakePosts{posts: []notification.RunPost{}}}))
	if w.Body.String() != "{\"posts\":[]}\n" {
		t.Errorf("body = %q", w.Body.String())
	}
}

func TestList_RefusalsAndFailures(t *testing.T) {
	refused := func(w http.ResponseWriter, _ *http.Request) (*script.Run, bool) {
		w.WriteHeader(http.StatusNotFound)
		return nil, false
	}
	if w := serve(New(Deps{Run: refused, Posts: &fakePosts{}})); w.Code != http.StatusNotFound {
		t.Errorf("a run the caller cannot read: %d", w.Code)
	}
	if w := serve(New(Deps{Run: readable, Posts: &fakePosts{err: errors.New("db down")}})); w.Code != http.StatusInternalServerError {
		t.Errorf("a store failure: %d", w.Code)
	}
}

func TestForPortal_MountsNothingWithoutItsDependencies(t *testing.T) {
	if ForPortal(nil, scripthttp.Deps{}, &fakePosts{}) != nil {
		t.Error("built with no run store")
	}
	var h *Handler
	mux := http.NewServeMux()
	h.Register(mux, func(next http.Handler) http.Handler { return next })
}
