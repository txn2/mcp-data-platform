// Package headless draws a document in a headless Chrome the platform reaches
// over the DevTools protocol, with the browser cut off from the network: every
// request the document makes is answered by the platform itself.
//
// A document saved to the platform is written by a person and runs inside the
// network perimeter when it is drawn here, so what it can reach is the whole
// question. Three layers stand between a document and the network, and each
// was shown to hold on its own against a renderer with the browser's own
// private-network protection switched off (see the integration tests):
//
//   - Every render runs in its own browser context whose proxy is a dead
//     address. Traffic the platform does not answer -- a WebSocket, anything a
//     worker the platform could not arm tries -- goes to that proxy and fails.
//     Loopback is not exempt, so a document cannot reach the renderer's own
//     DevTools port or the platform beside it.
//   - The page is armed before it navigates: every request it, its frames and
//     its workers make is paused and answered here. Files the page needs are
//     served from the platform's own copies; a public URL is fetched by the
//     platform through a guarded client that refuses internal addresses; the
//     rest are refused.
//   - The WebSocket, WebTransport and WebRTC constructors are removed from
//     every page, frame and worker before its first instruction runs.
//
// Network.setBlockedURLs is deliberately not used: it does not stop a
// WebSocket, and a block that does not block is worse than none.
package headless

import (
	"context"
	"crypto/rand"
	_ "embed" // the frame pacer
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/txn2/mcp-data-platform/internal/headless/axe"
	"github.com/txn2/mcp-data-platform/internal/headless/pagemaps"
	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
	"github.com/txn2/mcp-data-platform/internal/headless/scaledown"
	"github.com/txn2/mcp-data-platform/internal/outbound"
)

const (
	// deadProxy is the proxy every render's browser context uses. Nothing
	// listens there; traffic the platform does not answer fails at it.
	deadProxy = "http://127.0.0.1:1"
	// noBypass removes the browser's implicit loopback exemption, so the dead
	// proxy covers the renderer's own ports and the platform beside it too.
	noBypass = "<-loopback>"

	// originSuffix is the reserved name every render's origin sits under.
	// .invalid never resolves (RFC 2606), so a request that somehow escaped
	// interception could not reach a real host by this name.
	originSuffix = ".render.invalid"

	// publicFetchTimeout bounds one public resource a document names.
	publicFetchTimeout = 15 * time.Second
	// disposeTimeout bounds tearing a render down after its own deadline has
	// already passed.
	disposeTimeout = 5 * time.Second
)

// scrub removes the constructors that open a connection the platform cannot
// intercept. It is defined non-configurable so the document cannot put them
// back. It also refuses a service worker: the page's origin is https (#3028),
// where a worker could otherwise be registered, and a worker's own script is
// fetched outside the page, so its registration would never settle. A page
// sees the refusal a browser gives where service workers are switched off.
const scrub = `(()=>{for(const k of ["WebSocket","WebSocketStream","WebTransport","RTCPeerConnection","webkitRTCPeerConnection","RTCDataChannel"]){try{Object.defineProperty(globalThis,k,{value:undefined,configurable:false,writable:false})}catch(e){}}` +
	`try{if(globalThis.ServiceWorkerContainer){Object.defineProperty(ServiceWorkerContainer.prototype,"register",{value:function(){return Promise.reject(new DOMException("Service workers do not run while a page is captured.","SecurityError"))},configurable:false,writable:false})}}catch(e){}})();`

// step is one command issued while arming a session.
type step struct {
	method string
	params any
}

// fetchAll pauses every request a session makes.
var fetchAll = step{"Fetch.enable", map[string]any{"patterns": []map[string]string{{"urlPattern": "*"}}}}

