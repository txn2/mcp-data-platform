// Package assetcapture draws a portal asset as a picture (#2980), for the
// agent that saved it to look at what a person will see.
//
// The page is the document the asset's content route served the caller,
// drawn in the renderer a tile is drawn in at a phone's, a tablet's or a
// desktop's width. It reaches the platform only through the routes a reader's browser
// reaches without a session: its declared references (each authorized by the
// token the content route wrote into its address, the asset's own grant),
// the served slide and map runtimes and the basemaps, and a form it embeds:
// the form's page and its endpoint's reads, every write refused, called with
// what the document carries and never as the person capturing (#3074). No
// other platform route is reachable. Another host is fetched through the renderer's egress guard. The picture
// is returned and never stored. A person is held to the same minute and the
// same turn as a capture of a site page (internal/capturegate).
package assetcapture

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

const (
	// pictureTimeout is how long a picture is given once its page has
	// settled, or was taken as it stood at the deadline (#3112).
	pictureTimeout = 15 * time.Second
	// MaxSlides is how many slides one capture draws with slide=all.
	MaxSlides = 20
	// slidesPath is where the capture step reports how many slides a deck
	// has: a request of the page's own origin, answered by the capture.
	slidesPath = "/__capture/slides/"
	// slidePath is where it reports the slide the deck is on (#3760).
	slidePath = "/__capture/slide/"
)

// noRenderer is the refusal of a deployment whose renderer does not answer.
const noRenderer = "Assets cannot be captured: this deployment has no renderer running."

// refused is a capture refused for a reason the caller can act on, as a
// site capture's refusal is.
func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Request is an asset document to draw.
type Request struct {
	// Document is the HTML the asset's content route served the caller.
	Document []byte
	// Size is phone, tablet or desktop, desktop when empty.
	Size string
	// FullPage draws the page to its foot, in as many pictures as it takes,
	// at most sitecapture.MaxPictures (#3066). It is refused with a slide or a
	// clip, which are each a part of the asset.
	FullPage bool
	// Slide is the deck's slide to draw, counted from 1; 0 is the first.
	Slide int
	// All draws each slide of a deck, at most MaxSlides.
	All bool
	// Undeclared is each reference the document names that its asset does
	// not declare: listed as a load that failed, since it never loads.
	Undeclared []string
	// Who is who the capture is counted against.
	Who string
	// Look is how each picture is drawn beyond its screen (#3029).
	Look sitecapture.Look
}

// Picture is one drawn screen.
type Picture struct {
	// Slide is the slide drawn, counted from 1; 0 for a page that is no deck.
	Slide int `json:"slide,omitempty" example:"3"`
	// Y is how far down the page the picture starts, in the page's CSS
	// pixels: above 0 for a full page's pictures after the first, whose
	// failed and notes are the first's.
	Y int `json:"y,omitempty" example:"5000"`
	// Width and Height are the picture's, in CSS pixels.
	Width  int `json:"width" example:"390"`
	Height int `json:"height" example:"844"`
	// PageWidth and PageHeight are the whole page's.
	PageWidth  int `json:"page_width" example:"612"`
	PageHeight int `json:"page_height" example:"2160"`
	// WiderThanScreen is true for a page that runs off the side of the screen.
	WiderThanScreen bool `json:"wider_than_screen"`
	// ScrollY is where the steps left the page scrolled (#3075).
	ScrollY int `json:"scroll_y" example:"0"`
	// Loaded is every file the page loaded, with loaded (#3075).
	Loaded *headless.Loaded `json:"loaded,omitempty"`
	// Accessibility is what the accessibility rules found, with
	// accessibility (#3076).
	Accessibility *headless.Accessibility `json:"accessibility,omitempty"`
	// Failed is each file the page asked for and did not get.
	Failed []headless.FailedFile `json:"failed"`
	// Notes says the above in words.
	Notes []string `json:"notes"`

	Image       []byte `json:"-"`
	ContentType string `json:"-"`
}

