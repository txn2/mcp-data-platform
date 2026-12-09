package headless

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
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

	keyExpression = "expression"
	keyWidth      = "width"
	keyHeight     = "height"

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
	// Status is what the page itself answered.
	Status int
	// Failed is each file the page asked for and did not get, at most
	// maxFailed of them, never nil.
	Failed []FailedFile
}

// FailedFile is a file a page asked for and did not get: a path on the page's
// own origin or a public URL, and the status or the reason.
type FailedFile struct {
	URL    string `json:"url" example:"/media/team.jpg"`
	Status int    `json:"status,omitempty" example:"404"`
	Reason string `json:"reason,omitempty" example:"refused"`
}

// Shot draws p as Render does, reporting the page beside its picture.
func (r *Renderer) Shot(ctx context.Context, p Page) (*Shot, error) {
	noted := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}}
	out := &Shot{ContentType: "image/" + formatPNG}
	img, err := r.drawNoting(ctx, p, noted, func(rs *render, ctx context.Context, session string) ([]byte, error) {
		return rs.shoot(ctx, session, out)
	})
	if err != nil {
		return nil, err
	}
	out.Image = img
	out.Status, out.Failed = noted.report()
	return out, nil
}

// measure is what a page reports of its own size. scrollWidth takes in
// anything that runs past the right edge.
const measure = `(function(){var d=document.documentElement,b=document.body||d;return [Math.max(d.scrollWidth,b.scrollWidth),Math.max(d.scrollHeight,b.scrollHeight)];})()`

// shoot measures the page and takes its picture.
func (rs *render) shoot(ctx context.Context, session string, out *Shot) ([]byte, error) {
	var res struct {
		Result struct {
			Value []float64 `json:"value"`
		} `json:"result"`
	}
	if err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{keyExpression: measure, "returnByValue": true}, &res); err != nil {
		return nil, err
	}
	if len(res.Result.Value) != 2 { //nolint:mnd // a width and a height
		return nil, errors.New("headless: the page did not report its size")
	}
	out.PageWidth, out.PageHeight = int(res.Result.Value[0]), int(res.Result.Value[1])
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
	img, err := rs.picture(ctx, session, out, formatPNG)
	if err != nil || len(img) <= maxPNG {
		return img, err
	}
	out.ContentType = "image/" + formatJPEG
	return rs.picture(ctx, session, out, formatJPEG)
}

// picture captures out's width and height of the page in format.
func (rs *render) picture(ctx context.Context, session string, out *Shot, format string) ([]byte, error) {
	params := map[string]any{
		"format": format, "captureBeyondViewport": out.Height > rs.page.Height,
		"clip": map[string]any{"x": 0, "y": 0, keyWidth: out.Width, keyHeight: out.Height, "scale": 1},
	}
	if format == formatJPEG {
		params["quality"] = jpegQuality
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
	url string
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
}

// asked notes a request the page made, host being the page's own.
func (d *drawn) asked(session string, p pausedRequest, host string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.frame == "" {
		d.frame = p.FrameID
	}
	shown := strings.TrimPrefix(p.Request.URL, "http://"+host)
	if len(shown) > maxFailedURL {
		shown = strings.ToValidUTF8(shown[:maxFailedURL], "") + "..."
	}
	d.asks[pausedAt{session, p.RequestID}] = ask{url: shown, page: p.ResourceType == "Document" && p.FrameID == d.frame}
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
	if a.page {
		d.status = status
		return
	}
	if reason == "" && status < http.StatusBadRequest || d.seen[a.url] || len(d.failed) >= maxFailed {
		return
	}
	d.seen[a.url] = true
	d.failed = append(d.failed, FailedFile{URL: a.url, Status: status, Reason: reason})
}

// report is the page's status and the files it did not get.
func (d *drawn) report() (int, []FailedFile) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status, d.failed
}
