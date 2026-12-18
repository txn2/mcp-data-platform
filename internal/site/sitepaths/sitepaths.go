// Package sitepaths answers what a request for each of a list of paths gets
// from a site environment (#3150): a page, another file, a redirect with its
// status and target, or not found, decided by the routing the environment
// serves, with no page fetched and no body returned. The routing itself is the
// gateway's (sitegw.Gateway.Router); this package reads the list, checks who
// may ask, and counts the answers.
package sitepaths

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestatus"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// The answers a check gives each path.
const (
	// Page is a page of the environment: a file served as text/html.
	Page = "page"
	// File is any other file it serves, from the release or a mount.
	File = "file"
	// Redirect is a redirect, with its status and target.
	Redirect = "redirect"
	// NotFound is the not-found answer.
	NotFound = "not_found"
	// Endpoint is a route the environment answers beside its files: its
	// application's endpoints, its viewer and its bot check.
	Endpoint = "endpoint"
	// Offline is every path of an environment set offline.
	Offline = "offline"
	// Unreadable is a mounted file that could not be read just now.
	Unreadable = "unreadable"
	// Invalid is a line that is no path.
	Invalid = "invalid"
)

// MaxPaths is how many paths one check takes.
const MaxPaths = 5000

// workers is how many paths are decided at once: a path under a mount reads
// the store.
const workers = 8

// Answer is what a request for one path gets.
type Answer struct {
	Path        string `json:"path" example:"/old/pricing.html"`
	Result      string `json:"result" example:"redirect"`
	Status      int    `json:"status,omitempty" example:"301"`
	Target      string `json:"target,omitempty" example:"/pricing/"`
	ContentType string `json:"content_type,omitempty" example:"text/html; charset=utf-8"`
	// From is where a served file comes from: release, rewrite or media; a
	// not found from the release is its not-found page.
	From string `json:"from,omitempty" example:"release"`
}

// Check is what a check of an environment's paths answers: the count of each
// result and every path that is not served as a page.
type Check struct {
	Environment string         `json:"environment" example:"prod"`
	Release     int            `json:"release" example:"42"`
	Checked     int            `json:"checked" example:"2184"`
	Counts      map[string]int `json:"counts"`
	// NotPages is each path whose answer is anything but a page, in the order
	// given.
	NotPages []Answer `json:"not_pages"`
	// Note says what an environment's status does to every path.
	Note string `json:"note,omitempty"`
}

// Checker checks paths for whoever can see the environment.
type Checker struct {
	Sites *sitesvc.Service
	// Router is the gateway's, set where the gateway is built; nil where the
	// deployment serves no sites.
	Router Router
}

// errNoRouter is a deployment that serves no sites.
var errNoRouter = &sitesvc.RefusedError{Msg: "this deployment serves no sites, so there is nothing to check paths against"}

// Check answers what a request for each path would get from env (dev when
// "") of the site ref names, for an actor who can see it. Lines are split on
// newlines and trimmed; blank lines and # lines are skipped.
func (c *Checker) Check(ctx context.Context, actor sitesvc.Actor, ref, env string, lines []string) (*Check, error) {
	if c == nil || c.Router == nil {
		return nil, errNoRouter
	}
	paths := Lines(lines)
	switch {
	case len(paths) == 0:
		return nil, &sitesvc.RefusedError{Msg: "paths is empty: give at least one path, such as /about/"}
	case len(paths) > MaxPaths:
		return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("the list has %d paths; one check takes up to %d", len(paths), MaxPaths)}
	}
	env = envOrDev(env)
	route, manages, err := c.route(ctx, actor, ref, env)
	if err != nil {
		return nil, err
	}
	resolve, err := c.Router(ctx, route)
	if err != nil {
		return nil, fmt.Errorf("reading %s's release: %w", env, err)
	}
	answers, err := Answers(ctx, route, resolve, paths, manages)
	if err != nil {
		return nil, err
	}
	return summarize(env, route, answers), nil
}

func envOrDev(env string) string {
	if env == "" {
		return site.EnvDev
	}
	return env
}

// route is the environment's route, for an actor who can see it, and whether
// they manage the site.
func (c *Checker) route(ctx context.Context, actor sitesvc.Actor, ref, env string) (*site.Route, bool, error) {
	st, err := c.Sites.Find(ctx, ref)
	if err != nil {
		return nil, false, err //nolint:wrapcheck // the service's own refusal is what the caller reads
	}
	tree, err := c.Sites.Sees(ctx, actor, st, env)
	if err != nil {
		return nil, false, fmt.Errorf("reading who the environment opens for: %w", err)
	}
	if tree == "" {
		return nil, false, site.ErrNotFound
	}
	if st.Environment(env) == nil {
		return nil, false, site.ErrNoEnvironment
	}
	route, err := c.Sites.Store.RouteEnv(ctx, st.Name, env)
	if err != nil {
		return nil, false, fmt.Errorf("reading the environment: %w", err)
	}
	if route.Release == nil {
		return nil, false, &sitesvc.RefusedError{Msg: env + " serves nothing yet, so every path is not found; publish first"}
	}
	return route, tree == site.TreeSource, nil
}