// Result is a captured asset: one picture, or one per slide.
type Result struct {
	Size string `json:"size" example:"phone"`
	// Slides is how many slides the deck has; 0 for a page that is no deck.
	Slides   int       `json:"slides"`
	Pictures []Picture `json:"pictures"`
	// CutOff is true for a full page longer than is captured.
	CutOff bool `json:"cut_off,omitempty"`
	// Settled is false when a page was still busy at the deadline and was
	// taken as it stood then (#3112).
	Settled bool `json:"settled"`
	// Notes says what was not drawn.
	Notes []string `json:"notes"`
}

// drawer draws a page: headless.Renderer.
type drawer interface {
	Shot(ctx context.Context, p headless.Page) (*headless.Shot, error)
}

// Files answers a page's requests for the platform's own public routes:
// thumbworker.PublicFiles.
type Files func(path string, header http.Header) (headless.File, bool)

// Service draws assets. Its renderer is bound once the HTTP server is
// assembled; until then, and on a deployment with none, every capture is
// refused saying so.
type Service struct {
	gate *capturegate.Gate

	mu     sync.Mutex
	drawer drawer
	files  Files
	routes tilepage.CaptureRoutes
}

// New returns a service with no renderer, held to the replica's gate.
func New() *Service { return &Service{gate: capturegate.Shared()} }

var installed = New()

// Default is the replica's service: the one the HTTP server binds and the
// asset tool captures through.
func Default() *Service { return installed }

// Bind gives the service the renderer, the platform's public routes and what
// else a captured asset reaches at the platform's address (#3074).
func (s *Service) Bind(d drawer, files Files, routes tilepage.CaptureRoutes) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drawer, s.files, s.routes = d, files, routes
}

func (s *Service) bound() (drawer, Files, tilepage.CaptureRoutes) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawer, s.files, s.routes
}

// Capture draws the document req carries.
func (s *Service) Capture(ctx context.Context, req Request) (*Result, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	view, size, err := sitecapture.ScreenOf(req.Size, req.Look.Width, req.Look.Height)
	if err != nil {
		return nil, err
	}
	with, files, routes := s.bound()
	if with == nil || files == nil {
		return nil, refused(noRenderer)
	}
	done, err := sitecapture.Gated(ctx, s.gate, req.Who)
	if err != nil {
		return nil, err
	}
	defer done()
	j := job{with: with, files: files, routes: routes, req: req, sc: screen{width: view.Width, height: view.Height, phone: view.Phone}}
	// A page being captured writes nothing (#3074): a form it embeds runs,
	// and every call its scripts make that would write is refused.
	return j.run(scriptsession.WithNoWrites(ctx), size)
}

// check refuses what one capture cannot draw.
func (r Request) check() error {
	if r.Slide < 0 {
		return refused("slide is a slide's number, counted from 1, or all")
	}
	if r.FullPage && (r.Slide != 0 || r.All) {
		return refused("give full_page or slide, not both")
	}
	if err := r.Look.CheckSize(r.Size, nil); err != nil {
		return err
	}
	if err := r.Look.CheckFullPage(r.FullPage); err != nil {
		return err
	}
	return r.Look.Check()
}

// job is one capture: the renderer, the files the page reaches, the request
// and the screen it is drawn at.
type job struct {
	with   drawer
	files  Files
	routes tilepage.CaptureRoutes
	req    Request
	sc     screen
}

// run draws the first picture, then, for a deck asked for whole, the rest.
func (j job) run(ctx context.Context, size string) (*Result, error) {
	first := max(j.req.Slide, 1)
	if j.req.All {
		first = 1
	}
	pic, slides, err := j.draw(ctx, first)
	if err != nil {
		return nil, err
	}
	out := &Result{Size: size, Slides: slides, Pictures: []Picture{pic.Picture}, Notes: []string{}, Settled: !pic.shot.Unsettled}
	switch {
	case slides > 0 && j.req.FullPage:
		out.Notes = append(out.Notes, `This asset is a slide deck, so its first slide was drawn. Draw every slide with slide "all".`)
		return out, nil
	case j.req.FullPage:
		out.parts(pic)
		return out, nil
	case slides == 0:
		out.Pictures[0].Slide = 0
		if j.req.Slide > 1 || j.req.All {
			out.Notes = append(out.Notes, "This asset is not a slide deck, so it was drawn as one page.")
		}
		return out, nil
	case j.req.Slide > slides:
		return nil, refused("the deck has %d slides; slide is a number from 1 to %d", slides, slides)
	case !j.req.All:
		return out, nil
	}
	return out, j.rest(ctx, out)
}