// scrubOnNewDocument runs the scrub in every document a frame loads, before
// the document's own scripts.
var scrubOnNewDocument = step{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": scrub}}

// pauseChildren holds every frame and worker a session starts until it is
// armed.
var pauseChildren = step{"Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}}

// freezeAnimations stops the animation timeline of every document a frame
// loads. A tile is one picture, and a page whose infinite CSS animation is
// painted in software never goes idle: it held the renderer at its CPU limit
// for hours and starved its DevTools endpoint (#1868). The animations are put
// where a picture wants them before the capture, by snapAnimations.
var freezeAnimations = []step{
	{"Animation.enable", nil},
	{"Animation.setPlaybackRate", map[string]any{"playbackRate": 0}},
}

// snapAnimations is evaluated in every frame before the capture: an animation
// that ends is shown ended, and one that never does is removed, which shows
// the element as it is styled without it. With the timeline stopped each stays
// where it is put.
//
// An SVG's SMIL animations are not in getAnimations, and the stopped timeline
// does not hold them (#3112): each SVG's are paused at their start, so the
// picture is the same each time it is taken.
//
// One put at its end can start another, as the color of an element does that of
// what is inside it, so they are looked at again until none is left, at most
// ten times (#3765).
const snapAnimations = `(()=>{for(let i=0;i<10;i++){const left=document.getAnimations().filter(a=>a.playState!=="finished");if(!left.length)break;` +
	`for(const a of left){try{const t=a.effect&&a.effect.getComputedTiming();if(t&&Number.isFinite(t.endTime)){a.currentTime=t.endTime}else{a.cancel()}}catch(e){}}}` +
	`for(const s of document.getElementsByTagName("svg")){try{if(s.pauseAnimations){s.pauseAnimations();s.setCurrentTime(0)}}catch(e){}}})()`

// snapWorld names the isolated world snapAnimations runs in, which reaches a
// sandboxed frame's animations the page's own world cannot.
const snapWorld = "tile-snap"

// File is one same-origin file a page loads. Status and Header are the
// response a route gave beyond its body: a 206 with its Content-Range for a
// ranged read, and the CORS headers a read from a sandboxed frame, whose
// origin is opaque, is checked against. A zero Status is 200.
type File struct {
	Body        []byte
	ContentType string
	Status      int
	Header      map[string]string
	// Reason, on a File that failed, is why: what a Shot lists beside its
	// status (#3070). The page itself never reads it.
	Reason string
}

// Page is one document to draw and everything it may load from its own
// origin.
type Page struct {
	// Document is served as the page itself.
	Document []byte
	// Address, when set, is the path and query the page is loaded at, "/blog/?p=2"
	// (#2949): Document is not read, and Files answers the page as it answers
	// every other request of the page's origin, given its path and query.
	Address string
	// Phone lays the page out as a phone does: a page with no viewport of its
	// own is laid out wide and shown small.
	Phone bool
	// FullHeight, when set, is the most CSS pixels down a Shot captures of a
	// page taller than its viewport.
	FullHeight int
	// PartHeight, when set with FullHeight, is the most CSS pixels one picture
	// holds: a page longer than it is taken as several, each starting where
	// the one before it ends (#3066).
	PartHeight int
	// Files answers a request for a path on the page's own origin, given the
	// request's headers. A path it does not know is answered 404, which is
	// what the document would see from a real server.
	Files func(path string, header http.Header) (File, bool)
	// Substitute, when set, answers a request on any origin before Files and
	// the public fetch are asked: a page's frame the platform draws in place
	// of loading it, such as an embedded form whose own page would run the
	// form's script (#2431). own reports whether u is on the page's own
	// origin, and header is the request's headers as the page sent them. It
	// is never asked for the document itself, and only for a read.
	Substitute func(u *url.URL, own bool, header http.Header) (File, bool)
	// Ready is a JavaScript expression evaluating to a Promise that resolves
	// to "" once the page is drawn, or to the reason it cannot be. It can be
	// evaluated before the document is parsed: one that reads what the
	// document holds is wrapped in AfterLoad.
	Ready string
	// Width and Height are the page's viewport in CSS pixels.
	Width, Height int
	// Scale is image pixels per CSS pixel: 400x300 at 2 is an 800x600 PNG,
	// 1280x960 at 0.625 is one too. Above 1 the page is painted at that pixel
	// density; below 1 it is painted at full size and reduced with a
	// resampling filter, because a browser painting a page at a fraction of
	// its size draws text a few pixels tall and illegible (#1789). Zero is 1.
	Scale float64
	// Dark emulates a reader who prefers a dark color scheme.
	Dark bool
	// Transparent captures the page with no default background, so whatever
	// the document leaves unpainted is transparent in the PNG (#1991).
	Transparent bool
	// RequireSubresources fails the render with ErrIncomplete when a public
	// stylesheet or script the document named could not be fetched -- the
	// network failed, or its server answered 429 or 5xx -- instead of
	// capturing a page drawn without it (#2122). A file its server says does
	// not exist is the document's own, and is drawn without. A file of the
	// page's own origin that Files answers with a 5xx fails it the same way,
	// whatever its type (#2218).
	RequireSubresources bool
	// Quiet, when set, is how long the page must go with no request
	// outstanding before it is read as settled: a page that draws itself from
	// data it fetches after it loads -- a module application, a page reading a
	// JSON file -- has drawn nothing at its load event. The page is waited on
	// for quiet before and after Ready, at most QuietMax each time, and then
	// captured as it stands; a page that never goes quiet (a poll, a stream)
	// is not failed for it.
	Quiet    time.Duration
	QuietMax time.Duration
	// Maps has the page waited on until every map on it is drawn (#3729), after
	// the page reports itself ready and again after its Steps, within
	// SettleWithin.
	Maps bool

	// Steps are done on the page, in order, once it is drawn and before its
	// picture is taken (#3029). Only a Shot takes them.
	Steps []Step
	// ClipSelector crops a Shot's picture to the first element matching this
	// CSS selector; Clip crops it to a region of the page. At most one is set.
	ClipSelector string
	Clip         *Rect
	// OutputWidth, when set, is the width of a Shot's picture in pixels: the
	// picture is scaled to it, keeping its proportions.
	OutputWidth int
	// Format is the picture's format, png (the default), jpeg or webp, and
	// Quality is a lossy format's, 1 to 100 (80 when zero). A Render below
	// scale 1 is a png whatever is asked.
	Format  string
	Quality int
	// KeepScroll draws a Shot's screen where the page is once its Steps are
	// done, in place of where it was before them (#3075).
	KeepScroll bool
	// ListLoaded has a Shot list every file the page loaded and the file each
	// image on the screen chose (#3075).
	ListLoaded bool
	// ListBlocked has a Shot list what the page's own Content-Security-Policy
	// stopped (#3743).
	ListBlocked bool
	// Accessibility has a Shot run the accessibility rule set on the page,
	// once its picture is taken (#3076).
	Accessibility bool
	// Places has a Shot list what is on the page and where (#3385).
	Places bool
	// Stage, when set, is told what a Shot does as it gets there: one of the
	// Stage constants.
	Stage func(stage string)

	// Host, when set, is the host (with its port, if it has one) the page is
	// loaded at over https in place of a fresh host of the renderer's own
	// (#3126): a site environment's own address, so the page's location,
	// document.domain and relative addresses are a visitor's there. Nothing is
	// fetched from it: every request to it is answered by Files, as the
	// renderer's own host is, and the dead proxy refuses what is not.
	Host string
	// SettleWithin, when set, bounds the wait for the page to settle: its
	// readiness and quiet (#3112). A page still busy then is taken as it
	// stands, and a Shot reports it as not settled, in place of failing at the
	// render's own deadline with no picture. Zero waits until ctx ends.
	SettleWithin time.Duration
	// Preflight, when set, is asked to answer what a browser asks another
	// origin before a request of the page's (#3186); ok false refuses it. It
	// changes nothing; the write it is asked for is refused.
	Preflight func(u *url.URL, header http.Header) (File, bool)
	// Stays, when set, reports whether an address on another host that the
	// page itself goes to, by a redirect or its own script, is still the page.
	// One that is not is never loaded, and ends the render with ErrLeft
	// (#3706). A frame inside the page is not asked about.
	Stays func(u *url.URL) bool
}

// What a Shot does, in its order, after the page has loaded.
const (
	StageSteps         = "steps"
	StagePicture       = "picture"
	StageAccessibility = "accessibility"
)

func (p Page) at(stage string) {
	if p.Stage != nil {
		p.Stage(stage)
	}
}

// ErrIncomplete marks a render whose document named a public file it needs
// and the platform could not get it. The document is not at fault and the
// renderer is up, so a caller tries the document again later rather than
// recording it as not drawable.
var ErrIncomplete = errors.New("a file the document needs could not be fetched")

// ErrLeft marks a page that went to an address Page.Stays does not accept.
var ErrLeft = errors.New("the page goes to another website")

// Renderer draws pages in the headless Chrome at endpoint.
type Renderer struct {
	endpoint string
	public   *http.Client
	// cache keeps the public responses documents fetched, for the renders
	// after them (#2122).
	cache *publicCache
	// answers holds answerBudget across every render this renderer runs,
	// made on first use (#2721).
	answersOnce sync.Once
	answers     *semaphore.Weighted
	// local reaches the renderer itself: its discovery document and the
	// DevTools socket, on the outbound chain (#1895).
	local *http.Client

	// withoutProxy and withoutScrub switch a layer off. They exist so the
	// integration tests can show each remaining layer holds on its own; the
	// zero value, which is all New returns, has every layer on.
	withoutProxy bool
	withoutScrub bool
}

// New returns a renderer for the browser at endpoint, the renderer's DevTools
// address (http://127.0.0.1:9222 or ws://127.0.0.1:9222). public fetches the
// public URLs a document names and must refuse internal addresses; nil refuses
// every URL outside the page's own origin.
func New(endpoint string, public *http.Client) *Renderer {
	return &Renderer{
		endpoint: endpoint,
		public:   public,
		cache:    newPublicCache(),
		local:    outbound.NewClient(outbound.Options{Kind: outbound.KindRenderer, CheckRedirect: outbound.FollowRedirects}),
	}
}

// Ping reports whether the renderer answers, without drawing anything: a
// caller holding work checks it once rather than claiming work it cannot do.
func (r *Renderer) Ping(ctx context.Context) error {
	_, err := browserSocket(ctx, r.local, r.endpoint)
	return err
}

// render is one Render call: its connection, the sessions it owns, and the
// origin its page is served at.
type render struct {
	r    *Renderer
	page Page
	c    *conn
	host string

	mu       sync.Mutex
	sessions map[string]bool
	// frames are the sessions that hold documents -- the page and each frame
	// it started in its own process -- as against workers.
	frames []string
	armErr error
	// missing is each needed public file that did not arrive, for a page
	// that requires them.
	missing []string
	// drawn is what a Shot reports of the page's requests, nil for a Render,
	// and policy what it reports of the page's own policy, nil for a page that
	// does not ask.
	drawn  *drawn
	policy *policynotes.Notes
	// outstanding counts the paused requests not yet answered, and lastSeen
	// is when one was last paused or answered: what Quiet is read from.
	outstanding int
	lastSeen    time.Time
	// changed is signaled whenever a request starts or is answered, so a
	// quiet wait wakes on the change rather than polling for it.
	changed chan struct{}
	// left is where the page's steps left it scrolled, nil before any ran.
	left *[2]float64
	// unsettled is true for a page taken as it stood when SettleWithin
	// passed (#3112), at settleBy, and mapsUnfinished for one with a map that
	// was not drawn by then (#3729).
	unsettled      bool
	settleBy       time.Time
	mapsUnfinished bool
	// mainFrame is the frame the page itself loads in, which makes the first
	// request, and gone is true once it went where Page.Stays does not accept.
	mainFrame string
	gone      bool
}

// Render draws p and returns the screenshot as a PNG.
//
// It returns when the page reports itself ready or ctx ends. A page whose
// script never lets it settle is abandoned at ctx's deadline, and its browser
// context -- with every frame and worker in it -- is disposed either way. A
// renderer that does not confirm the disposal fails the render as
// unavailable, so a caller does not draw the next page in a browser still
// busy with this one (#1868).
func (r *Renderer) Render(ctx context.Context, p Page) (png []byte, err error) {
	return r.draw(ctx, p, (*render).screenshot)
}

// PrintPDF loads p as Render does and prints it to PDF, with its backgrounds
// and at the page size its own @page rule declares (#1983). The page is
// printed as it stands once it reports itself ready, so a document that lays
// itself out for print -- a slide deck in its print view -- decides what each
// page holds.
func (r *Renderer) PrintPDF(ctx context.Context, p Page) (pdf []byte, err error) {
	return r.draw(ctx, p, (*render).printPDF)
}

// draw is one render from dial to teardown, ending in capture.
func (r *Renderer) draw(ctx context.Context, p Page, capture func(*render, context.Context, string) ([]byte, error)) ([]byte, error) {
	return r.drawNoting(ctx, p, nil, capture)
}

// drawNoting is draw, noting what the page's requests were answered with in
// noted when it is set.
func (r *Renderer) drawNoting(ctx context.Context, p Page, noted *drawn, capture func(*render, context.Context, string) ([]byte, error)) (out []byte, err error) {
	rs := &render{r: r, page: p, host: pageHost(p), sessions: map[string]bool{}, changed: make(chan struct{}, 1), drawn: noted}
	if p.ListBlocked {
		rs.policy = policynotes.New(func(raw string) string { return axe.Plain(ListedURL(raw, rs.host), maxFailedURL) })
	}
	c, err := dial(ctx, r.local, r.endpoint, rs.receive)
	if err != nil {
		return nil, err
	}
	defer c.close()
	rs.c = c

	var bc struct {
		BrowserContextID string `json:"browserContextId"`
	}
	contextParams := map[string]any{"disposeOnDetach": true, "proxyServer": deadProxy, "proxyBypassList": noBypass}
	if r.withoutProxy {
		contextParams = map[string]any{"disposeOnDetach": true}
	}
	if err := c.call(ctx, "", "Target.createBrowserContext", contextParams, &bc); err != nil {
		return nil, err
	}
	defer func() { out, err = afterTeardown(out, err, rs.dispose(ctx, bc.BrowserContextID)) }()

	session, err := rs.openPage(ctx, bc.BrowserContextID)
	if err != nil {
		return nil, err
	}
	if err := rs.arrive(ctx, session); err != nil {
		return nil, err
	}
	rs.snap(ctx)
	if rs.unsettled {
		rs.stopFrames(ctx, session)
	}
	return capture(rs, ctx, session)
}

// originHost is a fresh, unguessable host for one render's page, so no two
// renders -- and no document naming another -- share an origin.
func originHost() string {
	return "t-" + strings.ToLower(rand.Text()) + originSuffix
}

// pageHost is the host p is loaded at: its own Host when that is a host and
// nothing else, otherwise a fresh one of the renderer's own.
func pageHost(p Page) string {
	if p.Host == "" {
		return originHost()
	}
	u, err := url.Parse(pageScheme + p.Host)
	if err != nil || u.Host != p.Host || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return originHost()
	}
	return strings.ToLower(p.Host)
}

// openPage creates the page in its browser context and arms it before it
// loads anything: interception, the constructor scrub, the viewport and color
// scheme, and the pause that lets each child be armed the same way.
func (rs *render) openPage(ctx context.Context, browserContext string) (string, error) {
	var tgt struct {
		TargetID string `json:"targetId"`
	}
	if err := rs.c.call(ctx, "", "Target.createTarget", map[string]any{
		"url": "about:blank", "browserContextId": browserContext,
	}, &tgt); err != nil {
		return "", err
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := rs.c.call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": tgt.TargetID, "flatten": true,
	}, &att); err != nil {
		return "", err
	}
	rs.own(att.SessionID)
	rs.addFrame(att.SessionID)

	scheme := "light"
	if rs.page.Dark {
		scheme = "dark"
	}
	steps := []step{
		fetchAll,
		{"Page.enable", nil},
		rs.scrubStep(scrubOnNewDocument),
		trackMaps,
		paceFrames,
		freezeAnimations[0],
		freezeAnimations[1],
		{"Emulation.setDeviceMetricsOverride", map[string]any{
			keyWidth: rs.page.Width, keyHeight: rs.page.Height, "deviceScaleFactor": scaledown.Density(rs.page.Scale), "mobile": rs.page.Phone,
		}},
		// A document that honors reduced motion draws its settled state
		// without being frozen into it.
		{"Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{
				{"name": "prefers-color-scheme", "value": scheme},
				{"name": "prefers-reduced-motion", "value": "reduce"},
			},
		}},
		// A document taller than the viewport would otherwise put a scrollbar
		// in the picture, the frame's and the page's alike.
		{"Emulation.setScrollbarsHidden", map[string]any{"hidden": true}},
		pauseChildren,
	}
	if rs.page.Transparent {
		steps = append(steps, step{"Emulation.setDefaultBackgroundColorOverride", map[string]any{
			"color": map[string]int{"r": 0, "g": 0, "b": 0, "a": 0},
		}})
	}
	for _, s := range steps {
		if err := rs.c.call(ctx, att.SessionID, s.method, s.params, nil); err != nil {
			return "", err
		}
	}
	rs.watchPolicy(ctx, att.SessionID)
	return att.SessionID, nil
}

