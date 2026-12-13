// Package sitecapture draws a page of a site environment as a picture (#2949),
// for the person or agent asking to look at it.
//
// The page is drawn in the renderer a tile is drawn in, cut off from the
// network, and as the person asking: what it shows them is what the
// environment's own address shows them. Its application endpoints run with
// every write refused (scriptsession.WithNoWrites), since the page's scripts
// call them without the person having pressed anything. Someone the
// environment does not open for is told the site does not exist.
package sitecapture

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// The sizes a page is drawn at.
const (
	SizePhone   = "phone"
	SizeDesktop = "desktop"
)

const (
	desktopWidth, desktopHeight = 1280, 800
	phoneWidth, phoneHeight     = 390, 844

	// maxHeight is how far down a full page is captured, in CSS pixels.
	maxHeight = 5000
	// maxPath bounds the path asked for.
	maxPath     = 2048
	drawTimeout = 45 * time.Second
)

// noRenderer is the refusal of a deployment whose renderer does not answer.
const noRenderer = "Pages cannot be captured: this deployment has no renderer running."

// Request is a page to capture.
type Request struct {
	Site string
	// Environment is the environment, dev when empty.
	Environment string
	// Path is the page's path, query and fragment, "/" when empty.
	Path string
	// Size is SizePhone or SizeDesktop, desktop when empty.
	Size     string
	FullPage bool
	// Look is how the page is drawn beyond its screen (#3029).
	Look Look
}

// Result is a captured page.
type Result struct {
	Site        string `json:"site" example:"city-news"`
	Environment string `json:"environment" example:"dev"`
	Path        string `json:"path" example:"/blog/launch/"`
	Size        string `json:"size" example:"phone"`
	// Width and Height are the picture's, in pixels.
	Width  int `json:"width" example:"390"`
	Height int `json:"height" example:"844"`
	// PageWidth and PageHeight are the whole page's.
	PageWidth  int `json:"page_width" example:"612"`
	PageHeight int `json:"page_height" example:"2160"`
	// WiderThanScreen is true for a page that runs off the side of the screen.
	WiderThanScreen bool `json:"wider_than_screen"`
	// CutOff is true for a full page longer than is captured.
	CutOff bool `json:"cut_off,omitempty"`
	// Status is what the page answered.
	Status int `json:"status" example:"200"`
	// NotFound is true when the site has no page at the path, and the picture
	// is of its Not found page.
	NotFound bool `json:"not_found"`
	// Failed is each file the page asked for and did not get.
	Failed []headless.FailedFile `json:"failed"`
	// Notes says the above in words.
	Notes []string `json:"notes"`

	Image       []byte `json:"-"`
	ContentType string `json:"-"`
}

// siteReader is the part of the site service a capture reads.
type siteReader interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	Sees(ctx context.Context, actor sitesvc.Actor, st *site.Site, env string) (string, error)
	Opens(ctx context.Context, actor sitesvc.Actor, st *site.Site, env string) (bool, error)
}

// routeReader reads what an environment serves.
type routeReader interface {
	RouteEnv(ctx context.Context, siteName, env string) (*site.Route, error)
}

// drawer draws a page: headless.Renderer.
type drawer interface {
	Shot(ctx context.Context, p headless.Page) (*headless.Shot, error)
}

// Pages builds the page drawn: tilepage.Release.Capture.
type Pages func(ctx context.Context, route *site.Route, viewer *epform.Viewer, v tilepage.View) headless.Page

// Service captures pages. Its renderer is bound once the HTTP server is
// assembled; until then, and on a deployment with none, every capture is
// refused saying so.
type Service struct {
	sites  siteReader
	routes routeReader
	// gate is how often one person captures and the replica's turn, shared
	// with every other capture surface.
	gate *capturegate.Gate

	mu     sync.Mutex
	drawer drawer
	pages  Pages
}

// New returns a service with no renderer.
func New(sites siteReader, routes routeReader) *Service {
	return &Service{sites: sites, routes: routes, gate: capturegate.Shared()}
}