// rest draws a deck's slides after the first, at most MaxSlides in all.
func (j job) rest(ctx context.Context, out *Result) error {
	for n := 2; n <= min(out.Slides, MaxSlides); n++ {
		pic, _, err := j.draw(ctx, n)
		if err != nil {
			return err
		}
		out.Pictures = append(out.Pictures, pic.Picture)
		out.Settled = out.Settled && !pic.shot.Unsettled
	}
	if out.Slides > MaxSlides {
		out.Notes = append(out.Notes, fmt.Sprintf("The deck has %d slides; the first %d were drawn. Draw a later one with slide set to its number.", out.Slides, MaxSlides))
	}
	return nil
}

// parts adds a full page's pictures after its first, and says how many there
// are and where they stop.
func (r *Result) parts(first drawn) {
	for _, p := range first.shot.Parts[min(1, len(first.shot.Parts)):] {
		r.Pictures = append(r.Pictures, Picture{
			Y: p.Y, Width: p.Width, Height: p.Height, PageWidth: first.PageWidth, PageHeight: first.PageHeight,
			WiderThanScreen: first.WiderThanScreen, Failed: []headless.FailedFile{}, Notes: []string{}, Image: p.Image, ContentType: p.ContentType,
		})
	}
	reach := sitecapture.DrawnHeight(first.shot)
	r.CutOff = first.PageHeight > reach
	r.Notes = append(r.Notes, sitecapture.PartsNotes(len(r.Pictures), reach, first.PageHeight)...)
}

// drawn is a picture and everything the renderer said of its page.
type drawn struct {
	Picture
	shot *headless.Shot
}

// screen is the viewport a capture is drawn at.
type screen struct {
	width, height int
	phone         bool
}

// draw draws one screen of the document, a deck at slide n, and reports how
// many slides the deck has (0 for a page that is no deck).
func (j job) draw(ctx context.Context, n int) (drawn, int, error) {
	ctx, cancel := context.WithTimeout(ctx, sitecapture.DrawTimeout+pictureTimeout)
	defer cancel()
	var told reports
	page := headless.Page{
		Document: WithCaptureStep(j.req.Document, n),
		Files: func(p string, header http.Header) (headless.File, bool) {
			if told.take(p) {
				return headless.File{Status: http.StatusNoContent, ContentType: "text/plain; charset=utf-8"}, true
			}
			return j.files(p, header)
		},
		// An embedded form is loaded, its writes refused (#3074): a person
		// asked to see the page. A tile and a PDF still draw it as a card.
		Substitute: j.platform(ctx),
		Ready:      Ready,
		Maps:       true,
		Width:      j.sc.width,
		Height:     j.sc.height,
		Phone:      j.sc.phone,
		Scale:      1,
	}
	if j.req.FullPage {
		page.Ready = tilepage.WholePage(Ready)
		page.PartHeight, page.FullHeight = sitecapture.PartHeight, sitecapture.PartHeight*sitecapture.MaxPictures
	}
	j.req.Look.Apply(&page)
	// A page still busy at the deadline is taken as it stands (#3112).
	page.SettleWithin = sitecapture.DrawTimeout
	shot, err := j.with.Shot(ctx, page)
	if err != nil {
		return drawn{}, 0, drawFailed(ctx, err)
	}
	count, on := told.read()
	pic := picture(shot, j.sc, j.req.Undeclared)
	if count > 0 {
		pic.Slide = n
		if asked := min(n, count); on > 0 && on != asked {
			pic.Slide = on
			pic.Notes = append(pic.Notes, fmt.Sprintf("Slide %d was asked for and slide %d is drawn: the deck moves itself back to it.", asked, on))
		}
	}
	return drawn{Picture: pic, shot: shot}, count, nil
}

