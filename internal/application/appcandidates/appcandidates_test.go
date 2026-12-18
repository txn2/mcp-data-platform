package appcandidates

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

var (
	jane  = application.Actor{Email: "jane@example.com"}
	admin = application.Actor{Email: "admin@example.com", Admin: true}
	errDB = errors.New("db down")
)

type lister struct {
	scriptFilter  script.ListFilter
	assetFilter   portaldomain.AssetFilter
	fail          error
	failSources   error
	sourcesCalled bool
}

func (l *lister) ListScripts(_ context.Context, f script.ListFilter) ([]script.Script, error) {
	l.scriptFilter = f
	return []script.Script{{ID: "s1", Name: "revenue-close", OwnerEmail: jane.Email}}, l.fail
}

func (l *lister) ListAssets(_ context.Context, f portaldomain.AssetFilter) ([]portaldomain.Asset, int, error) {
	l.assetFilter = f
	gone := time.Now()
	return []portaldomain.Asset{{ID: "a1", Name: "revenue", OwnerEmail: jane.Email}, {ID: "a2", Name: "old", DeletedAt: &gone}}, 2, nil
}

func (l *lister) ListSources(context.Context, string, int) ([]string, error) {
	l.sourcesCalled = true
	return []string{"stripe-events", "github-hooks"}, l.failSources
}

type sites []application.SiteEnvironment

func (s sites) SiteEnvironments(context.Context) ([]application.SiteEnvironment, error) {
	return s, nil
}

func apps(list ...application.Application) func(context.Context) ([]application.Application, error) {
	return func(context.Context) ([]application.Application, error) { return list, nil }
}

func ids(c *Candidates) []string {
	out := make([]string, 0, len(c.Candidates))
	for _, x := range c.Candidates {
		out = append(out, x.Kind+":"+x.ID)
	}
	return out
}

// A person lists their own scripts, assets and site environments; a part of
// another application is marked with it, one of this application is left
// out, and kind narrows the list but not the counts (#2527, #2613).
func TestFind(t *testing.T) {
	ctx := context.Background()
	l := &lister{}
	moved := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := Finder{
		Lister: l,
		Sites:  sites{{Site: "web", Environment: "dev", Owner: "JANE@example.com", UpdatedAt: moved}, {Site: "other", Environment: "prod", Owner: "joe@example.com"}},
		Apps: apps(
			application.Application{ID: "app_shop", Name: "shop", Parts: []application.Part{{Kind: application.KindAsset, ID: "a1"}}},
			application.Application{ID: "app_billing", Name: "billing", Parts: []application.Part{{Kind: application.KindScript, ID: "s1"}}},
		),
	}
	got, err := f.Find(ctx, jane, "app_shop", "", "")
	require.NoError(t, err)
	assert.Equal(t, []string{"script:s1", "site:web/dev"}, ids(got))
	assert.Equal(t, &AppRef{ID: "app_billing", Name: "billing"}, got.Candidates[0].Application)
	assert.Equal(t, &moved, got.Candidates[1].UpdatedAt)
	assert.Equal(t, jane.Email, l.scriptFilter.OwnerEmail)
	assert.Equal(t, []string{jane.Email}, l.assetFilter.Owners)
	assert.False(t, l.sourcesCalled, "a person is offered no webhook source")

	got, err = f.Find(ctx, admin, "app_shop", "", application.KindSource)
	require.NoError(t, err)
	assert.Equal(t, []string{"source:github-hooks", "source:stripe-events"}, ids(got))
	assert.Equal(t, map[string]int{"script": 1, "source": 2, "site": 2}, got.Counts)

	l.failSources = errDB
	_, err = f.Find(ctx, admin, "app_shop", "", "")
	require.ErrorIs(t, err, errDB)
	l.failSources, l.fail = nil, errDB
	_, err = f.Find(ctx, admin, "app_shop", "", "")
	require.ErrorIs(t, err, errDB)

	none, err := Finder{}.Find(ctx, admin, "app_shop", "", "")
	require.NoError(t, err)
	assert.NotNil(t, none.Candidates, "an empty list is [], never null")
	_, err = Finder{Lister: &lister{}, Apps: func(context.Context) ([]application.Application, error) { return nil, errDB }}.Find(ctx, admin, "x", "", "")
	require.ErrorIs(t, err, errDB)
}

// The site environments listed stop at MaxCandidates.
func TestFind_SitesBounded(t *testing.T) {
	many := make(sites, 0, MaxCandidates+5)
	for i := range MaxCandidates + 5 {
		many = append(many, application.SiteEnvironment{Site: "big", Environment: fmt.Sprintf("e%03d", i), Owner: jane.Email})
	}
	got, err := Finder{Lister: &lister{}, Sites: many, Apps: apps()}.Find(context.Background(), jane, "app", "big/", application.KindSite)
	require.NoError(t, err)
	assert.Len(t, got.Candidates, MaxCandidates)
}
