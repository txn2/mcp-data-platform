package siteenv

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// behindIn is what MarkBehind says of prod of a site on release 3 whose
// application runs from in dev and to in prod.
func behindIn(from, to int, lag application.EnvLag, err error) (here, promoted string) {
	part := &site.EnvironmentApplication{ID: "app_1", Name: "shop"}
	st := &site.Site{ID: "s1", Name: "web", Environments: []site.Environment{
		{Name: site.EnvDev, Release: 4, Application: part}, {Name: site.EnvProd, Release: 3, Application: part},
	}}
	app := &application.Application{ID: "app_1", Name: "shop", Environments: []application.Environment{{Name: site.EnvDev, Release: from}, {Name: site.EnvProd, Release: to}}}
	svc := &sitesvc.Service{Apps: fakeApps{"shop": app}, Lag: func(context.Context, application.EnvPlaces) (application.EnvLag, error) { return lag, err }}
	New(svc).MarkBehind(context.Background(), st)
	return st.Environments[1].Warning, st.Environments[1].PromoteWarning
}

func TestMarkBehind_SaysWhatBothRunAndWhatIsNotApplied(t *testing.T) {
	here, promoted := behindIn(2, 0, application.EnvLag{From: 2, Then: 2, Missing: []int{1, 2, 3}}, nil)
	assert.Equal(t, "Application shop has no release in prod, so its endpoints answer 404 there. dev runs release 2. Migrations 1 to 3 are not applied in prod. Promote the application to prod as well.", here)
	assert.Equal(t, here, promoted)

	here, promoted = behindIn(6, 5, application.EnvLag{From: 6, To: 5, Then: 6, Missing: []int{7}}, nil)
	assert.Equal(t, "Application shop runs release 5 in prod and release 6 in dev. Migration 7 is not applied in prod. Promote the application to prod as well.", here)
	assert.Equal(t, here, promoted)

	_, promoted = behindIn(6, 7, application.EnvLag{From: 6, To: 3, Then: 7}, nil)
	assert.Contains(t, promoted, "runs release 7 (release 3 restored) in prod and release 6 in dev", "a rollback runs what it restored")
}

// A release of the application made after the site was promoted is work in
// progress: a promote now is warned about, what is there is not.
func TestMarkBehind_ANewerReleaseSinceIsOnlyForThePromote(t *testing.T) {
	here, promoted := behindIn(6, 5, application.EnvLag{From: 6, To: 5, Then: 5}, nil)
	assert.Empty(t, here)
	assert.NotEmpty(t, promoted)
}

func TestMarkBehind_SaysNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to int
		lag      application.EnvLag
		err      error
	}{
		"the same release":                 {from: 5, to: 5, lag: application.EnvLag{From: 5, To: 1, Then: 5}},
		"nothing released before it":       {from: 0, to: 0, lag: application.EnvLag{From: 1}},
		"prod is ahead":                    {from: 5, to: 6, lag: application.EnvLag{From: 5, To: 6, Then: 6}},
		"the comparison could not be read": {from: 6, to: 5, lag: application.EnvLag{From: 6, To: 5, Then: 6}, err: errors.New("db down")},
	} {
		t.Run(name, func(t *testing.T) {
			here, promoted := behindIn(tc.from, tc.to, tc.lag, tc.err)
			assert.Empty(t, here)
			assert.Empty(t, promoted)
		})
	}
	ctx := context.Background()
	plain := &site.Site{Environments: []site.Environment{{Name: site.EnvDev, Release: 1}, {Name: site.EnvProd}}}
	lag := func(context.Context, application.EnvPlaces) (application.EnvLag, error) {
		return application.EnvLag{From: 2}, nil
	}
	New(&sitesvc.Service{Apps: fakeApps{}, Lag: lag}).MarkBehind(ctx, plain)
	assert.Empty(t, plain.Environments[1].PromoteWarning, "a part of no application")
	st := cmsEditor()
	New(&sitesvc.Service{Apps: fakeApps{}, Lag: lag}).MarkBehind(ctx, st)
	New(&sitesvc.Service{Apps: fakeApps{}}).MarkBehind(ctx, st)
	Ops{}.MarkBehind(ctx, st)
	New(&sitesvc.Service{Apps: fakeApps{}, Lag: lag}).MarkBehind(ctx, nil)
	assert.Empty(t, warnings(st), "an application that cannot be read is advice not given")
}

func TestRanges(t *testing.T) {
	assert.Equal(t, "4", ranges([]int{4}))
	assert.Equal(t, "4, 5", ranges([]int{4, 5}))
	assert.Equal(t, "1, 3 to 5, 9", ranges([]int{1, 3, 4, 5, 9}))
}
