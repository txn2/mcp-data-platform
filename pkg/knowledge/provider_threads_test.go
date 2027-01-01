package knowledge

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

type fakeThreadSearcher struct {
	gotEmail, gotIntent string
	gotLimit            int
	threads             []threads.Thread
	err                 error
}

func (f *fakeThreadSearcher) SearchThreads(_ context.Context, email, intent string, limit int) ([]threads.Thread, error) {
	f.gotEmail, f.gotIntent, f.gotLimit = email, intent, limit
	return f.threads, f.err
}

func TestThreadsProvider_Metadata(t *testing.T) {
	p := NewThreadsProvider(&fakeThreadSearcher{})
	if p.Name() != SourceFeedback {
		t.Errorf("Name = %q, want %q", p.Name(), SourceFeedback)
	}
	if p.Scope() != ScopePerUser {
		t.Errorf("Scope = %v, want per-user", p.Scope())
	}
}

func TestThreadsProvider_FailsClosedWithoutEmail(t *testing.T) {
	s := &fakeThreadSearcher{threads: []threads.Thread{{ID: "thr_1"}}}
	hits, err := NewThreadsProvider(s).Search(context.Background(), Query{Intent: "x", Caller: Caller{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hits) != 0 {
		t.Errorf("expected no hits for anonymous caller, got %d", len(hits))
	}
	if s.gotEmail != "" {
		t.Errorf("store must not be queried for an anonymous caller: %+v", s)
	}
}

func TestThreadsProvider_NoIntentYieldsNothing(t *testing.T) {
	s := &fakeThreadSearcher{}
	hits, err := NewThreadsProvider(s).Search(context.Background(), Query{Caller: Caller{Email: "a@example.com"}})
	if err != nil || len(hits) != 0 {
		t.Errorf("expected no hits/err for empty intent, got %d hits, err %v", len(hits), err)
	}
	if s.gotIntent != "" {
		t.Error("store should not be queried with empty intent")
	}
}

func TestThreadsProvider_ScopesAndMaps(t *testing.T) {
	s := &fakeThreadSearcher{threads: []threads.Thread{
		{ID: "thr_1", Title: "amount is gross", Kind: "correction", TargetType: "asset", Status: "open", AuthorEmail: "a@example.com"},
		{ID: "thr_2", Kind: "question", TargetType: "prompt", Status: "resolved", AuthorEmail: "a@example.com"},
	}}
	hits, err := NewThreadsProvider(s).Search(context.Background(), Query{
		Intent: "amount",
		Caller: Caller{Email: "a@example.com"},
		Limit:  5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.gotEmail != "a@example.com" || s.gotIntent != "amount" || s.gotLimit != 5 {
		t.Errorf("query not forwarded scoped to caller: %+v", s)
	}
	if len(hits) != 2 {
		t.Fatalf("len = %d, want 2", len(hits))
	}
	if hits[0].Source != SourceFeedback || hits[0].Ref != "thr_1" ||
		hits[0].CapturedBy != "a@example.com" || hits[0].Status != "open" {
		t.Errorf("unexpected hit[0]: %+v", hits[0])
	}
	if hits[0].Text != "amount is gross\nfeedback on asset" {
		t.Errorf("hit[0] text = %q", hits[0].Text)
	}
	// An untitled thread falls back to "<kind> feedback".
	if hits[1].Text != "question feedback\nfeedback on prompt" {
		t.Errorf("hit[1] text = %q", hits[1].Text)
	}
	if hits[0].Score <= hits[1].Score {
		t.Errorf("expected descending score, got %v then %v", hits[0].Score, hits[1].Score)
	}
}

func TestThreadsProvider_SearchError(t *testing.T) {
	s := &fakeThreadSearcher{err: errors.New("db down")}
	_, err := NewThreadsProvider(s).Search(context.Background(), Query{Intent: "x", Caller: Caller{Email: "a@example.com"}})
	if err == nil {
		t.Fatal("expected error to propagate")
	}
}

// The feedback source answers the topics of projects beside the caller's own
// feedback, the best of both first, as many as were asked for (#3597).
func TestThreadsProvider_Topics(t *testing.T) {
	own := &fakeThreadSearcher{threads: []threads.Thread{{ID: "thr_1"}, {ID: "thr_2"}}}
	provider := NewThreadsProvider(own)
	var asked Query
	var down error
	r := &Router{providers: []Provider{provider}}
	r.AddTopics(func(_ context.Context, q Query) ([]Hit, error) {
		asked = q
		return []Hit{{Ref: "topic_1", Score: 1}, {Ref: "topic_2", Score: 0.1}}, down
	})
	r.AddTopics(func(context.Context, Query) ([]Hit, error) { return []Hit{{Ref: "message_1", Score: 0.05}}, nil })
	(*Router)(nil).AddTopics(nil)
	refs := func(limit int) (out []string) {
		hits, err := provider.Search(context.Background(), Query{Intent: "slate", Caller: Caller{Email: "a@example.com"}, Limit: limit})
		require.NoError(t, err)
		for _, h := range hits {
			out = append(out, h.Ref)
		}
		return out
	}
	assert.Equal(t, []string{"thr_1", "topic_1", "thr_2", "topic_2", "message_1"}, refs(10))
	assert.Equal(t, []string{"thr_1", "topic_1"}, refs(2))
	assert.Equal(t, "a@example.com", asked.Caller.Email)
	down = errors.New("the database stopped")
	_, err := provider.Search(context.Background(), Query{Intent: "slate", Caller: Caller{Email: "a@example.com"}})
	require.ErrorIs(t, err, down)
	asked = Query{}
	_, err = provider.Search(context.Background(), Query{Intent: "slate"})
	require.NoError(t, err)
	assert.Empty(t, asked.Intent, "nobody asks, and nothing is read")
}