// drawnWhole reports a page drawn with a part missing -- a child that could
// not be armed, a public file it needs -- and then takes the page's steps.
func (rs *render) drawnWhole(ctx context.Context, session string) error {
	if err := rs.failedArming(); err != nil {
		return err
	}
	if err := rs.missingFiles(); err != nil {
		return err
	}
	return rs.runSteps(ctx, session)
}

// pageScheme is the scheme the page is loaded at. Its origin is https so the
// page runs in a secure context, as it does for every visitor (#3028): Web
// Crypto, the clipboard and the other secure-context features are there. No
// connection is made for it -- every request is answered here, and the dead
// proxy refuses whatever is not -- and the browser context, with any service
// worker or storage the page leaves, is disposed of with the render.
const pageScheme = schemeHTTPS + "://"

// navigate loads the page at its origin.
func (rs *render) navigate(ctx context.Context, session string) error {
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := rs.c.call(ctx, session, "Page.navigate", map[string]any{"url": pageScheme + rs.host + rs.page.address()}, &nav); err != nil {
		return err
	}
	if nav.ErrorText != "" {
		return fmt.Errorf("headless: the page did not load: %s", nav.ErrorText)
	}
	return nil
}

// arrive loads the page and waits until it is drawn. A page that went to
// another website fails with ErrLeft, whatever that did to the wait.
func (rs *render) arrive(ctx context.Context, session string) error {
	err := rs.navigate(ctx, session)
	if err == nil {
		err = rs.settleWithin(ctx, session)
	}
	if err == nil {
		err = rs.drawnWhole(ctx, session)
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.gone {
		return ErrLeft
	}
	return err
}

// settle waits for the page to be drawn: its readiness promise, and for a
// page that sets Quiet, a quiet network before it and after it, since the
// data a page fetched can bring images the promise must wait on in turn. The
// page's maps are waited for last.
func (rs *render) settle(ctx context.Context, session string) error {
	if rs.page.Quiet > 0 {
		rs.awaitQuiet(ctx, rs.page.Quiet, rs.page.QuietMax)
	}
	if err := rs.awaitReady(ctx, session); err != nil {
		return err
	}
	if rs.page.Quiet > 0 {
		rs.awaitQuiet(ctx, rs.page.Quiet, rs.page.QuietMax)
		if err := rs.awaitReady(ctx, session); err != nil {
			return err
		}
	}
	return rs.awaitMaps(ctx)
}

// trackMaps runs the map tracker in every document a frame loads.
var trackMaps = step{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": pagemaps.Tracker}}

// framePace holds a page that draws with WebGL to the pace of the renderer
// (#3751). Without it a map that moves hands over frames faster than they are
// drawn in software, and the picture waits behind all of them: 8 seconds for a
// map that flew for two, on 2 CPUs, in place of a fraction of one.
//
//go:embed framepace.js
var framePace string

// paceFrames runs framePace in every document a frame loads.
var paceFrames = step{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": framePace}}

// awaitMaps waits until every map on the page is drawn, for a page that asks
// (Page.Maps).
func (rs *render) awaitMaps(ctx context.Context) error {
	if !rs.page.Maps {
		return nil
	}
	return pagemaps.Await(ctx, pagemaps.Page{Count: rs.countInFrames, Rest: rs.awaitQuiet})
}

// countInFrames evaluates expr in every document the page holds in a process
// of its own, and adds up what each answers. A frame that has gone holds
// nothing.
func (rs *render) countInFrames(ctx context.Context, expr string) (int, error) {
	total := 0
	for _, session := range rs.frameSessions() {
		var res struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{keyExpression: expr, keyAwaitPromise: true, keyReturnByValue: true}, &res)
		if _, gone := errors.AsType[*protocolError](err); err != nil && !gone {
			return 0, err
		}
		if n, ok := res.Result.Value.(float64); ok {
			total += int(n)
		}
	}
	return total, nil
}

// mapsLeftTimeout bounds asking a page that is still busy how many of its maps
// are not drawn.
const mapsLeftTimeout = 2 * time.Second

// noteUnsettled records that the page is taken as it stands, and whether a map
// on it was not drawn. It reports whether the page said that none was left.
func (rs *render) noteUnsettled(ctx context.Context) (mapsDrawn bool) {
	rs.unsettled = true
	if !rs.page.Maps {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, mapsLeftTimeout)
	defer cancel()
	n, err := rs.countInFrames(ctx, pagemaps.CountLeft)
	rs.mapsUnfinished = err == nil && n > 0
	return err == nil && n == 0
}

// settleWithin settles the page within SettleWithin when it is set: a page
// still busy then, with the render's own deadline not yet passed, is marked
// unsettled and taken as it stands (#3112). Any other failure fails the
// render, as before.
func (rs *render) settleWithin(ctx context.Context, session string) error {
	if rs.page.SettleWithin <= 0 {
		return rs.settle(ctx, session)
	}
	rs.settleBy = time.Now().Add(rs.page.SettleWithin)
	sctx, cancel := context.WithDeadline(ctx, rs.settleBy)
	defer cancel()
	err := rs.settle(sctx, session)
	if err != nil && sctx.Err() != nil && ctx.Err() == nil {
		rs.noteUnsettled(ctx)
		return nil
	}
	return err
}

// stopFrames ends the animation frame loops of a page that never settled
// (#3112), in the page's own world where its scripts asked for them: a loop
// that redraws every frame keeps the renderer busy past the picture's own
// deadline. The page is drawn as the loop last left it.
const stopFrames = `(()=>{const none=function(){return 0};try{window.requestAnimationFrame=none;window.webkitRequestAnimationFrame=none}catch(e){}})()`

// stopFrames evaluates stopFrames in the page; a page it cannot reach is
// drawn as it runs.
func (rs *render) stopFrames(ctx context.Context, session string) {
	_ = rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{keyExpression: stopFrames}, nil) // a page whose frames keep running is still drawn
}

// awaitQuiet returns once no request has been outstanding for quiet, after
// most, or when ctx ends, whichever is first. It wakes when a request starts
// or is answered, and when the quiet it is waiting out would end.
func (rs *render) awaitQuiet(ctx context.Context, quiet, most time.Duration) {
	limit := time.NewTimer(most)
	defer limit.Stop()
	for wait, done := rs.quietIn(quiet); !done; wait, done = rs.quietIn(quiet) {
		if !rs.waitChange(ctx, limit.C, wait) {
			return
		}
	}
}

// waitChange waits for a change in the outstanding requests or for wait to
// pass, reporting false when ctx ends or the limit fires first.
func (rs *render) waitChange(ctx context.Context, limit <-chan time.Time, wait time.Duration) bool {
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-limit:
		return false
	case <-rs.changed:
	case <-t.C:
	}
	return true
}