// Screen is the viewport a size is drawn at, and the size's name; false for
// a size there is none of. A site page and a portal asset are drawn at the
// same sizes.
func Screen(size string) (v tilepage.View, name string, ok bool) {
	switch size {
	case "", SizeDesktop:
		return tilepage.View{Width: desktopWidth, Height: desktopHeight}, SizeDesktop, true
	case SizePhone:
		return tilepage.View{Width: phoneWidth, Height: phoneHeight, Phone: true}, SizePhone, true
	}
	return v, "", false
}

// Who is who a capture is counted against: the caller's subject, else their
// address.
func Who(ctx context.Context, email string) string {
	if pc := middleware.GetPlatformContext(ctx); pc != nil && pc.UserID != "" {
		return pc.UserID
	}
	return email
}

// Gated waits for the replica's turn after counting the capture against who,
// and answers each refusal as one the caller reads.
func Gated(ctx context.Context, gate *capturegate.Gate, who string) (func(), error) {
	var r *capturegate.RefusalError
	if err := gate.Allow(who); errors.As(err, &r) {
		return nil, refused("%s", r.Msg)
	}
	done, err := gate.Take(ctx)
	if errors.As(err, &r) {
		return nil, refused("%s", r.Msg)
	}
	return done, err //nolint:wrapcheck // the gate's own wrap
}

// Bind gives the service the renderer and the pages it draws.
func (s *Service) Bind(d drawer, pages Pages) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drawer, s.pages = d, pages
}

