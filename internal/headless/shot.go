package headless

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
	"github.com/txn2/mcp-data-platform/internal/headless/scaledown"
)

const (
	// maxFailed bounds the files a Shot lists as not loaded.
	maxFailed = 50
	// maxFailedURL bounds how much of a file's address it lists.
	maxFailedURL = 300
	// maxPNG is the largest PNG a Shot returns: a picture past it is taken as
	// a JPEG, which a reader's client accepts.
	maxPNG      = 2 << 20
	jpegQuality = 80

	keyExpression    = "expression"
	keyReturnByValue = "returnByValue"
	keyAwaitPromise  = "awaitPromise"
	keyErrorReason   = "errorReason"
	keyRequestID     = "requestId"
	keyWidth         = "width"
	keyHeight        = "height"

	formatPNG  = "png"
	formatJPEG = "jpeg"
)

// Shot is a page drawn to be looked at (#2949): its picture, and what the
// picture does not say.
type Shot struct {
	Image       []byte
	ContentType string
	// Width and Height are the picture's, in CSS pixels.
	Width, Height int
	// PageWidth and PageHeight are the whole page's.
	PageWidth, PageHeight int
	// Parts is each picture of a page asked for in parts (Page.PartHeight),
	// in order down the page: the first is the Shot's own picture, its Width
	// and Height with it. Nil for a page asked for as one picture.
	Parts []Part
	// Status is what the page itself answered.
	Status int
	// Failed is each file the page asked for and did not get, at most
	// maxFailed of them, never nil.
	Failed []FailedFile
	// ScrollX and ScrollY are where the page was scrolled to once its steps
	// were done, before it was put back (#3075): the page's top left corner
	// of its screen, in CSS pixels.
	ScrollX, ScrollY int
	// Blocked is each thing the page's own policy stopped, for a page that
	// asks (Page.ListBlocked); nil when it stopped nothing.
	Blocked []policynotes.Blocked
	// Loaded is every file the page loaded, for a page that asks
	// (Page.ListLoaded); nil otherwise.
	Loaded *Loaded
	// Accessibility is what the rule set found on the page, for a page that
	// asks (Page.Accessibility); nil otherwise.
	Accessibility *Accessibility
	// Places is what is on the page, for a page that asks (Page.Places).
	Places *Places
	// Shows is the part of the page the picture is of, in the page's CSS
	// pixels.
	Shows Rect
	// Unsettled is true for a page still busy when Page.SettleWithin passed,
	// taken as it stood then (#3112), and MapsUnfinished for one with a map
	// that was not drawn by then (#3729).
	Unsettled, MapsUnfinished bool
}

// Part is one picture of a page drawn as several.
type Part struct {
	Image       []byte
	ContentType string
	// Y is how far down the page the picture starts, and PageHeight how much
	// of the page it holds, in the page's CSS pixels; Width and Height are the
	// picture's own.
	Y, PageHeight int
	Width, Height int
}

// FailedFile is a file a page asked for and did not get: a path on the page's
// own origin or a public URL, and the status or the reason.
type FailedFile struct {
	URL    string `json:"url" example:"/media/team.jpg"`
	Status int    `json:"status,omitempty" example:"404"`
	Reason string `json:"reason,omitempty" example:"refused"`
}

// Shot draws p as Render does, reporting the page beside its picture. A page
// with a Scale below 1 is one screen, reduced as Render reduces it.
func (r *Renderer) Shot(ctx context.Context, p Page) (*Shot, error) {
	noted := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}}
	if p.ListLoaded {
		noted.loaded, noted.loadedSeen = &Loaded{Files: []LoadedFile{}, Images: []ChosenImage{}}, map[string]bool{}
	}
	out := &Shot{ContentType: "image/" + formatPNG}
	img, err := r.drawNoting(ctx, p, noted, func(rs *render, ctx context.Context, session string) ([]byte, error) {
		rs.page.at(StagePicture)
		out.Unsettled, out.MapsUnfinished = rs.unsettled, rs.mapsUnfinished
		img, err := rs.shoot(ctx, session, out)
		if err != nil {
			return nil, err
		}
		// What the page is asked from here on is not its own doing.
		rs.policy.Close()
		out.Blocked = rs.policy.Report()
		return img, rs.report(ctx, session, out)
	})
	if err != nil {
		return nil, err
	}
	if p.Scale > 0 && p.Scale < 1 {
		if img, err = scaledown.PNG(img, p.Width, p.Height, p.Scale); err != nil {
			return nil, fmt.Errorf("headless: reducing the picture: %w", err)
		}
		out.ContentType = "image/" + formatPNG
	}
	out.Image = img
	out.Status, out.Failed = noted.report()
	out.Loaded = noted.loadedReport(out.Loaded)
	return out, nil
}