// quietIn reports whether the network has been quiet for quiet and, when it
// has not, how long until it could be: the rest of quiet with nothing
// outstanding, all of it while a request is (its answer wakes the wait).
func (rs *render) quietIn(quiet time.Duration) (time.Duration, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.outstanding > 0 {
		return quiet, false
	}
	left := quiet - time.Since(rs.lastSeen)
	return left, left <= 0
}

// track counts a paused request as outstanding until the returned func is
// called, once it is answered.
func (rs *render) track() func() {
	rs.mu.Lock()
	rs.outstanding++
	rs.lastSeen = time.Now()
	rs.mu.Unlock()
	rs.signal()
	return func() {
		rs.mu.Lock()
		rs.outstanding--
		rs.lastSeen = time.Now()
		rs.mu.Unlock()
		rs.signal()
	}
}

// signal wakes a quiet wait without blocking; one pending wake is enough.
func (rs *render) signal() {
	select {
	case rs.changed <- struct{}{}:
	default:
	}
}

// AfterLoad is a Ready that evaluates ready once the page has loaded: its
// document parsed, its scripts run and its images fetched.
func AfterLoad(ready string) string {
	return `new Promise(function(done){
  if (document.readyState === "complete") { done(); return; }
  addEventListener("load", function(){ done(); }, {once: true});
}).then(function(){ return ` + ready + `; })`
}

