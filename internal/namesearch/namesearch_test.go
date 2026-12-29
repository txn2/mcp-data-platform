package namesearch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

const (
	member  = "ann@example.com"
	visitor = "sam@example.com"
)

func harbor() Thing {
	return Thing{
		ID: "prj_1", Name: "Harbor Street", Description: "Replace the public site and add booking.", Also: []string{"HRB", "www.harborstreet.example"},
		Within: []string{"nightly-sync"}, Status: "active", PortalURL: "https://p.example/portal/projects/prj_1", Record: "record",
	}
}

// quiet is a source that answers nothing, so a search has one that worked.
type quiet struct{}

func (quiet) Name() string           { return knowledge.SourceAssets }
func (quiet) Scope() knowledge.Scope { return knowledge.ScopeShared }
func (quiet) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return nil, nil
}

// opened is a provider whose things only member opens.
func opened(things ...Thing) *Provider {
	return New(Source{
		Name: Projects, Kind: "project",
		List: func(_ context.Context, c knowledge.Caller) ([]Thing, error) {
			if c.Email != member {
				return nil, nil
			}
			return things, nil
		},
	})
}

func TestProvider_WhatFindsAThing(t *testing.T) {
	p := opened(harbor(), Thing{ID: "prj_2", Name: "Annual report", Description: "Numbers for the board."})
	for query, want := range map[string]string{
		"Harbor Street": knowledge.MatchName, "street": knowledge.MatchName, "Harb": knowledge.MatchName, "stre harb": knowledge.MatchName, "HRB": knowledge.MatchName,
		"harborstreet.example": knowledge.MatchName, "booking": knowledge.MatchText, "nightly-sync": knowledge.MatchText, "harbor booking": knowledge.MatchText,
		"what is the budget of the Harbor Street project": knowledge.MatchText,
	} {
		r := knowledge.NewRouter(nil, nil, p)
		res, err := r.Search(context.Background(), knowledge.Query{Intent: query, Caller: knowledge.Caller{Email: member}})
		require.NoError(t, err)
		var hits []knowledge.Hit
		for _, g := range res.Groups {
			hits = append(hits, g.Hits...)
		}
		if assert.Len(t, hits, 1, query) {
			assert.Equal(t, "prj_1", hits[0].Ref, query)
			assert.Equal(t, want, hits[0].Match, query)
			assert.Equal(t, "mcp:project:prj_1", hits[0].Reference)
			assert.Equal(t, "https://p.example/portal/projects/prj_1", hits[0].PortalURL)
		}
	}
	for _, query := range []string{"arbor", "HRB-42", "harbor budget", "sync tonight"} {
		hits, err := p.Search(context.Background(), knowledge.Query{Intent: query, Caller: knowledge.Caller{Email: member}})
		require.NoError(t, err)
		assert.Empty(t, hits, query)
	}
}

func TestProvider_TheBestNameComesFirst(t *testing.T) {
	old, now := time.Unix(1, 0), time.Unix(2, 0)
	p := opened(
		Thing{ID: "text", Name: "Plans", Description: "For the harbor."}, Thing{ID: "older", Name: "Harbor east", UpdatedAt: old},
		Thing{ID: "newer", Name: "Harbor west", UpdatedAt: now}, Thing{ID: "exact", Name: "Harbor"},
		Thing{ID: "archived", Name: "Harbor", Unlisted: true},
	)
	ids := func(limit int) (out []string) {
		hits, err := p.Search(context.Background(), knowledge.Query{Intent: "harbor", Limit: limit, Caller: knowledge.Caller{Email: member}})
		require.NoError(t, err)
		for _, h := range hits {
			out = append(out, h.Ref)
		}
		return out
	}
	assert.Equal(t, []string{"exact", "newer", "older", "text"}, ids(0))
	assert.Equal(t, []string{"exact", "newer"}, ids(2))
}