// Lines is the paths lines hold, trimmed, with blank lines and # lines
// skipped; an entry may hold several lines.
func Lines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		for p := range strings.SplitSeq(strings.ReplaceAll(l, "\r\n", "\n"), "\n") {
			if p = strings.TrimSpace(p); p != "" && !strings.HasPrefix(p, "#") {
				out = append(out, p)
			}
		}
	}
	return out
}

// Answers is each path's answer from resolve, in the order given, the
// environment's status first as a request meets it. manages is whether the
// asker manages the site, who alone is served a source map the release keeps
// private.
func Answers(ctx context.Context, route *site.Route, resolve Resolve, paths []string, manages bool) ([]Answer, error) {
	out := make([]Answer, len(paths))
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(workers)
	for i, raw := range paths {
		group.Go(func() error {
			out[i] = decide(gctx, route, resolve, raw, manages)
			return gctx.Err()
		})
	}
	if err := group.Wait(); err != nil {
		return nil, fmt.Errorf("checking paths: %w", err)
	}
	return out, nil
}

// decide is what one path gets: the environment's status first, as a request
// meets it, then the routing.
func decide(ctx context.Context, route *site.Route, resolve Resolve, raw string, manages bool) Answer {
	reqPath, ok := requestPath(raw)
	if !ok {
		return Answer{Path: raw, Result: Invalid}
	}
	if a, ok := statusAnswer(route, raw, reqPath); ok {
		return a
	}
	p := path.Clean(reqPath)
	hidden := route.Release.PrivateMaps && strings.HasSuffix(p, ".map") && !manages
	s, err := resolve(ctx, p, strings.HasSuffix(reqPath, "/"), hidden)
	if err != nil {
		return Answer{Path: raw, Result: Unreadable, Status: http.StatusServiceUnavailable}
	}
	return answerOf(raw, s)
}

// requestPath is the path a line names: a path, or a URL whose path is taken.
func requestPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" && u.Host == "" {
		return "", false
	}
	if u.Path == "" {
		return "/", true
	}
	if !strings.HasPrefix(u.Path, "/") {
		return "", false
	}
	return u.Path, true
}

// statusAnswer is what an offline or redirecting environment answers in place
// of its release.
func statusAnswer(route *site.Route, raw, reqPath string) (Answer, bool) {
	switch route.Status.Status {
	case site.StatusOffline:
		return Answer{Path: raw, Result: Offline, Status: http.StatusServiceUnavailable}, true
	case site.StatusRedirect:
		target, err := url.Parse(route.Status.RedirectTo)
		if err != nil || target.Scheme != "https" || target.Host == "" {
			return Answer{Path: raw, Result: Offline, Status: http.StatusServiceUnavailable}, true
		}
		return Answer{
			Path: raw, Result: Redirect, Status: http.StatusFound,
			Target: sitestatus.RedirectLocation(target, route.Status.KeepPath, reqPath, ""),
		}, true
	}
	return Answer{}, false
}

// answerOf is what the routing served, as the check reports it.
func answerOf(raw string, s Served) Answer {
	a := Answer{Path: raw, Status: s.Status, ContentType: s.ContentType, From: s.From}
	switch {
	case s.Endpoint:
		return Answer{Path: raw, Result: Endpoint}
	case s.Redirect:
		a.Result, a.Target, a.ContentType, a.From = Redirect, s.Target, "", ""
	case s.Status == http.StatusNotFound:
		a.Result, a.ContentType = NotFound, ""
	case strings.HasPrefix(s.ContentType, "text/html"):
		a.Result = Page
	default:
		a.Result = File
	}
	return a
}

// summarize is the answers as counts and the paths that are not pages.
func summarize(env string, route *site.Route, answers []Answer) *Check {
	out := &Check{Environment: env, Release: route.Release.Number, Checked: len(answers), Counts: map[string]int{}, NotPages: []Answer{}}
	for _, a := range answers {
		out.Counts[a.Result]++
		if a.Result != Page {
			out.NotPages = append(out.NotPages, a)
		}
	}
	switch route.Status.Status {
	case site.StatusOffline:
		out.Note = env + " is offline: every path answers 503 until it is set online."
	case site.StatusRedirect:
		out.Note = env + " redirects every request; set it online to serve its release."
	}
	return out
}

// ErrNoRelease is a route with nothing published yet.
var ErrNoRelease = errors.New("this environment has no release yet")