// report adds what the page asked to be told beside its picture, once the
// picture is taken: the images on the screen and the file each chose, and
// what the accessibility rules found. The rules run after the picture, so
// nothing they do to the page is in it.
func (rs *render) report(ctx context.Context, session string, out *Shot) error {
	if rs.page.ListLoaded {
		out.Loaded = &Loaded{Images: []ChosenImage{}}
		if err := rs.readChosen(ctx, session, out.Loaded); err != nil {
			return err
		}
	}
	if rs.page.Accessibility {
		rs.page.at(StageAccessibility)
		out.Accessibility = rs.checkAccessibility(ctx, session)
	}
	if rs.page.Places {
		out.Places = rs.readPlaces(ctx, session, out.Accessibility)
	}
	return nil
}

// measure is what a page reports of its own size. scrollWidth takes in
// anything that runs past the right edge.
const measure = `(function(){var d=document.documentElement,b=document.body||d;return [Math.max(d.scrollWidth,b.scrollWidth),Math.max(d.scrollHeight,b.scrollHeight)];})()`

// scrolled is what a page reports of how far it is scrolled: the place in the
// page of the top left corner of what its screen shows.
const scrolled = `(function(){var v=window.visualViewport;return v?[v.pageLeft,v.pageTop]:[scrollX,scrollY];})()`

// pair evaluates expr in the page as two numbers.
func (rs *render) pair(ctx context.Context, session, expr, what string) (x, y float64, err error) {
	var res struct {
		Result struct {
			Value []float64 `json:"value"`
		} `json:"result"`
	}
	if err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{keyExpression: expr, keyReturnByValue: true}, &res); err != nil {
		return 0, 0, err
	}
	if len(res.Result.Value) != 2 { // the two numbers asked for
		return 0, 0, errors.New("headless: the page did not report " + what)
	}
	return res.Result.Value[0], res.Result.Value[1], nil
}

// shoot measures the page and takes its picture.
func (rs *render) shoot(ctx context.Context, session string, out *Shot) ([]byte, error) {
	width, height, err := rs.pair(ctx, session, measure, "its size")
	if err != nil {
		return nil, err
	}
	out.PageWidth, out.PageHeight = int(width), int(height)
	if out.ScrollX, out.ScrollY, err = rs.stepsLeft(ctx, session); err != nil {
		return nil, err
	}
	out.Width, out.Height = rs.page.Width, rs.page.Height
	if rs.page.FullHeight > out.Height {
		out.Height = max(out.Height, min(out.PageHeight, rs.page.FullHeight))
	}
	// A phone shows a page wider than itself reduced to fit. The picture is
	// the page's left edge at full size, so what runs off it is cut off.
	if rs.page.Phone {
		if err := rs.c.call(ctx, session, "Emulation.setPageScaleFactor", map[string]any{"pageScaleFactor": 1}, nil); err != nil {
			return nil, err
		}
	}
	f, err := rs.framing(ctx, session, out)
	if err != nil {
		return nil, err
	}
	if rs.page.inParts() {
		return rs.shootParts(ctx, session, f, out)
	}
	img, contentType, err := rs.bounded(ctx, session, f)
	out.ContentType = contentType
	return img, err
}

// inParts reports whether a page is taken as several pictures when it is
// longer than one holds: a clip is one picture whatever its size.
func (p Page) inParts() bool {
	return p.PartHeight > 0 && p.FullHeight > 0 && p.Clip == nil && p.ClipSelector == ""
}

