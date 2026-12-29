package knowledge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deafProvider answers only when released, whatever its context says.
type deafProvider struct {
	name    string
	release chan struct{}
}

func (d *deafProvider) Name() string { return d.name }
func (*deafProvider) Scope() Scope   { return ScopeShared }
func (d *deafProvider) Search(context.Context, Query) ([]Hit, error) {
	<-d.release
	return nil, nil
}

// deafEmbedder never answers until released, whatever its context says, and
// says when it was asked.
type deafEmbedder struct {
	fakeEmbedder
	release chan struct{}
	asked   chan struct{}
}

func (d *deafEmbedder) Embed(context.Context, string) ([]float32, error) {
	select {
	case d.asked <- struct{}{}:
	default:
	}
	<-d.release
	return nil, errors.New("too late")
}

// A source that ignores its time limit is left behind and named (#3698).
func TestRouter_ASourceThatIgnoresItsLimitDoesNotHoldTheAnswer(t *testing.T) {
	deaf := &deafProvider{name: SourceEndpoints, release: make(chan struct{})}
	t.Cleanup(func() { close(deaf.release) })
	quick := &fakeProvider{name: SourceAssets, scope: ScopeShared, hits: []Hit{{Text: "orders", Source: SourceAssets, Ref: "a1", Score: 1}}}
	r := NewRouter(nil, nil, quick, deaf)
	r.SetProviderTimeout(30 * time.Millisecond)

	done := make(chan Result, 1)
	go func() {
		res, err := r.Search(context.Background(), Query{Intent: "orders"})
		assert.NoError(t, err)
		done <- res
	}()
	select {
	case res := <-done:
		assert.Len(t, flatHits(res), 1)
		assert.Equal(t, []string{SourceEndpoints}, res.Failed)
	case <-time.After(20 * time.Second):
		t.Fatal("the search waits for a source that ignores its limit")
	}
}

// A search by words asks the embedder nothing, and one that never answers does
// not hold up the full search either.
func TestRouter_WordsDoNotWaitForTheEmbedder(t *testing.T) {
	deaf := &deafEmbedder{release: make(chan struct{}), asked: make(chan struct{}, 1)}
	t.Cleanup(func() { close(deaf.release) })
	quick := &fakeProvider{name: SourceAssets, scope: ScopeShared, hits: []Hit{{Text: "orders", Source: SourceAssets, Ref: "a1", Score: 1}}}
	r := NewRouter(deaf, nil, quick)
	r.SetEmbedTimeout(30 * time.Millisecond)

	res, err := r.Search(context.Background(), Query{Intent: "orders", ByWords: true})
	require.NoError(t, err)
	assert.Equal(t, rankingLexical, res.Ranking)
	assert.Empty(t, res.RankingNote, "it was asked to compare words")
	assert.Len(t, flatHits(res), 1)
	assert.Empty(t, deaf.asked, "a search by words reached the embedder")

	res, err = r.Search(context.Background(), Query{Intent: "orders"})
	require.NoError(t, err)
	assert.Equal(t, rankingLexical, res.Ranking)
	assert.NotEmpty(t, res.RankingNote)
	assert.Len(t, deaf.asked, 1)
}

// A search whose asker is gone ends, though a source still works.
func TestRouter_ASearchGivenUpEnds(t *testing.T) {
	deaf := &deafProvider{name: SourceEndpoints, release: make(chan struct{})}
	t.Cleanup(func() { close(deaf.release) })
	r := NewRouter(nil, nil, deaf)
	r.SetProviderTimeout(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := r.Search(ctx, Query{Intent: "orders"})
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(20 * time.Second):
		t.Fatal("the search goes on for nobody")
	}
}

func TestRouter_TimeLimits(t *testing.T) {
	r := NewRouter(nil, nil)
	assert.Equal(t, 20*time.Second, r.timeLimit(Query{}), "the whole search has one limit")
	assert.Equal(t, 1600*time.Millisecond, r.timeLimit(Query{ByWords: true}))
	assert.Equal(t, wordsProviderTimeout, r.sourceTimeout(Query{ByWords: true}))
	r.SetProviderTimeout(100 * time.Millisecond)
	assert.Equal(t, 100*time.Millisecond, r.sourceTimeout(Query{ByWords: true}), "a shorter limit stays")
	r.SetProviderTimeout(-1)
	assert.Zero(t, r.timeLimit(Query{}), "an operator removed the limit")
	assert.Equal(t, wordsProviderTimeout, r.sourceTimeout(Query{ByWords: true}))
}

func TestWithin_APanicIsAnError(t *testing.T) {
	_, err := within(context.Background(), "provider x", func(context.Context) (int, error) { panic("boom") })
	require.ErrorContains(t, err, "panic in provider x: boom")
}

// oneConnection is a scope that allows a persona the connections it names.
type oneConnection map[string]string

func (o oneConnection) AllowConnection(persona, connection string) bool {
	return o[persona] == connection
}
func (oneConnection) ConnectionsForURN(string) []string { return nil }

// What belongs to connections is not named as missing to somebody who reaches
// none (#3699).
func TestRouter_FailedNamesNothingTheCallerReachesNoneOf(t *testing.T) {
	r := NewRouter(nil, nil,
		NewConnectionsProvider(listed{{Name: "warehouse", Bound: "warehouse"}}),
		&fakeProvider{name: SourceEndpoints, scope: ScopeShared, err: errors.New("down")},
		&fakeProvider{name: SourceCatalog, scope: ScopeShared, err: errors.New("down")},
		&fakeProvider{name: SourceAssets, scope: ScopeShared, err: errors.New("down")},
	)
	r.SetConnectionScope(oneConnection{"analyst": "warehouse"})
	res, err := r.Search(context.Background(), Query{Intent: "orders", Caller: Caller{Persona: "analyst"}})
	require.NoError(t, err)
	assert.Equal(t, []string{SourceEndpoints, SourceCatalog, SourceAssets}, res.Failed)
	res, err = r.Search(context.Background(), Query{Intent: "orders", Caller: Caller{Persona: "guest"}})
	require.NoError(t, err)
	assert.Equal(t, []string{SourceAssets}, res.Failed)
}

type listed []ConnectionInfo

func (l listed) Connections() []ConnectionInfo { return l }
