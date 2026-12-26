//go:build integration

package sitehttp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func TestTrafficPage_RealDB(t *testing.T) {
	p := newPages(t)
	ctx := t.Context()
	p.publish("shop", map[string]string{"index.html": "<p>1</p>"})
	st, err := p.rt.Service.Find(ctx, "shop")
	require.NoError(t, err)
	_, err = p.db.ExecContext(ctx, `UPDATE sites SET created_at = NOW() - INTERVAL '40 days' WHERE id = $1`, st.ID)
	require.NoError(t, err)
	hour := time.Now().UTC().Truncate(time.Hour)
	counts := func(good, bad, refused int64) sitetraffic.Counts {
		c := sitetraffic.Counts{Refused: refused}
		c.Classes[0], c.Classes[3] = good, bad+refused
		c.Buckets[2] = good + bad + refused
		return c
	}
	row := func(env string, ago int, c sitetraffic.Counts) sitetraffic.Row {
		return sitetraffic.Row{Grain: sitetraffic.GrainHour, Bucket: hour.Add(-time.Duration(ago) * time.Hour), Key: sitetraffic.Key{Kind: sitetraffic.KindSite, Subject: st.ID, Environment: env}, Counts: c}
	}
	_, err = p.rt.TrafficStore.Add(ctx, []sitetraffic.Row{
		row(site.EnvDev, 0, counts(5, 60, 1)), row(site.EnvDev, 1, counts(20, 40, 0)), row(site.EnvDev, 3, counts(100, 0, 0)),
		row(envProd, 2, counts(40, 0, 0)), row(envProd, 26, counts(80, 0, 0)), row(site.EnvDev, 30, counts(10, 0, 0)),
	}, nil)
	require.NoError(t, err)
	get := func(u *portal.User, query string) sitetraffic.Figures {
		return decodeBody[sitetraffic.Figures](t, p.ok(u, http.MethodGet, shop+"/traffic/figures?"+query, nil))
	}
	f := get(userOwner, "")
	assert.EqualValues(t, 266, f.Total.Requests)
	require.NotNil(t, f.Before, f.NotCompared)
	assert.EqualValues(t, 90, f.Before.Requests)
	assert.Len(t, f.Steps, 24)
	assert.Zero(t, f.Unmeasured, "nothing is judged before the first hour was marked")
	require.NotNil(t, f.Failing)
	assert.Equal(t, site.EnvDev, f.Failing.Environment)
	assert.Equal(t, hour.Add(-time.Hour), f.Failing.Since)
	assert.EqualValues(t, 100, f.Failing.Failed, "those turned away did not fail")

	// Someone prod is shared with reads and counts prod alone.
	seen := get(userViewer, "")
	assert.EqualValues(t, 40, seen.Total.Requests)
	assert.Len(t, seen.Environments, 1)
	assert.Nil(t, seen.Failing)
	assert.EqualValues(t, 80, seen.Before.Requests)
	p.refused(userViewer, http.StatusNotFound, http.MethodGet, shop+"/traffic/figures?environment=dev", nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/traffic/figures", nil)

	// A replica ran 5 hours ago and now: the hours between were not measured,
	// except those with requests.
	flush := &sitetraffic.Flusher{Tally: sitetraffic.NewTally(), Store: p.rt.TrafficStore, Instance: "a", Beat: p.rt.TrafficStore.Beat}
	for _, ago := range []int{5, 0} {
		flush.Now = func() time.Time { return hour.Add(-time.Duration(ago) * time.Hour) }
		require.NoError(t, flush.Flush(ctx))
	}
	f = get(userOwner, "range=24h")
	assert.Equal(t, 1, f.Unmeasured, "4 hours ago")
	assert.Nil(t, f.Before)
	assert.Equal(t, sitetraffic.NotMeasured, f.NotCompared)

	week := get(userOwner, "range=7d&tz=America/Los_Angeles")
	assert.Len(t, week.Steps, 7)
	assert.EqualValues(t, 356, week.Total.Requests)
	assert.Len(t, get(userOwner, "range=1h").Steps, 12)
	today, tomorrow := hour.Format(time.DateOnly), hour.AddDate(0, 0, 1).Format(time.DateOnly)
	assert.EqualValues(t, 3600, get(userOwner, "from="+today+"&to="+tomorrow).StepSeconds)
	refused := func(query string) string {
		return p.refused(userOwner, http.StatusBadRequest, http.MethodGet, shop+"/traffic/figures?"+query, nil)
	}
	assert.Equal(t, "The last day is before the first. Swap them, or choose a later one.", refused("from="+tomorrow+"&to="+today))
	assert.Contains(t, refused("from=2020-01-01&to="+today), "The numbers go back 90 days")
	assert.NotEmpty(t, refused("range=2y"))
	assert.NotEmpty(t, refused("tz=Nowhere/Else"))
	assert.Equal(t, sitetraffic.TooNew, get(userOwner, "range=30d").NotCompared)
}