// shootParts takes f in parts of at most PartHeight, each starting where the
// one before it ends, so together they hold f with no gap.
func (rs *render) shootParts(ctx context.Context, session string, f frame, out *Shot) ([]byte, error) {
	whole := int(math.Round(f.clip.Height))
	for y := 0; y < whole; y += rs.page.PartHeight {
		part := f
		part.clip.Y, part.clip.Height = float64(y), float64(min(rs.page.PartHeight, whole-y))
		part.beyond = f.beyond || y > 0
		img, contentType, err := rs.bounded(ctx, session, part)
		if err != nil {
			return nil, err
		}
		w, h := part.size()
		out.Parts = append(out.Parts, Part{Image: img, ContentType: contentType, Y: y, PageHeight: int(part.clip.Height), Width: w, Height: h})
	}
	if len(out.Parts) == 0 {
		return nil, errors.New("headless: the page has no height to draw")
	}
	first := out.Parts[0]
	out.ContentType, out.Width, out.Height = first.ContentType, first.Width, first.Height
	return first.Image, nil
}

// bounded is f's picture in the page's format, and its content type. A PNG
// larger than a reader's client accepts is taken again as a JPEG.
func (rs *render) bounded(ctx context.Context, session string, f frame) (img []byte, contentType string, err error) {
	format := rs.page.format()
	img, err = rs.picture(ctx, session, f, format)
	if err != nil || format != formatPNG || len(img) <= maxPNG {
		return img, "image/" + format, err
	}
	img, err = rs.picture(ctx, session, f, formatJPEG)
	return img, "image/" + formatJPEG, err
}

// frame is the part of a page a picture is taken of, in CSS pixels, and the
// image pixels per CSS pixel it is taken at.
type frame struct {
	clip   Rect
	scale  float64
	beyond bool
}

// size is the picture's width and height in pixels.
func (f frame) size() (width, height int) {
	return int(math.Round(f.clip.Width * f.scale)), int(math.Round(f.clip.Height * f.scale))
}

// framing is the part of the page the picture is of: the screen as the page
// shows it, or from the page's top as much as FullHeight asks, or an element or
// a region (#3029), at the scale OutputWidth asks for. out's Width and Height
// become the picture's.
func (rs *render) framing(ctx context.Context, session string, out *Shot) (frame, error) {
	f := frame{clip: Rect{Width: float64(out.Width), Height: float64(out.Height)}, scale: 1, beyond: out.Height > rs.page.Height}
	switch {
	case rs.page.ClipSelector != "":
		r, err := rs.elementRect(ctx, session, rs.page.ClipSelector)
		if err != nil {
			return frame{}, err
		}
		f.clip, f.beyond = r, true
	case rs.page.Clip != nil:
		f.clip, f.beyond = *rs.page.Clip, true
	default:
		// An address's fragment scrolls the page (#3034), and what a screen
		// shows is then not the page's top. A picture of the whole page is
		// still taken from there, which a scrolled page's screen is beyond.
		x, y, err := rs.pair(ctx, session, scrolled, "how far it is scrolled")
		if err != nil {
			return frame{}, err
		}
		if rs.page.FullHeight > rs.page.Height {
			f.beyond = f.beyond || x > 0 || y > 0
		} else {
			f.clip.X, f.clip.Y = max(x, 0), max(y, 0)
		}
	}
	if rs.page.OutputWidth > 0 && f.clip.Width > 0 {
		f.scale = float64(rs.page.OutputWidth) / f.clip.Width
		f.beyond = true
	}
	out.Width, out.Height = f.size()
	out.Shows = f.clip
	return f, nil
}

// format is the picture format a page asks for, png when it names none.
func (p Page) format() string {
	switch p.Format {
	case formatJPEG, FormatWebP:
		return p.Format
	}
	return formatPNG
}