// awaitReady waits for the page's own readiness promise.
func (rs *render) awaitReady(ctx context.Context, session string) error {
	var res struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{
		keyExpression: rs.page.Ready, keyAwaitPromise: true, keyReturnByValue: true,
	}, &res)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("headless: the document did not finish drawing before the deadline")
		}
		return err
	}
	if d := res.ExceptionDetails; d != nil {
		msg := d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			msg = d.Exception.Description
		}
		return fmt.Errorf("headless: the page's readiness check threw: %s", msg)
	}
	if reason, _ := res.Result.Value.(string); reason != "" {
		return fmt.Errorf("headless: %s", reason)
	}
	return nil
}

// screenshot captures the viewport as it was painted, in the page's format, or
// as a PNG reduced to the page's scale when that is below the density it was
// painted at: the picture is reduced here, and nothing here writes a WebP.
func (rs *render) screenshot(ctx context.Context, session string) ([]byte, error) {
	reduced := rs.page.Scale > 0 && rs.page.Scale < 1
	format := rs.page.format()
	if reduced {
		format = formatPNG
	}
	var shot struct {
		Data string `json:"data"`
	}
	params := map[string]any{
		"format": format,
		"clip": map[string]any{
			"x": 0, "y": 0, keyWidth: rs.page.Width, keyHeight: rs.page.Height, "scale": 1,
		},
	}
	if format != formatPNG {
		params["quality"] = rs.page.quality()
	}
	if err := rs.c.call(ctx, session, "Page.captureScreenshot", params, &shot); err != nil {
		return nil, err
	}
	picture, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return nil, fmt.Errorf("headless: decoding the screenshot: %w", err)
	}
	if len(picture) == 0 {
		return nil, errors.New("headless: the renderer returned an empty screenshot")
	}
	if !reduced {
		return picture, nil
	}
	return scaledown.PNG(picture, rs.page.Width, rs.page.Height, rs.page.Scale)
}

