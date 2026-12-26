package sitefacts

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

func TestOf(t *testing.T) {
	w := sitetest.New()
	ctx := t.Context()
	s := &Service{Sites: w.Service, Store: w.Store, Internal: func(context.Context) (int, error) { return 7, nil }}
	require.Equal(t, 1, w.Publish(ctx, "One", map[string]string{"index.html": "1", "a.txt": "a"}))
	_, err := w.Ops.Promote(ctx, sitetest.Jane, sitesvc.PromoteRequest{Site: sitetest.Shop, To: sitetest.Stage})
	require.NoError(t, err)
	require.Equal(t, 2, w.Publish(ctx, "Two", map[string]string{"index.html": "2", "b.txt": "b"}))
	w.Store.TeamList = []teamgrant.Grant{{ProjectID: "p", Level: site.LevelView, Environments: []string{"prod"}}}
	w.Store.GrantList = append(w.Store.GrantList, site.Grant{Persona: "supplier", Level: site.LevelView, Environments: []string{"dev"}}, site.Grant{Email: sitetest.Jane.Email, Level: site.LevelManage})

	every := func(string) bool { return true }
	f, err := s.Of(ctx, w.Site(), true, every)
	require.NoError(t, err)
	require.Len(t, f.Environments, 3)
	dev, stage, prod := f.Environments[0], f.Environments[1], f.Environments[2]
	assert.Nil(t, dev.Behind)
	assert.Equal(t, "Two", dev.Release.Note)
	assert.Equal(t, Openers{People: 2, Personas: 1}, *dev.Openers)
	assert.Equal(t, 1, stage.Behind.Releases)
	assert.Equal(t, 3, *stage.Behind.Files, "one changed, one added, one deleted")
	assert.Nil(t, prod.Release)
	assert.Nil(t, prod.Behind.Files, "nothing to compare with")
	assert.Equal(t, Openers{People: 3, Teams: 1}, *prod.Openers)
	assert.Equal(t, 7, *f.InternalPeople)
	assert.Equal(t, 2, f.Releases)

	seen, err := s.Of(ctx, w.Site(), false, func(env string) bool { return env == site.EnvProd })
	require.NoError(t, err)
	require.Len(t, seen.Environments, 1)
	assert.Nil(t, seen.Environments[0].Behind)
	assert.Nil(t, seen.Environments[0].Openers)
	assert.Empty(t, seen.Environments[0].ChangedBy)
	assert.Nil(t, seen.InternalPeople)

	s.Internal = func(context.Context) (int, error) { return 0, errors.New("down") }
	_, err = s.Of(ctx, w.Site(), true, every)
	assert.Error(t, err)
}

func TestVersionsFollowTheSettingsAlone(t *testing.T) {
	st := sitetest.New().Site()
	env, own := st.Environments[0].Version(), st.Version()
	st.Environments[0].Release = 4
	assert.Equal(t, env, st.Environments[0].Version())
	st.Environments[0].InternalView = true
	assert.NotEqual(t, env, st.Environments[0].Version())
	assert.Equal(t, own, st.Version())
	st.Description = "Where to buy"
	assert.NotEqual(t, own, st.Version())
}