// Somebody who cannot open a thing gets no result, no count and no hint of it.
func TestProvider_NothingOfWhatTheCallerCannotOpen(t *testing.T) {
	p := opened(harbor())
	res, err := knowledge.NewRouter(nil, nil, p).Search(context.Background(), knowledge.Query{Intent: "Harbor Street", Caller: knowledge.Caller{Email: visitor}})
	require.NoError(t, err)
	assert.Empty(t, res.Groups)
	assert.Empty(t, res.Coverage)

	_, owned, err := p.Fetch(context.Background(), "mcp:project:prj_1", knowledge.Caller{Email: visitor})
	assert.True(t, owned)
	require.ErrorIs(t, err, knowledge.ErrNotFound)
	_, _, unknown := p.Fetch(context.Background(), "mcp:project:prj_none", knowledge.Caller{Email: visitor})
	assert.Equal(t, unknown, err, "what is hidden reads as what does not exist")
}

// A caller who does not use the kind is not told that it did not answer.
func TestProvider_AKindTheCallerDoesNotUse(t *testing.T) {
	asked := 0
	p := New(Source{
		Name: Sites, Kind: "site", Admits: func(c knowledge.Caller) bool { return c.Email == member },
		List: func(context.Context, knowledge.Caller) ([]Thing, error) { asked++; return nil, errors.New("down") },
	})
	r := knowledge.NewRouter(nil, nil, p, quiet{})
	res, err := r.Search(context.Background(), knowledge.Query{Intent: "shop", Caller: knowledge.Caller{Email: visitor}})
	require.NoError(t, err)
	assert.Empty(t, res.Failed)
	_, err = r.Fetch(context.Background(), "mcp:site:shop", knowledge.Caller{Email: visitor})
	require.ErrorIs(t, err, knowledge.ErrNotFound)
	assert.Zero(t, asked)

	res, err = r.Search(context.Background(), knowledge.Query{Intent: "shop", Caller: knowledge.Caller{Email: member}})
	require.NoError(t, err)
	assert.Equal(t, []string{Sites}, res.Failed)
}

func TestProvider_Fetch(t *testing.T) {
	from := Source{
		Name: Projects, Kind: "project",
		List: func(context.Context, knowledge.Caller) ([]Thing, error) {
			gone := harbor()
			gone.Unlisted = true
			return []Thing{gone}, nil
		},
		Holds: func(_ context.Context, _ knowledge.Caller, id string) ([]knowledge.DocumentRef, error) {
			return []knowledge.DocumentRef{{Reference: "mcp:asset:" + id, Type: "asset"}}, nil
		},
	}
	p := New(from)
	doc, owned, err := p.Fetch(context.Background(), "mcp:project:prj_1", knowledge.Caller{Email: member})
	require.NoError(t, err)
	assert.True(t, owned)
	assert.Equal(t, "Harbor Street", doc.Title, "an archived one is read by its reference")
	assert.Equal(t, "record", doc.Content)
	assert.Equal(t, "https://p.example/portal/projects/prj_1", doc.PortalURL)
	assert.Equal(t, []knowledge.DocumentRef{{Reference: "mcp:asset:prj_1", Type: "asset"}}, doc.References)

	for _, ref := range []string{"mcp:asset:prj_1", "mcp:project:prj_1/dev", "prj_1"} {
		_, owned, err = p.Fetch(context.Background(), ref, knowledge.Caller{Email: member})
		require.NoError(t, err)
		assert.False(t, owned, ref)
	}
	from.Holds = func(context.Context, knowledge.Caller, string) ([]knowledge.DocumentRef, error) {
		return nil, errors.New("down")
	}
	_, _, err = New(from).Fetch(context.Background(), "mcp:project:prj_1", knowledge.Caller{Email: member})
	require.ErrorContains(t, err, "down")
	from.List = func(context.Context, knowledge.Caller) ([]Thing, error) { return nil, errors.New("gone") }
	_, _, err = New(from).Fetch(context.Background(), "mcp:project:prj_1", knowledge.Caller{Email: member})
	require.ErrorContains(t, err, "gone")
}