// snap evaluates snapAnimations in every frame of every document session, in
// an isolated world of its own so a sandboxed frame is reached too. A frame
// it cannot reach is drawn as its frozen timeline left it, which is a picture
// rather than a failure.
func (rs *render) snap(ctx context.Context) {
	for _, session := range rs.frameSessions() {
		var tree struct {
			FrameTree frameTree `json:"frameTree"`
		}
		if rs.c.call(ctx, session, "Page.getFrameTree", nil, &tree) != nil {
			continue
		}
		for _, id := range tree.FrameTree.ids() {
			var world struct {
				ExecutionContextID int `json:"executionContextId"`
			}
			if rs.c.call(ctx, session, "Page.createIsolatedWorld", map[string]any{"frameId": id, "worldName": snapWorld}, &world) != nil {
				continue
			}
			_ = rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{
				keyExpression: snapAnimations, "contextId": world.ExecutionContextID,
			}, nil)
		}
	}
}

// frameTree is the part of Page.getFrameTree snap reads.
type frameTree struct {
	Frame struct {
		ID string `json:"id"`
	} `json:"frame"`
	ChildFrames []frameTree `json:"childFrames"`
}

// ids is every frame in the tree, the root first.
func (t frameTree) ids() []string {
	out := []string{t.Frame.ID}
	for _, c := range t.ChildFrames {
		out = append(out, c.ids()...)
	}
	return out
}

