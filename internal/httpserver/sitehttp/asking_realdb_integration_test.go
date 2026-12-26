//go:build integration

package sitehttp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Who asks on the page of a site that is closed to them is the same person,
// with the same limit, as in the portal, and its owner is told once.
func TestAskingForASiteOnItsOwnPage_RealDB(t *testing.T) {
	db := testdb.New(t)
	told := []string{}
	deps := accessreq.Deps{
		Store: accessreq.NewStore(db),
		Resolve: func(_ context.Context, kind, id string) (accessreq.Target, error) {
			if kind != accessreq.TargetSite || id != "st_1" {
				return accessreq.Target{}, site.ErrNotFound
			}
			return accessreq.Target{Name: "shop", OwnerEmail: "jane@example.com"}, nil
		},
		NotifyOwner: func(_ context.Context, req *accessreq.Request, name string, _ []string) {
			told = append(told, req.RequesterEmail+" "+name+" "+req.Environment+" "+req.Message)
		},
	}
	layer := &Layer{access: &sitegw.Access{}}
	layer.AskThrough(deps, false)
	assert.Nil(t, layer.access.Asks, "nothing offers to ask where nobody answers")
	layer.AskThrough(deps, true)
	asks, vi := layer.access.Asks, epform.Viewer{UserID: "vi", Email: "vi@example.com"}

	before, err := asks.Before(t.Context(), "st_1", "vi")
	require.NoError(t, err)
	assert.Nil(t, before.Since)
	require.NoError(t, asks.Ask(t.Context(), "st_1", "prod", vi, "For the catalog"))
	require.NoError(t, asks.Ask(t.Context(), "st_1", "prod", vi, "Again"))
	assert.Equal(t, []string{"vi@example.com shop prod For the catalog"}, told)
	before, err = asks.Before(t.Context(), "st_1", "vi")
	require.NoError(t, err)
	assert.NotNil(t, before.Since, "the page says since when they wait")
	assert.False(t, before.TooOften)
	other, err := asks.Before(t.Context(), "st_1", "joe")
	require.NoError(t, err)
	assert.Nil(t, other.Since, "of somebody else it says nothing")

	for range accessreq.MaxPerDay - 1 {
		_, err = db.ExecContext(t.Context(), `UPDATE access_requests SET status = 'declined'`)
		require.NoError(t, err)
		require.NoError(t, asks.Ask(t.Context(), "st_1", "prod", vi, ""))
	}
	_, err = db.ExecContext(t.Context(), `UPDATE access_requests SET status = 'declined'`)
	require.NoError(t, err)
	before, err = asks.Before(t.Context(), "st_1", "vi")
	require.NoError(t, err)
	assert.True(t, before.TooOften)
	assert.Nil(t, before.Since)
	require.Error(t, asks.Ask(t.Context(), "st_1", "prod", vi, ""))
	require.Error(t, asks.Ask(t.Context(), "st_2", "prod", vi, ""), "a site that is not there")

	require.NoError(t, db.Close())
	_, err = asks.Before(t.Context(), "st_1", "vi")
	require.Error(t, err)
}
