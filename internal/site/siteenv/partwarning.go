package siteenv

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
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

// Mark says on a site what does not fit between it and the application it is a
// part of: MarkUnmatched to anyone, MarkBehind to whoever manages the site.
func (o Ops) Mark(ctx context.Context, actor sitesvc.Actor, st *site.Site) {
	o.MarkUnmatched(ctx, st)
	if st != nil && o.Service != nil && o.MayEdit(ctx, actor, st) == nil {
		o.MarkBehind(ctx, st)
	}
}

// MarkBehind says of each environment of a site that is a part of an
// application where the application is behind (#3707): in Warning when the site's
// release there came from an environment that ran a newer release of the
// application, and in PromoteWarning when a release promoted there now would.
// Both name releases of the application, so they are for whoever manages the
// site. The site's own part moves by itself, so nothing else says it.
func (o Ops) MarkBehind(ctx context.Context, st *site.Site) {
	if st == nil || o.Service == nil || o.Apps == nil || o.Lag == nil {
		return
	}
	siteApp := partOf(st)
	if siteApp == "" {
		return
	}
	apps := map[string]*application.Application{}
	for i := range st.Environments {
		e := &st.Environments[i]
		name := siteApp
		if e.Application != nil {
			name = e.Application.Name
		}
		app, read := apps[name]
		if !read {
			app = o.application(ctx, name)
			apps[name] = app
		}
		here, promoted := o.behind(ctx, app, st, e)
		if e.Warning == "" {
			e.Warning = here
		}
		e.PromoteWarning = promoted
	}
}

// promoteWarning is what a promote into the environment named is told of the
// application, "" for nothing.
func (o Ops) promoteWarning(ctx context.Context, st *site.Site, environment string) string {
	one := *st
	one.Environments = append([]site.Environment(nil), st.Environments...)
	o.MarkBehind(ctx, &one)
	if e := one.Environment(environment); e != nil {
		return e.PromoteWarning
	}
	return ""
}

// application is the one named, nil when it cannot be read: a warning is
// advice, so what it is shown on does not fail with it.
func (o Ops) application(ctx context.Context, name string) *application.Application {
	a, err := o.Apps.GetByName(ctx, name)
	if err != nil {
		slog.WarnContext(ctx, "sites: reading the application a site is a part of failed",
			"application", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return a
}

// behind is the warning on e as it is, and the one for a promote into it.
func (o Ops) behind(ctx context.Context, app *application.Application, st *site.Site, e *site.Environment) (here, promoted string) {
	prev := st.Previous(e.Name)
	if app == nil || prev == nil {
		return "", ""
	}
	from, to := pair(app, prev.Name, e.Name)
	if from == nil {
		return "", ""
	}
	lag, err := o.Lag(ctx, application.EnvPlaces{
		ApplicationID: app.ID, SiteID: st.ID, From: from.Name, To: to.Name, FromRelease: from.Release, ToRelease: to.Release,
	})
	if err != nil {
		slog.WarnContext(ctx, "sites: comparing what an application runs failed",
			"application", logsan.SanitizeForLog(app.Name), "error", logsan.SanitizeForLog(err.Error()))
		return "", ""
	}
	if lag.To >= lag.From {
		return "", ""
	}
	promoted = saysBehind(app.Name, from, to, lag)
	// A newer release of the application that was made after the site's release
	// was put here is work in progress, not something the site here needs.
	if e.Release != 0 && (to.Release == 0 || lag.To < min(lag.From, lag.Then)) {
		here = promoted
	}
	return here, promoted
}

// pair is an application's environments of two names, nil when it lacks one, the
// first runs nothing, or both run the same release.
func pair(app *application.Application, before, after string) (from, to *application.Environment) {
	from, _, okFrom := app.EnvironmentNamed(before)
	to, _, okTo := app.EnvironmentNamed(after)
	if !okFrom || !okTo || from.Release == 0 || from.Release == to.Release {
		return nil, nil
	}
	return from, to
}

// saysBehind names what both environments run and what the later one lacks.
func saysBehind(app string, from, to *application.Environment, lag application.EnvLag) string {
	var b strings.Builder
	if to.Release == 0 {
		fmt.Fprintf(&b, "Application %s has no release in %s, so its endpoints answer 404 there. %s runs %s.", app, to.Name, from.Name, runs(from.Release, lag.From))
	} else {
		fmt.Fprintf(&b, "Application %s runs %s in %s and %s in %s.", app, runs(to.Release, lag.To), to.Name, runs(from.Release, lag.From), from.Name)
	}
	switch n := len(lag.Missing); {
	case n == 1:
		fmt.Fprintf(&b, " Migration %d is not applied in %s.", lag.Missing[0], to.Name)
	case n > 1:
		fmt.Fprintf(&b, " Migrations %s are not applied in %s.", ranges(lag.Missing), to.Name)
	}
	fmt.Fprintf(&b, " Promote the application to %s as well.", to.Name)
	return b.String()
}

// runs is a release and, for one a rollback made, the one it restored.
func runs(release, holds int) string {
	if release == holds {
		return fmt.Sprintf("release %d", release)
	}
	return fmt.Sprintf("release %d (release %d restored)", release, holds)
}

// ranges is versions, in order, as "2, 4 to 9".
func ranges(versions []int) string {
	var out []string
	for i := 0; i < len(versions); {
		j := i
		for j+1 < len(versions) && versions[j+1] == versions[j]+1 {
			j++
		}
		switch j - i {
		case 0:
			out = append(out, fmt.Sprint(versions[i]))
		case 1:
			out = append(out, fmt.Sprint(versions[i]), fmt.Sprint(versions[j]))
		default:
			out = append(out, fmt.Sprintf("%d to %d", versions[i], versions[j]))
		}
		i = j + 1
	}
	return strings.Join(out, ", ")
}
