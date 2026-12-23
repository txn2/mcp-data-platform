package siteportalwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// A deployment with no platform, or no sites, binds nothing and does not
// fail (#3093).
func TestBindExports_NothingToBind(_ *testing.T) {
	BindExports(nil, nil)
	BindExports(&platform.Platform{}, nil)
}

// someSites opens the sites whose name is in opens.
type someSites struct {
	opens   map[string]bool
	who     sitesvc.Actor
	findErr error
	openErr error
}

func (s *someSites) Find(_ context.Context, id string) (*site.Site, error) {
	if id == "gone" {
		return nil, site.ErrNotFound
	}
	return &site.Site{ID: id, Name: "name-of-" + id}, s.findErr
}

func (s *someSites) OpenableEnvironments(_ context.Context, who sitesvc.Actor, st *site.Site) ([]site.Environment, error) {
	s.who = who
	if s.opens[st.ID] {
		return []site.Environment{{Name: "dev"}}, s.openErr
	}
	return nil, s.openErr
}

// A file's details name the sites that make a page of it to people who can
// open them, and tell anyone else only that there is one (#3253).
func TestOnSites(t *testing.T) {
	assert.Nil(t, OnSites(nil))
	assert.Nil(t, OnSites(&platform.Platform{}))

	claims := &resource.Claims{Email: "a@example.com", Personas: []string{"analyst", "ops"}, EmailUnverified: true}
	post := &resource.Resource{Scope: resource.ScopeGlobal, Path: "news/live/posts", Filename: "a.json"}
	for name, tt := range map[string]struct {
		res    resource.Resource
		ids    []string
		opens  map[string]bool
		want   []string
		others bool
	}{
		"two, one of which they open": {res: *post, ids: []string{"s1", "s2"}, opens: map[string]bool{"s1": true}, want: []string{"name-of-s1"}, others: true},
		"none they open":              {res: *post, ids: []string{"s2"}, others: true},
		"none":                        {res: *post},
		"deleted since":               {res: *post, ids: []string{"gone"}},
		"a file that is no record":    {res: resource.Resource{Path: "news/posts", Filename: "a.png"}, ids: []string{"s1"}},
		"a file at the top":           {res: resource.Resource{Path: "posts", Filename: "a.json"}, ids: []string{"s1"}},
	} {
		t.Run(name, func(t *testing.T) {
			sites := &someSites{opens: tt.opens}
			got, others, err := sitesShowing(sites, func(_ context.Context, m site.Mount) ([]string, error) {
				assert.Equal(t, site.Mount{Scope: "global", Folder: "news/live"}, m)
				return tt.ids, nil
			})(t.Context(), claims, &tt.res)
			require.NoError(t, err)
			assert.Equal(t, tt.others, others)
			assert.Equal(t, tt.want, got)
			if tt.others {
				assert.True(t, sites.who.EmailUnverified)
				assert.Contains(t, sites.who.Persona, "ops")
			}
		})
	}

	down := errors.New("down")
	for _, sites := range []*someSites{{findErr: down}, {openErr: down}} {
		_, _, err := sitesShowing(sites, func(context.Context, site.Mount) ([]string, error) { return []string{"s1"}, nil })(t.Context(), claims, post)
		require.ErrorIs(t, err, down)
	}
	_, _, err := sitesShowing(&someSites{}, func(context.Context, site.Mount) ([]string, error) { return nil, down })(t.Context(), claims, post)
	require.ErrorIs(t, err, down)
}
