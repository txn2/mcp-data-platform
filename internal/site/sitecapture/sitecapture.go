// Package sitecapture draws a page of a site environment as a picture (#2949),
// for the person or agent asking to look at it.
//
// The page is drawn in the renderer a tile is drawn in, cut off from the
// network, and as the person asking: what it shows them is what the
// environment's own address shows them. Its application endpoints run with
// every write refused (scriptsession.WithNoWrites), since the page's scripts
// call them without the person having pressed anything, unless the person
// allows them on dev (Request.AllowWrites). Someone the
// environment does not open for is told the site does not exist.
package sitecapture

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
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
	SizeTablet  = "tablet"
	SizeDesktop = "desktop"
)

// SizeRefusal is the answer to a size there is none of.
const SizeRefusal = "size is phone, tablet or desktop"

const (
	desktopWidth, desktopHeight = 1280, 800
	tabletWidth, tabletHeight   = 820, 1180
	phoneWidth, phoneHeight     = 390, 844

	// PartHeight is the most of a full page one picture holds, in CSS
	// pixels: a longer page is taken as several (#3066).
	PartHeight = 5000
	// MaxPictures is how many pictures one capture returns, whatever it
	// draws: a full page's parts, at every size asked for.
	MaxPictures = 20
	// maxPath bounds the path asked for.
	maxPath = 2048
	// DrawTimeout is how long a page is given to settle at each size. A page
	// still busy then is taken as it stands, reported as not settled (#3112),
	// within pictureTimeout more.
	DrawTimeout    = 45 * time.Second
	pictureTimeout = 15 * time.Second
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
	// Size is SizePhone, SizeTablet or SizeDesktop, desktop when empty.
	Size string
	// Sizes, in place of Size, draws the page once at each (#3006).
	Sizes []string
	// FullPage captures the page to its foot, in pictures of at most
	// PartHeight, MaxPictures in all.
	FullPage bool
	// Look is how the page is drawn beyond its screen (#3029).
	Look Look
	// AllowWrites runs the page's writes to its environment's own
	// application endpoints as the caller (#3113), and those to an endpoint at
	// the platform's address as a visitor's (#3186). Only on the site's
	// default environment, dev.
	AllowWrites bool
	// Places lists what is on the page and where (#3385).
	Places bool
	// Stage, when set, is told what the capture does as it gets there: one of
	// headless's stages, each once however many sizes are drawn.
	Stage func(stage string)

	// counted is a page CaptureMany has already counted against the person's
	// minute (#3245).
	counted bool
}

// Result is a captured page.
type Result struct {
	Site        string `json:"site" example:"city-news"`
	Environment string `json:"environment" example:"dev"`
	// Release is the release that was drawn.
	Release int    `json:"release" example:"19"`
	Path    string `json:"path" example:"/blog/launch/"`
	Size    string `json:"size" example:"phone"`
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
	// Settled is false when the page was still busy at the deadline and was
	// taken as it stood then, at any size (#3112).
	Settled bool `json:"settled"`
	// DrawnAt is the address the page was drawn at (#3126): the
	// environment's own, so the page's location is a visitor's there. Empty
	// for an environment with no address, drawn at a host of the renderer's
	// own.
	DrawnAt string `json:"drawn_at" example:"https://city-news--dev.pages.example.com/blog/launch/"`
	// Writes is each write the page made with allow_writes (#3113): the
	// endpoint and the status it answered, at every size drawn; [] without
	// allow_writes, when every write is refused.
	Writes []tilepage.Write `json:"writes"`
	// ScrollX and ScrollY are where the page's steps left it scrolled, in
	// CSS pixels (#3075): where it is drawn with keep_scroll, and where it
	// was before being put back without.
	ScrollX int `json:"scroll_x" example:"0"`
	ScrollY int `json:"scroll_y" example:"2310"`
	// Loaded is every file the page loaded, with loaded (#3075).
	Loaded *headless.Loaded `json:"loaded,omitempty"`
	// Accessibility is what the accessibility rules found, with
	// accessibility (#3076).
	Accessibility *headless.Accessibility `json:"accessibility,omitempty"`
	// Pictures is each picture, in the order the pictures themselves are
	// returned: one per size asked for in sizes, and, of a full page longer
	// than one picture holds, one per part. Absent for a capture that is one
	// picture of one size, which the fields above describe; with several they
	// describe the first, and failed and notes cover them all.
	Pictures []Picture `json:"pictures,omitempty"`
	// Places is what is on the page and where, and Shows the part of the page
	// the picture is of, both in the page's CSS pixels, with places.
	Places *headless.Places `json:"places,omitempty"`
	Shows  *headless.Rect   `json:"shows,omitempty"`

	Image       []byte `json:"-"`
	ContentType string `json:"-"`
}

