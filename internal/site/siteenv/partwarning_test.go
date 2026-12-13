package siteenv

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

func cmsEditor() *site.Site {
	part := &site.EnvironmentApplication{ID: "app_1", Name: "my-cms"}
	return &site.Site{Name: "my-cms-editor", Environments: []site.Environment{
		{Name: site.EnvDev, Application: part}, {Name: "stage"}, {Name: site.EnvProd, Application: part},
	}}
}

func warnings(st *site.Site) map[string]string {
	out := map[string]string{}
	for _, e := range st.Environments {
		if e.Warning != "" {
			out[e.Name] = e.Warning
		}
	}
	return out
}

// An environment of an application's part site that the application lacks is
// warned on, naming both, until the application has it (#3023).
func TestAPartSiteEnvironmentTheApplicationLacksIsWarnedOn(t *testing.T) {
	ctx := context.Background()
	app := &application.Application{Name: "my-cms", Environments: []application.Environment{{Name: site.EnvDev}, {Name: site.EnvProd}}}
	svc := New(&sitesvc.Service{Apps: fakeApps{"my-cms": app}})

	st := cmsEditor()
	svc.MarkUnmatched(ctx, st)
	got := warnings(st)
	assert.Len(t, got, 1)
	assert.Contains(t, got["stage"], "application my-cms has no environment named stage")
	assert.Contains(t, got["stage"], "/endpoints/ answer 404")

	app.Environments = append(app.Environments, application.Environment{Name: "stage"})
	st = cmsEditor()
	svc.MarkUnmatched(ctx, st)
	assert.Empty(t, warnings(st), "adding stage to the application clears it")
}

// A site that is no application's part, a site no one can read the
// application of, and a service with no applications warn on nothing.
func TestNoWarningWithoutAnApplicationToCompare(t *testing.T) {
	ctx := context.Background()
	plain := &site.Site{Name: "marketing", Environments: []site.Environment{{Name: site.EnvDev}, {Name: "stage"}, {Name: site.EnvProd}}}
	New(&sitesvc.Service{Apps: fakeApps{}}).MarkUnmatched(ctx, plain)
	assert.Empty(t, warnings(plain), "a site that is no part never shows the warning")

	st := cmsEditor()
	New(&sitesvc.Service{Apps: fakeApps{}}).MarkUnmatched(ctx, st)
	assert.Empty(t, warnings(st), "an application that cannot be read is advice not given, never a failed read")

	New(&sitesvc.Service{}).MarkUnmatched(ctx, st)
	Ops{}.MarkUnmatched(ctx, st)
	New(&sitesvc.Service{Apps: fakeApps{}}).MarkUnmatched(ctx, nil)
	assert.Empty(t, warnings(st))
}

// An environment that is a part of another application is compared with that
// one's environments.
func TestEachPartIsComparedWithItsOwnApplication(t *testing.T) {
	ctx := context.Background()
	st := cmsEditor()
	st.Environments[1].Application = &site.EnvironmentApplication{Name: "other"}
	svc := New(&sitesvc.Service{Apps: fakeApps{
		"my-cms": {Name: "my-cms", Environments: []application.Environment{{Name: site.EnvDev}, {Name: site.EnvProd}}},
		"other":  {Name: "other", Environments: []application.Environment{{Name: "stage"}}},
	}})
	svc.MarkUnmatched(ctx, st)
	assert.Empty(t, warnings(st))
}