// picture captures f of the page in format.
func (rs *render) picture(ctx context.Context, session string, f frame, format string) ([]byte, error) {
	params := map[string]any{
		"format": format, "captureBeyondViewport": f.beyond,
		"clip": map[string]any{"x": f.clip.X, "y": f.clip.Y, keyWidth: f.clip.Width, keyHeight: f.clip.Height, "scale": f.scale},
	}
	if format != formatPNG {
		params["quality"] = rs.page.quality()
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := rs.c.call(ctx, session, "Page.captureScreenshot", params, &shot); err != nil {
		return nil, err
	}
	img, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return nil, fmt.Errorf("headless: decoding the picture: %w", err)
	}
	if len(img) == 0 {
		return nil, errors.New("headless: the renderer returned an empty picture")
	}
	return img, nil
}

// address is the path and query the page is loaded at.
func (p Page) address() string {
	if p.Address == "" {
		return "/"
	}
	return p.Address
}

// target is what Files is asked for u with: its path, and for a page loaded at
// an address, its query as well.
func (p Page) target(u *url.URL) string {
	if p.Address == "" {
		return u.Path
	}
	return u.RequestURI()
}

// ask is one request a page made.
type ask struct {
	// url is the address as the answer lists it, failed or loaded: no query
	// value and no reference or signed address's token (ListedURL, #3075).
	url string
	// key is the address as requested, which tells two requests apart when
	// their listed addresses are the same: the same path with other query
	// values is another file, and another failure.
	key string
	// preflight is true for what the browser asks before a request, which is
	// no file the page loaded.
	preflight bool
	// page is true for the page itself.
	page bool
}

// drawn is what a page's requests were answered with. A nil one notes
// nothing.
type drawn struct {
	mu   sync.Mutex
	asks map[pausedAt]ask
	// frame is the frame the page itself loads in, which made the first
	// request.
	frame  string
	status int
	seen   map[string]bool
	failed []FailedFile
	// loaded is every file the page loaded, nil for a page that did not ask
	// (#3075); loadedSeen is each address it holds.
	loaded     *Loaded
	loadedSeen map[string]bool
}

// typePolicyReport is the ResourceType of what the browser sends to the
// address a page's policy names for reports of what it stopped.
const typePolicyReport = "CSPViolationReport"

// asked notes a request the page made, host being the page's own. A report of
// what the page's policy stopped is the browser's, and no file of the page's
// (#3743).
func (d *drawn) asked(session string, p pausedRequest, host string) {
	if d == nil || p.ResourceType == typePolicyReport {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.frame == "" {
		d.frame = p.FrameID
	}
	a := ask{url: ListedURL(p.Request.URL, host), key: p.Request.URL, preflight: p.preflight(), page: p.ResourceType == typeDocument && p.FrameID == d.frame}
	d.asks[pausedAt{session, p.RequestID}] = a
}

// answered notes what a request was answered with: a status, or why it got
// none.
func (d *drawn) answered(session, requestID string, status int, reason string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	at := pausedAt{session, requestID}
	a, ok := d.asks[at]
	if !ok {
		return
	}
	delete(d.asks, at)
	if status > 0 && !a.preflight {
		d.load(a.url, status)
	}
	if a.page {
		d.status = status
		return
	}
	if reason == "" && status < http.StatusBadRequest || d.seen[a.key] || len(d.failed) >= maxFailed {
		return
	}
	d.seen[a.key] = true
	d.failed = append(d.failed, FailedFile{URL: a.url, Status: status, Reason: reason})
}

// ownPath is a URL of the page's own origin as its path and query, and any
// other URL whole. The page is loaded over https (#3028); a page that names
// its own host over http is answered from the same files, and listed the same
// way.
func ownPath(raw, host string) string {
	for _, scheme := range []string{pageScheme, "http://"} {
		if rest, ok := strings.CutPrefix(raw, scheme+host); ok {
			return rest
		}
	}
	return raw
}

// loadedReport is the files the page loaded, with the images on its screen
// that chose's list carries, nil for a page that did not ask.
func (d *drawn) loadedReport(chose *Loaded) *Loaded {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.loaded == nil {
		return nil
	}
	out := *d.loaded
	out.Files = append([]LoadedFile{}, d.loaded.Files...)
	if chose != nil {
		out.Images, out.ImagesTotal = chose.Images, chose.ImagesTotal
	}
	return &out
}

// report is the page's status and the files it did not get.
func (d *drawn) report() (int, []FailedFile) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status, d.failed
}