func (s *Service) bound() (drawer, Pages) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawer, s.pages
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Capture draws the page req names as the person ctx carries.
func (s *Service) Capture(ctx context.Context, actor sitesvc.Actor, req Request) (*Result, error) {
	as, err := s.admit(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	view, size, err := viewOf(req)
	if err != nil {
		return nil, err
	}
	if err := req.Look.Check(); err != nil {
		return nil, err
	}
	route, err := s.route(ctx, as)
	if err != nil {
		return nil, err
	}
	with, pages := s.bound()
	if with == nil || pages == nil {
		return nil, refused(noRenderer)
	}
	done, err := Gated(ctx, s.gate, Who(ctx, actor.Email))
	if err != nil {
		return nil, err
	}
	defer done()
	ctx, cancel := context.WithTimeout(scriptsession.WithNoWrites(ctx), drawTimeout)
	defer cancel()
	page := pages(ctx, route, as.viewer, view)
	req.Look.Apply(&page)
	shot, err := with.Shot(ctx, page)
	if err != nil {
		return nil, drawFailed(ctx, view.Address, err)
	}
	out := &Result{Site: as.site.Name, Environment: as.env, Path: view.Address, Size: size}
	out.read(shot, view)
	return out, nil
}

// seen is how a page is drawn for someone.
type seen struct {
	site *site.Site
	env  string
	// viewer is who is signed in on the page, nil for nobody.
	viewer *epform.Viewer
	// manages is true for someone who manages the site, who is shown an
	// environment's release while it is offline.
	manages bool
}

// admit is the site and environment req names and how they are drawn for the
// actor. Everything about a site they cannot open answers as no site does.
func (s *Service) admit(ctx context.Context, actor sitesvc.Actor, req Request) (seen, error) {
	env := req.Environment
	if env == "" {
		env = site.EnvDev
	}
	st, err := s.sites.Find(ctx, req.Site)
	if err != nil {
		return seen{}, err //nolint:wrapcheck // read by identity
	}
	tree, err := s.sites.Sees(ctx, actor, st, env)
	if err != nil {
		return seen{}, fmt.Errorf("reading who the environment opens for: %w", err)
	}
	if tree == "" {
		return seen{}, site.ErrNotFound
	}
	if st.Environment(env) == nil {
		return seen{}, site.ErrNoEnvironment
	}
	as := seen{site: st, env: env, manages: tree == site.TreeSource}
	opens := as.manages
	if !opens {
		if opens, err = s.sites.Opens(ctx, actor, st, env); err != nil {
			return seen{}, fmt.Errorf("reading who the environment opens for: %w", err)
		}
	}
	if opens {
		as.viewer = viewerOf(ctx, actor)
	}
	return as, nil
}

// viewerOf is the person ctx carries, nil for a caller with no identity.
func viewerOf(ctx context.Context, actor sitesvc.Actor) *epform.Viewer {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil || pc.UserID == "" {
		return nil
	}
	return &epform.Viewer{
		UserID: pc.UserID, Email: actor.Email, Persona: actor.Persona, Admin: actor.Admin, EmailUnverified: actor.EmailUnverified, Roles: pc.Roles,
	}
}

// route is what the environment serves, for someone who sees it as as.
func (s *Service) route(ctx context.Context, as seen) (*site.Route, error) {
	found, err := s.routes.RouteEnv(ctx, as.site.Name, as.env)
	if err != nil {
		return nil, fmt.Errorf("reading the environment: %w", err)
	}
	if found.Release == nil {
		return nil, refused("%s serves nothing yet, so there is no page to capture.", as.env)
	}
	if !as.manages && !online(found) {
		return nil, refused("%s is not online, so there is no page to capture.", as.env)
	}
	route := *found
	route.Private, route.Status = as.viewer != nil, site.EnvironmentStatus{}
	return &route, nil
}

// online reports whether the environment answers visitors with its release.
func online(r *site.Route) bool {
	return r.Status.Status == "" || r.Status.Status == site.StatusOnline
}

// viewOf is how req's page is drawn, and the name of its size.
func viewOf(req Request) (tilepage.View, string, error) {
	v, size, ok := Screen(req.Size)
	if !ok {
		return v, "", refused("size is phone or desktop")
	}
	if req.FullPage {
		v.FullHeight = maxHeight
	}
	var err error
	v.Address, err = addressOf(req.Path)
	return v, size, err
}

// addressOf is the path, query and fragment a page is loaded at: never another
// host's. The fragment (#3005) never reaches what serves the page, since a
// browser does not send it: it only tells the page's own script which screen
// to show, so a single-page application's inner screens can be captured.
func addressOf(path string) (string, error) {
	if path == "" {
		return "/", nil
	}
	u, err := url.Parse(path)
	if err != nil || len(path) > maxPath || !strings.HasPrefix(path, "/") || u.Host != "" || u.Scheme != "" {
		return "", refused("path is a path of the site, such as /blog/launch/ or /app#/orders/42")
	}
	if u.Fragment == "" {
		return u.RequestURI(), nil
	}
	return u.RequestURI() + "#" + u.EscapedFragment(), nil
}

// drawFailed is why a page was not drawn, as the caller reads it. The
// renderer's own words are for the log.
func drawFailed(ctx context.Context, address string, err error) error {
	slog.WarnContext(ctx, "sites: a page was not captured", "path", logsan.SanitizeForLog(address), "error", logsan.SanitizeForLog(err.Error()))
	if errors.Is(err, headless.ErrUnavailable) {
		return refused(noRenderer)
	}
	if asked, ok := errors.AsType[*headless.PageError](err); ok {
		return refused("%s", asked.Msg)
	}
	if ctx.Err() != nil {
		return refused("%s did not finish drawing in %d seconds.", address, int(drawTimeout/time.Second))
	}
	return refused("%s could not be drawn as a page.", address)
}

// read fills in the result from what was drawn.
func (r *Result) read(shot *headless.Shot, v tilepage.View) {
	r.Image, r.ContentType = shot.Image, shot.ContentType
	r.Width, r.Height, r.PageWidth, r.PageHeight = shot.Width, shot.Height, shot.PageWidth, shot.PageHeight
	r.Status, r.Failed, r.Notes = shot.Status, shot.Failed, []string{}
	if r.Failed == nil {
		r.Failed = []headless.FailedFile{}
	}
	note := func(format string, args ...any) { r.Notes = append(r.Notes, fmt.Sprintf(format, args...)) }
	if r.NotFound = shot.Status == http.StatusNotFound; r.NotFound {
		note("This site has no page at %s. This is its Not found page.", v.Address)
	} else if shot.Status >= http.StatusBadRequest {
		note("The page answered %d.", shot.Status)
	}
	if r.WiderThanScreen = shot.PageWidth > v.Width; r.WiderThanScreen {
		note("The page is wider than the screen: it is %d px wide on a %d px %s.", shot.PageWidth, v.Width, r.Size)
	}
	if n := len(r.Failed); n == 1 {
		note("1 file did not load.")
	} else if n > 1 {
		note("%d files did not load.", n)
	}
	if r.CutOff = v.FullHeight > 0 && shot.PageHeight > shot.Height; r.CutOff {
		note("The picture is the first %d px of a page %d px long.", shot.Height, shot.PageHeight)
	}
}
