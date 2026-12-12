package siteenv

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// MarkUnmatched warns on each environment of a site that is a part of an
// application when the application has no environment of the environment's
// name (#3023). A site environment calls the application environment of its
// own name for its /endpoints/, so one the application lacks answers 404 on
// every call until the application has it, and nothing else says so before
// someone opens the page. A site that is no application's part is left as it
// is. The application is read as it is now, so adding the environment to it
// clears the warning on the next read.
func (o Ops) MarkUnmatched(ctx context.Context, st *site.Site) {
	if st == nil || o.Service == nil || o.Apps == nil {
		return
	}
	siteApp := partOf(st)
	if siteApp == "" {
		return
	}
	names := map[string]map[string]bool{}
	for i := range st.Environments {
		e := &st.Environments[i]
		app := siteApp
		if e.Application != nil {
			app = e.Application.Name
		}
		has, ok := names[app]
		if !ok {
			has = o.environmentsOf(ctx, app)
			names[app] = has
		}
		if has != nil && !has[e.Name] {
			e.Warning = unmatched(app, e.Name)
		}
	}
}

// partOf is the application one of a site's environments is a part of, "" for
// a site that is none's.
func partOf(st *site.Site) string {
	for _, e := range st.Environments {
		if e.Application != nil && e.Application.Name != "" {
			return e.Application.Name
		}
	}
	return ""
}

// environmentsOf is the names of an application's environments, nil when it
// cannot be read: a warning is advice, and a failed read of it must not fail
// the read of the site it is shown on.
func (o Ops) environmentsOf(ctx context.Context, app string) map[string]bool {
	a, err := o.Apps.GetByName(ctx, app)
	if err != nil {
		slog.WarnContext(ctx, "sites: reading the application a site is a part of failed",
			"application", logsan.SanitizeForLog(app), "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	out := make(map[string]bool, len(a.Environments))
	for _, e := range a.Environments {
		out[e.Name] = true
	}
	return out
}

// unmatched is the warning on a site environment its application lacks.
func unmatched(app, env string) string {
	return fmt.Sprintf("application %s has no environment named %s, so this environment's /endpoints/ answer 404 until %s has one: add it to the application, or remove %s from the site",
		app, env, app, env)
}
