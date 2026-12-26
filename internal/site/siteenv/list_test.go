package siteenv_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// A list of sites names no site, environment or domain that its reader cannot
// open.
func TestSites(t *testing.T) {
	ctx := t.Context()
	w := sitetest.New()
	w.Store.DomainList = []site.Domain{
		{Hostname: "www.example.com", SiteID: sitetest.ShopID, Environment: "prod"},
		{Hostname: "next.example.com", SiteID: sitetest.ShopID, Environment: sitetest.Stage},
		{Hostname: "other.example.com", SiteID: "site_other", Environment: "prod"},
	}
	list := func(who sitesvc.Actor) []siteenv.Listed {
		got, err := w.Ops.Sites(ctx, who)
		require.NoError(t, err)
		return got
	}
	hosts := func(l siteenv.Listed) []string {
		out := make([]string, 0, len(l.Domains))
		for _, d := range l.Domains {
			out = append(out, d.Hostname)
		}
		return out
	}
	mine := list(sitetest.Jane)
	require.Len(t, mine, 1)
	assert.Len(t, mine[0].Site.Environments, 3)
	assert.Equal(t, []string{"www.example.com", "next.example.com"}, hosts(mine[0]))
	theirs := list(sitetest.Vi)
	require.Len(t, theirs, 1)
	assert.Equal(t, []string{"prod"}, theirs[0].Site.Order())
	assert.Equal(t, []string{"www.example.com"}, hosts(theirs[0]))
	assert.False(t, theirs[0].Perms.Manage)
	assert.Empty(t, list(sitetest.Joe))

	w.Store.Err = errors.New("connection lost")
	_, err := w.Ops.Sites(ctx, sitetest.Jane)
	require.ErrorIs(t, err, w.Store.Err, "an empty list would say that there are no sites")
}

func TestDomainsOfNone(t *testing.T) {
	assert.Equal(t, []site.Domain{}, siteenv.DomainsOf(&site.Site{}, nil))
}