// Picture is one picture of a capture that returns several.
type Picture struct {
	Size string `json:"size" example:"phone"`
	// Y is how far down the page the picture starts, in the page's CSS pixels.
	Y int `json:"y" example:"5000"`
	// Width and Height are the picture's, in pixels.
	Width  int `json:"width" example:"390"`
	Height int `json:"height" example:"5000"`
	// PageWidth and PageHeight are the whole page's at this size.
	PageWidth       int  `json:"page_width" example:"390"`
	PageHeight      int  `json:"page_height" example:"14000"`
	WiderThanScreen bool `json:"wider_than_screen"`
	// ScrollY, Loaded and Accessibility are the page's at this size, on its
	// first picture (#3075, #3076).
	ScrollY       int                     `json:"scroll_y,omitempty" example:"2310"`
	Loaded        *headless.Loaded        `json:"loaded,omitempty"`
	Accessibility *headless.Accessibility `json:"accessibility,omitempty"`
	// Places is what is on the page at this size, on its first picture, and
	// Shows the part of the page the picture is of, with places.
	Places *headless.Places `json:"places,omitempty"`
	Shows  *headless.Rect   `json:"shows,omitempty"`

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

	// People is who a person is signed in as on an environment opened to its
	// application's people (#3006); nil refuses to capture one.
	People AppPeople

	mu     sync.Mutex
	drawer drawer
	pages  Pages
}

// New returns a service with no renderer.
func New(sites siteReader, routes routeReader) *Service {
	return &Service{sites: sites, routes: routes, gate: capturegate.Shared()}
}

