package sitebranch_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func TestRedirectAndSimilar(t *testing.T) {
	w := sitetest.New()
	ctx := t.Context()
	s := &sitebranch.Service{Sites: w.Service}
	require.Equal(t, 1, w.Publish(ctx, "", map[string]string{"index.html": "1", "opening-hours.html": "2", "_redirects": "/a /b 301\n/c /d 301\n"}))
	similar, err := s.Similar(ctx, w.Site(), site.EnvDev)
	require.NoError(t, err)
	assert.Equal(t, "/opening-hours", similar("/Opening_Hours.php"))
	assert.Empty(t, similar("/contact.php"))
	_, err = s.Similar(ctx, w.Site(), "none")
	assert.ErrorIs(t, err, site.ErrNoEnvironment)

	pub, err := s.Redirect(ctx, sitetest.Mo, sitetest.Shop, 1, []sitebranch.PageRedirect{{Page: "/a", To: "/opening-hours"}, {Page: "/x.php", To: "/"}})
	require.NoError(t, err)
	assert.Equal(t, "Added 2 redirects", pub.Release.Note)
	rel, err := w.Store.Release(ctx, sitetest.ShopID, 2)
	require.NoError(t, err)
	require.Len(t, rel.Redirects, 3, "the new rule for /a is in place of the old one")
	assert.Equal(t, "/opening-hours", rel.Redirects[0].To)
	_, err = s.Redirect(ctx, sitetest.Vi, sitetest.Shop, 2, nil)
	assert.ErrorIs(t, err, site.ErrNotAllowed)
	_, err = s.Redirect(ctx, sitetest.Mo, sitetest.Shop, 9, []sitebranch.PageRedirect{{Page: "/y", To: "/"}})
	assert.ErrorIs(t, err, site.ErrNoRelease)
}