// reports is what the capture step says of the deck it drives, by requests the
// capture answers: how many slides the deck has, and the one it is on.
type reports struct {
	mu         sync.Mutex
	slides, on int
}

// take notes the request for p when it is the step's.
func (r *reports) take(p string) bool {
	into, number := &r.slides, strings.TrimPrefix(p, slidesPath)
	if number == p {
		if into, number = &r.on, strings.TrimPrefix(p, slidePath); number == p {
			return false
		}
	}
	if v, err := strconv.Atoi(number); err == nil && v >= 0 {
		r.mu.Lock()
		*into = v
		r.mu.Unlock()
	}
	return true
}

func (r *reports) read() (slides, on int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.slides, r.on
}

// platform answers what the page asks of the platform's own address: what a
// capture reaches there, and a 404 saying why for the rest (#3074). A form's
// page or an endpoint named by its path alone, on the page's own origin, is
// answered the same.
func (j job) platform(ctx context.Context) func(*url.URL, bool, http.Header) (headless.File, bool) {
	return func(u *url.URL, own bool, header http.Header) (headless.File, bool) {
		if own && !j.routes.Reaches(u.Path) || !own && !j.routes.Owns(u) {
			return headless.File{}, false
		}
		return j.routes.ServeAs(ctx, u.RequestURI(), header, readerOrigin), true
	}
}

// readerOrigin is the origin a reader's browser sends for an asset: the
// portal reads one in a sandboxed frame, whose origin is opaque.
const readerOrigin = "null"

// picture is what was drawn, with the references that never loaded.
func picture(shot *headless.Shot, sc screen, undeclared []string) Picture {
	p := Picture{
		Width: shot.Width, Height: shot.Height, PageWidth: shot.PageWidth, PageHeight: shot.PageHeight,
		ScrollY: shot.ScrollY, Loaded: shot.Loaded, Accessibility: shot.Accessibility,
		Failed: []headless.FailedFile{}, Notes: []string{}, Image: shot.Image, ContentType: shot.ContentType,
	}
	for _, f := range shot.Failed {
		if !strings.HasPrefix(f.URL, slidesPath) && !strings.HasPrefix(f.URL, slidePath) {
			p.Failed = append(p.Failed, f)
		}
	}
	for _, ref := range undeclared {
		p.Failed = append(p.Failed, headless.FailedFile{URL: ref, Reason: "not declared"})
	}
	note := func(format string, args ...any) { p.Notes = append(p.Notes, fmt.Sprintf(format, args...)) }
	if p.WiderThanScreen = shot.PageWidth > sc.width; p.WiderThanScreen {
		note("The page is wider than the screen: it is %d px wide on a %d px screen.", shot.PageWidth, sc.width)
	}
	if n := len(p.Failed); n == 1 {
		note("1 file did not load.")
	} else if n > 1 {
		note("%d files did not load.", n)
	}
	if len(undeclared) > 0 {
		note("The asset names %d reference(s) it does not declare; declare each with references on save_asset or manage_asset update.", len(undeclared))
	}
	p.Notes = append(p.Notes, sitecapture.SettledNotes(shot)...)
	p.Notes = append(p.Notes, sitecapture.ReportNotes(shot)...)
	return p
}

// drawFailed is why a document was not drawn, as the caller reads it. The
// renderer's own words are for the log.
func drawFailed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "assets: an asset was not captured", "error", logsan.SanitizeForLog(err.Error()))
	if errors.Is(err, headless.ErrUnavailable) {
		return refused(noRenderer)
	}
	if asked, ok := errors.AsType[*headless.PageError](err); ok {
		return refused("%s", asked.Msg)
	}
	if ctx.Err() != nil {
		return refused("The asset did not finish drawing in %d seconds.", int((sitecapture.DrawTimeout+pictureTimeout)/time.Second))
	}
	return refused("The asset could not be drawn as a page.")
}