// afterTeardown is a render's result once its page has been disposed of: as it
// was when the renderer confirmed the disposal; the teardown's failure, and no
// picture, when a render that succeeded was not confirmed; and a failed
// render's own failure, which is what the caller acts on, with the teardown's
// kept beside it.
func afterTeardown(png []byte, err, teardown error) ([]byte, error) {
	switch {
	case teardown == nil:
		return png, err
	case err == nil:
		return nil, teardown
	default:
		return nil, fmt.Errorf("headless: %w; teardown: %v", err, teardown) //nolint:errorlint // the render's failure is the one to unwrap
	}
}

// dispose tears down the render's browser context, closing every page, frame
// and worker in it, and reports a renderer that did not confirm it: that
// renderer may still be busy with the page, and is unavailable until it
// answers again. The context is disposeOnDetach as well, so closing the
// connection is a second path to the same end. It runs after Render's own
// deadline may have passed, so it takes its own.
func (rs *render) dispose(ctx context.Context, browserContext string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), disposeTimeout)
	defer cancel()
	if err := rs.c.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": browserContext}, nil); err != nil {
		return fmt.Errorf("headless: the renderer did not release the page: %w: %w", err, ErrUnavailable)
	}
	return nil
}

// scrubStep is s, or a no-op in its place when the scrub layer is switched off.
func (rs *render) scrubStep(s step) step {
	if rs.r.withoutScrub {
		return step{"Runtime.evaluate", map[string]any{keyExpression: "0"}}
	}
	return s
}