// envOrigin is the origin people reach the environment at, "" for an
// environment with no address: what a browser there sends as the Origin of
// the page's calls to the platform (#3074).
func (s *Service) envOrigin(ctx context.Context, st *site.Site, env string) string {
	at, ok := s.sites.(addresser)
	if !ok {
		return ""
	}
	u, err := url.Parse(at.Address(ctx, st, env))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// ScreenOf is the viewport a capture is drawn at: one width wide when width is
// set (#3075), otherwise size's, either of them height tall when height is set
// (#3228). Its name is the size's, or "1100px". The look is checked first, so a
// width and a height here are within their bounds.
func ScreenOf(size string, width, height int) (v tilepage.View, name string, err error) {
	v, name, ok := Screen(size)
	switch {
	case width != 0:
		v, name = tilepage.View{Width: width, Height: desktopHeight, Phone: width <= tabletWidth}, fmt.Sprintf("%dpx", width)
	case !ok:
		return v, "", refused(SizeRefusal)
	}
	if height != 0 {
		v.Height = height
	}
	return v, name, nil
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
	case SizeTablet:
		return tilepage.View{Width: tabletWidth, Height: tabletHeight, Phone: true}, SizeTablet, true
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
	return turn(ctx, gate)
}

// turn waits for the replica's turn to draw, answering a wait too long as a
// refusal the caller reads.
func turn(ctx context.Context, gate *capturegate.Gate) (func(), error) {
	var r *capturegate.RefusalError
	done, err := gate.Take(ctx)
	if errors.As(err, &r) {
		return nil, refused("%s", r.Msg)
	}
	return done, err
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
	if err := req.check(); err != nil {
		return nil, err
	}
	views, err := viewsOf(req)
	if err != nil {
		return nil, err
	}
	origin := s.envOrigin(ctx, as.site, as.env)
	route, err := s.route(ctx, as)
	if err != nil {
		return nil, err
	}
	ctx, writes, err := s.signedInWriting(ctx, &as, route, req.AllowWrites)
	if err != nil {
		return nil, err
	}
	with, pages := s.bound()
	if with == nil || pages == nil {
		return nil, refused(noRenderer)
	}
	done, err := s.gated(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	defer done()
	ctx = scriptsession.WithNoWrites(ctx)
	out := &Result{Site: as.site.Name, Environment: as.env, Release: route.Release.Number, Path: views[0].Address, Size: views[0].size, Failed: []headless.FailedFile{}, Notes: []string{}, Settled: true, Writes: []tilepage.Write{}}
	d := drawing{with: with, pages: pages, viewer: as.viewer, route: route, look: req.Look, places: req.Places}
	for i, v := range views {
		d.stage = stageOf(req.Stage, i == 0, i == len(views)-1)
		v.Origin, v.Writes = origin, writes
		shot, host, err := d.at(ctx, v)
		if err != nil {
			return nil, err
		}
		out.read(shot, v, len(views) > 1)
		out.DrawnAt = drawnAt(host, v.Address)
	}
	out.finish(writes)
	if len(req.Sizes) == 0 && len(out.Pictures) == 1 {
		out.Pictures = nil
	}
	return out, nil
}

// stageOf tells of the stages of one size: the first tells of the steps, and
// only the last of the accessibility rules, so that what is told never goes
// back.
func stageOf(tell func(string), first, last bool) func(string) {
	if tell == nil {
		return nil
	}
	return func(stage string) {
		if stage == headless.StageSteps && !first || stage == headless.StageAccessibility && !last {
			return
		}
		tell(stage)
	}
}

// Check refuses a request that no page can be drawn for, before a job is
// started for it (#3385).
func (r Request) Check() error {
	if err := r.check(); err != nil {
		return err
	}
	_, err := viewsOf(r)
	return err
}

// check refuses what no capture of the request can draw: its look, and
// allow_writes off the site's default environment, dev (#3113), before
// anything is read.
func (r Request) check() error {
	if env := cmp.Or(r.Environment, site.EnvDev); r.AllowWrites && env != site.EnvDev {
		return refused("allow_writes is accepted only on the site's default environment, %s; %s is not it, so its pages write nothing.", site.EnvDev, env)
	}
	return r.Look.Check()
}

// signedInWriting is signedIn, and with allow_writes what runs the page's
// writes (#3113), nil without it: only for someone signed in to the platform
// whom the environment opens for, as whom each write runs, under the
// capture's context before its refusal of writes.
func (s *Service) signedInWriting(ctx context.Context, as *seen, route *site.Route, allow bool) (context.Context, *tilepage.Writes, error) {
	ctx, err := s.signedIn(ctx, as, route)
	switch {
	case err != nil || !allow:
		return ctx, nil, err
	case as.viewer == nil:
		return ctx, nil, refused("allow_writes runs the page's writes as you, signed in to the platform, and %s is drawn as nobody signed in there.", as.env)
	}
	return ctx, &tilepage.Writes{Ctx: ctx}, nil
}

// drawnAt is the address a page was drawn at, "" when it was drawn at a host
// of the renderer's own (#3126).
func drawnAt(host, address string) string {
	if host == "" {
		return ""
	}
	return "https://" + host + address
}

// NoAddressNote is what a capture says of an environment with no address
// (#3126).
const NoAddressNote = "This environment has no address, so the page was drawn at a host of the renderer's own: drawn_at is empty, and the page's location is not a visitor's."

// finish adds what the whole capture says: that the environment has no
// address, and the writes the page made.
func (r *Result) finish(writes *tilepage.Writes) {
	if r.DrawnAt == "" {
		r.Notes = append(r.Notes, NoAddressNote)
	}
	if writes == nil {
		return
	}
	r.Writes = writes.Made()
	if len(r.Writes) == 0 {
		r.Notes = append(r.Notes, "The page made no write.")
	}
}

// drawing is one capture's page: what draws it, and for whom.
type drawing struct {
	with   drawer
	pages  Pages
	viewer *epform.Viewer
	route  *site.Route
	look   Look
	places bool
	stage  func(stage string)
}

// at takes the page at one size, and says the host it was drawn at. A page
// still busy at DrawTimeout is taken as it stands (#3112).
func (d drawing) at(ctx context.Context, v sized) (*headless.Shot, string, error) {
	ctx, cancel := context.WithTimeout(ctx, DrawTimeout+pictureTimeout)
	defer cancel()
	page := d.pages(ctx, d.route, d.viewer, v.View)
	d.look.Apply(&page)
	page.Places, page.Stage = d.places, d.stage
	page.SettleWithin = DrawTimeout
	shot, err := d.with.Shot(ctx, page)
	if err != nil {
		return nil, "", drawFailed(ctx, v.Address, err)
	}
	return shot, page.Host, nil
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
		return seen{}, err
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

// sized is how a page is drawn at one size, and the size's name.
type sized struct {
	tilepage.View
	size string
}

// viewsOf is how req's page is drawn, once for each size asked for.
func viewsOf(req Request) ([]sized, error) {
	if err := req.Look.CheckFullPage(req.FullPage); err != nil {
		return nil, err
	}
	out, err := screensOf(req)
	if err != nil {
		return nil, err
	}
	address, err := addressOf(req.Path)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Address = address
		if req.FullPage {
			// Every size's parts count against the one bound.
			out[i].PartHeight, out[i].FullHeight = PartHeight, PartHeight*(MaxPictures/len(out))
		}
	}
	return out, nil
}

// screensOf is each size req asks for, once: its one size, or its sizes.
func screensOf(req Request) ([]sized, error) {
	if err := req.Look.CheckSize(req.Size, req.Sizes); err != nil {
		return nil, err
	}
	if len(req.Sizes) == 0 {
		v, size, err := ScreenOf(req.Size, req.Look.Width, req.Look.Height)
		if err != nil {
			return nil, err
		}
		return []sized{{View: v, size: size}}, nil
	}
	if req.Size != "" {
		return nil, refused("give size or sizes, not both")
	}
	out := []sized{}
	for _, name := range req.Sizes {
		v, size, err := ScreenOf(name, 0, req.Look.Height)
		if err != nil || name == "" {
			return nil, refused("sizes lists one or more of phone, tablet and desktop")
		}
		if !slices.ContainsFunc(out, func(s sized) bool { return s.size == size }) {
			out = append(out, sized{View: v, size: size})
		}
	}
	return out, nil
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
		return refused("%s did not finish drawing in %d seconds.", address, int((DrawTimeout+pictureTimeout)/time.Second))
	}
	return refused("%s could not be drawn as a page.", address)
}

// read adds what was drawn at one size. The first size drawn fills in the
// result's own fields; each size's pictures, the files that did not load and
// the notes are added to it, a note naming its size when there are several.
func (r *Result) read(shot *headless.Shot, v sized, several bool) {
	pictures := picturesOf(shot, v)
	pictures[0].ScrollY, pictures[0].Loaded, pictures[0].Accessibility = shot.ScrollY, shot.Loaded, shot.Accessibility
	if shot.Places != nil {
		pictures[0].Places = shot.Places
		for i := range pictures {
			pictures[i].Shows = showsOf(shot, i)
		}
	}
	if len(r.Pictures) == 0 {
		first := pictures[0]
		r.Image, r.ContentType, r.Width, r.Height = first.Image, first.ContentType, first.Width, first.Height
		r.PageWidth, r.PageHeight, r.WiderThanScreen = first.PageWidth, first.PageHeight, first.WiderThanScreen
		r.Status, r.NotFound = shot.Status, shot.Status == http.StatusNotFound
		r.ScrollX, r.ScrollY, r.Loaded, r.Accessibility = shot.ScrollX, shot.ScrollY, shot.Loaded, shot.Accessibility
		r.Places, r.Shows = first.Places, first.Shows
	}
	r.Pictures = append(r.Pictures, pictures...)
	r.Failed = mergeFailed(r.Failed, shot.Failed)
	r.Settled = r.Settled && !shot.Unsettled
	drawn := DrawnHeight(shot)
	r.CutOff = r.CutOff || (v.FullHeight > 0 && shot.PageHeight > drawn)
	for _, n := range notesOf(shot, v, drawn) {
		if several {
			n = v.size + ": " + n
		}
		r.Notes = append(r.Notes, n)
	}
}

// showsOf is the part of the page picture i of shot is of.
func showsOf(shot *headless.Shot, i int) *headless.Rect {
	at := shot.Shows
	if i < len(shot.Parts) {
		at.Y, at.Height = float64(shot.Parts[i].Y), float64(shot.Parts[i].PageHeight)
	}
	return &at
}

// DrawnHeight is how far down the page the pictures of shot reach, in the
// page's CSS pixels.
func DrawnHeight(shot *headless.Shot) int {
	if n := len(shot.Parts); n > 0 {
		return shot.Parts[n-1].Y + shot.Parts[n-1].PageHeight
	}
	return shot.Height
}

// picturesOf is each picture of shot: its parts, or the one it is.
func picturesOf(shot *headless.Shot, v sized) []Picture {
	parts := shot.Parts
	if len(parts) == 0 {
		parts = []headless.Part{{Image: shot.Image, ContentType: shot.ContentType, Width: shot.Width, Height: shot.Height}}
	}
	out := make([]Picture, 0, len(parts))
	for _, p := range parts {
		out = append(out, Picture{
			Size: v.size, Y: p.Y, Width: p.Width, Height: p.Height, PageWidth: shot.PageWidth, PageHeight: shot.PageHeight,
			WiderThanScreen: shot.PageWidth > v.Width, Image: p.Image, ContentType: p.ContentType,
		})
	}
	return out
}

// notesOf says what was found at one size in words.
func notesOf(shot *headless.Shot, v sized, drawn int) []string {
	var notes []string
	note := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	if shot.Status == http.StatusNotFound {
		note("This site has no page at %s. This is its Not found page.", v.Address)
	} else if shot.Status >= http.StatusBadRequest {
		note("The page answered %d.", shot.Status)
	}
	if shot.PageWidth > v.Width {
		note("The page is wider than the screen: it is %d px wide on a %d px %s.", shot.PageWidth, v.Width, v.size)
	}
	if n := len(shot.Failed); n == 1 {
		note("1 file did not load.")
	} else if n > 1 {
		note("%d files did not load.", n)
	}
	if v.FullHeight > 0 {
		notes = append(notes, PartsNotes(len(shot.Parts), drawn, shot.PageHeight)...)
	}
	if shot.Unsettled {
		notes = append(notes, UnsettledNote)
	}
	return append(notes, ReportNotes(shot)...)
}

// UnsettledNote is what a capture says of a page still busy at the deadline
// (#3112).
var UnsettledNote = fmt.Sprintf("The page had not settled after %d seconds (an animation or a script that never stops): this picture is the page as it stood then.", int(DrawTimeout/time.Second))

// ReportNotes says what the accessibility rules found, in words (#3076).
func ReportNotes(shot *headless.Shot) []string {
	a := shot.Accessibility
	switch {
	case a == nil:
		return nil
	case a.Error != "":
		return []string{"Accessibility: " + a.Error}
	case a.Total == 0:
		return []string{"Accessibility: the rules found no problem."}
	case a.Total > len(a.Problems):
		return []string{listedProblems(a)}
	case a.Total == 1:
		return []string{"Accessibility: 1 problem."}
	}
	return []string{fmt.Sprintf("Accessibility: %d problems.", a.Total)}
}

// PartsNotes says how many pictures a full page took and, for a page longer
// than is captured, where it stopped.
func PartsNotes(parts, drawn, pageHeight int) []string {
	notes := []string{}
	if parts > 1 {
		notes = append(notes, fmt.Sprintf("The page is %d pictures, each starting where the one before it ends.", parts))
	}
	if pageHeight > drawn {
		notes = append(notes, fmt.Sprintf("The capture stops %d px down a page %d px long.", drawn, pageHeight))
	}
	return notes
}

// mergeFailed adds a size's failed files to those of the sizes before it. Each
// size draws the same page, so an entry another size listed is listed once;
// entries alike within one size are other requests (their query values are
// blanked, #3075) and each is kept: an entry appears as often as the size that
// listed it most.
func mergeFailed(have, add []headless.FailedFile) []headless.FailedFile {
	counted := map[headless.FailedFile]int{}
	for _, f := range have {
		counted[f]++
	}
	for _, f := range add {
		if counted[f] > 0 {
			counted[f]--
			continue
		}
		have = append(have, f)
	}
	return have
}

// listedProblems is the note for a check that found more problems than it lists.
func listedProblems(a *headless.Accessibility) string {
	return fmt.Sprintf("Accessibility: %d problems, the first %d listed.", a.Total, len(a.Problems))
}
