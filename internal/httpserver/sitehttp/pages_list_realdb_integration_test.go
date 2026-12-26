//go:build integration

package sitehttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitelist"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func (*pages) actor(u *portal.User) sitesvc.Actor {
	return sitesvc.Actor{Email: u.Email, Persona: u.Roles[0], Admin: u.Roles[0] == "admin"}
}

func (p *pages) publish(site string, files map[string]string) {
	p.t.Helper()
	in := []sitesvc.InputFile{}
	for path, body := range files {
		in = append(in, sitesvc.InputFile{Path: path, Body: []byte(body)})
	}
	_, err := p.rt.Service.Publish(p.t.Context(), p.actor(userOwner), sitesvc.PublishRequest{Site: site, Files: in})
	require.NoError(p.t, err)
}

// Everyone sees and counts only the sites they manage or can open some of, and
// of those only the environments they can open.
func TestSitesList_RealDB(t *testing.T) {
	p := newPages(t)
	p.publish("shop", map[string]string{"index.html": "<p>hi</p>"})
	list := func(u *portal.User, query string) sitelist.Page {
		return decodeBody[sitelist.Page](t, p.ok(u, http.MethodGet, base+"/list?"+query, nil))
	}
	got := list(userOwner, "")
	assert.Equal(t, 1, got.Total)
	assert.Equal(t, []sitelist.Note{{Kind: sitelist.NoteNotLive, Environment: envProd}}, got.Items[0].Status)
	assert.Equal(t, "", got.Items[0].Address, "no address for visitors yet")
	assert.True(t, got.Items[0].Own)
	assert.NotNil(t, got.Items[0].Requests)
	assert.True(t, list(userManager, "").Items[0].Manage)

	seen := list(userViewer, "")
	assert.Equal(t, 1, seen.Total)
	assert.False(t, seen.Items[0].Manage)
	assert.Equal(t, []sitelist.Environment{{Name: envProd, Status: site.StatusOnline}}, seen.Items[0].Environments)
	assert.Equal(t, sitelist.NoteNew, seen.Items[0].Status[0].Kind, "that dev has a release is not theirs to know")

	none := list(userStranger, "q=shop&f.owner=jane@example.com")
	assert.Zero(t, none.All)
	assert.Empty(t, none.Items)
	assert.Zero(t, none.Filters["owner"][0].Count, "a number beside a filter would tell of the site")
	assert.Equal(t, 1, list(userAdmin, "").All)
	assert.Len(t, list(userOwner, "group=project").Groups, 1)
	p.refused(userOwner, http.StatusBadRequest, http.MethodGet, base+"/list?sort=secret", nil)

	// The one rule: what the list says of a person is what the site's own
	// check says.
	for _, u := range []*portal.User{userOwner, userManager, userViewer, userStranger, userAdmin} {
		st, err := p.rt.Service.Find(t.Context(), "shop")
		assert.NoError(t, err)
		open, err := p.rt.Service.OpenableEnvironments(t.Context(), p.actor(u), st)
		assert.NoError(t, err)
		n := 0
		if l := list(u, ""); len(l.Items) > 0 {
			n = len(l.Items[0].Environments)
		}
		assert.Len(t, open, n, u.Email)
	}
}