func (rs *render) own(session string) {
	rs.mu.Lock()
	rs.sessions[session] = true
	rs.mu.Unlock()
}

// addFrame records a session that holds a document.
func (rs *render) addFrame(session string) {
	rs.mu.Lock()
	rs.frames = append(rs.frames, session)
	rs.mu.Unlock()
}

// frameSessions is every session that holds a document.
func (rs *render) frameSessions() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return append([]string(nil), rs.frames...)
}

func (rs *render) owns(session string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.sessions[session]
}

func (rs *render) noteArmErr(err error) {
	rs.mu.Lock()
	if rs.armErr == nil {
		rs.armErr = err
	}
	rs.mu.Unlock()
}

func (rs *render) failedArming() error {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.armErr
}

// policyEvents turns on what the browser says of a page's policy. It is asked
// of the page and not of a frame from another site, whose policy is not the
// page's.
var policyEvents = []step{{"Log.enable", nil}, {"Audits.enable", nil}}

// watchPolicy has the browser report what the page's policy stops, for a page
// that asks. A browser that cannot draws the page all the same.
func (rs *render) watchPolicy(ctx context.Context, session string) {
	if rs.policy == nil {
		return
	}
	for _, s := range policyEvents {
		_ = rs.c.call(ctx, session, s.method, s.params, nil) // a picture without the list, not a failure
	}
}

// receive hands an event on: what the browser says of the page's policy in the
// order it says it, which is how the two halves of it are matched, and what is
// answered with commands on a goroutine of its own.
func (rs *render) receive(m message) {
	switch m.Method {
	case "Audits.issueAdded", "Log.entryAdded":
		rs.onEvent(m)
	default:
		go rs.onEvent(m)
	}
}

// onEvent answers the events of this render's own sessions and ignores every
// other.
func (rs *render) onEvent(m message) {
	if !rs.owns(m.SessionID) {
		return
	}
	switch m.Method {
	case "Fetch.requestPaused":
		rs.answer(m)
	case "Target.attachedToTarget":
		rs.arm(m)
	case "Audits.issueAdded":
		rs.policy.Issue(m.Params)
	case "Log.entryAdded":
		rs.policy.Line(m.Params)
	}
}

// arm prepares a frame or worker the page spawned before it runs: its own
// requests paused, the constructor scrub, and the same pause for anything it
// spawns. A child that cannot be armed is never released, so it never runs,
// and the render fails rather than draw a page whose parts ran unarmed.
func (rs *render) arm(m message) {
	var p struct {
		SessionID  string `json:"sessionId"`
		TargetInfo struct {
			Type string `json:"type"`
		} `json:"targetInfo"`
	}
	if json.Unmarshal(m.Params, &p) != nil || p.SessionID == "" {
		return
	}
	rs.own(p.SessionID)
	ctx, cancel := context.WithTimeout(context.Background(), disposeTimeout)
	defer cancel()

	required := []step{
		// A worker's requests are paused on the page that owns it; what it
		// needs of its own is the scrub, before its script runs.
		rs.scrubStep(step{"Runtime.evaluate", map[string]any{keyExpression: scrub}}),
	}
	document := p.TargetInfo.Type == "iframe" || p.TargetInfo.Type == "page"
	if document {
		required = []step{fetchAll, rs.scrubStep(scrubOnNewDocument), trackMaps, paceFrames, pauseChildren}
	}
	for _, s := range required {
		if err := rs.c.call(ctx, p.SessionID, s.method, s.params, nil); err != nil {
			rs.noteArmErr(fmt.Errorf("headless: a %s the page started could not be secured: %w", p.TargetInfo.Type, err))
			return
		}
	}
	if document {
		// A frame in its own process has its own timeline. One that cannot
		// be frozen is drawn as it runs, which is a picture, not a breach.
		for _, s := range freezeAnimations {
			_ = rs.c.call(ctx, p.SessionID, s.method, s.params, nil)
		}
		rs.addFrame(p.SessionID)
	}
	_ = rs.c.call(ctx, p.SessionID, "Runtime.runIfWaitingForDebugger", nil, nil)
}

// IsPageOrigin reports whether origin is the origin a drawn page is loaded
// at, which is what the page's own requests carry as their Origin header
// (#3074): never a real host's.
func IsPageOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == schemeHTTPS && u.Path == "" && strings.HasSuffix(u.Hostname(), originSuffix)
}
