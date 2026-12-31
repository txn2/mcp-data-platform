package headless

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

const shot = "aGVsbG8=" // "hello": Render returns the screenshot's bytes untouched

func happy(overrides map[string]func(call) answer) func(call) answer {
	return func(c call) answer {
		if f, ok := overrides[c.Method]; ok {
			return f(c)
		}
		switch c.Method {
		case "Target.createBrowserContext":
			return ok(map[string]any{"browserContextId": "ctx1"})
		case "Target.createTarget":
			return ok(map[string]any{"targetId": "tgt1"})
		case "Target.attachToTarget":
			return ok(map[string]any{"sessionId": "page1"})
		case "Page.navigate":
			return ok(map[string]any{"frameId": "f1"})
		case "Runtime.evaluate":
			return ok(map[string]any{"result": map[string]any{"value": ""}})
		case "Page.captureScreenshot":
			return ok(map[string]any{"data": shot})
		}
		return answer{}
	}
}

// firstFeature is the first media feature an emulation call set.
func firstFeature(t *testing.T, c call) map[string]any {
	t.Helper()
	features, _ := c.Params["features"].([]any)
	if len(features) == 0 {
		t.Fatalf("%s set no media feature: %v", c.Method, c.Params)
	}
	f, _ := features[0].(map[string]any)
	return f
}

// tile is a page laid out at tile size and painted at twice the density, which
// the renderer returns as the browser captured it.
func tile() Page {
	return Page{Document: []byte("<p>x</p>"), Ready: "Promise.resolve('')", Width: 400, Height: 300, Scale: 2}
}

// pngOf is a solid w x h PNG, standing in for what a browser captures.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func find(t *testing.T, calls []call, method, session string) call {
	t.Helper()
	i := indexOf(calls, method, session)
	if i < 0 {
		t.Fatalf("no %s on session %q; calls: %v", method, session, methods(calls))
	}
	return calls[i]
}

func TestRender_ArmsThePageBeforeItNavigatesAndReturnsTheScreenshot(t *testing.T) {
	fb := newFakeBrowser(t, happy(nil))
	got, err := New(fb.endpoint(), nil).Render(context.Background(), tile())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("Render returned %q, want the screenshot's bytes", got)
	}
	calls := fb.waitFor(func(c []call) bool { return has(c, "Target.disposeBrowserContext") })

	bc := find(t, calls, "Target.createBrowserContext", "")
	if bc.Params["proxyServer"] != deadProxy || bc.Params["proxyBypassList"] != noBypass {
		t.Errorf("the render's context is not behind the dead proxy: %v", bc.Params)
	}
	nav := indexOf(calls, "Page.navigate", "page1")
	for _, m := range []string{"Fetch.enable", "Page.addScriptToEvaluateOnNewDocument", "Target.setAutoAttach", "Emulation.setDeviceMetricsOverride"} {
		if i := indexOf(calls, m, "page1"); i < 0 || i > nav {
			t.Errorf("%s was not issued before the page navigated: %v", m, methods(calls))
		}
	}
	if src, _ := find(t, calls, "Page.addScriptToEvaluateOnNewDocument", "page1").Params["source"].(string); !contains(src, "WebSocket") {
		t.Errorf("the page's scrub does not remove WebSocket: %q", src)
	}
	aa := find(t, calls, "Target.setAutoAttach", "page1").Params
	if wait, _ := aa["waitForDebuggerOnStart"].(bool); !wait {
		t.Errorf("children are not held until armed: %v", aa)
	}
	if flat, _ := aa["flatten"].(bool); !flat {
		t.Errorf("children are not held until armed: %v", aa)
	}
	if u, _ := find(t, calls, "Page.navigate", "page1").Params["url"].(string); !strings.HasSuffix(strings.TrimSuffix(u, "/"), originSuffix) {
		t.Errorf("the page loads from %q, not a render origin", u)
	}
	media := firstFeature(t, find(t, calls, "Emulation.setEmulatedMedia", "page1"))
	if media["value"] != "light" {
		t.Errorf("color scheme = %v, want light", media["value"])
	}
	// Enlarging is painting at that density and capturing what was painted.
	if dsf := find(t, calls, "Emulation.setDeviceMetricsOverride", "page1").Params["deviceScaleFactor"]; dsf != float64(2) {
		t.Errorf("deviceScaleFactor = %v, want the page's scale of 2", dsf)
	}
	clip, _ := find(t, calls, "Page.captureScreenshot", "page1").Params["clip"].(map[string]any)
	if clip["scale"] != float64(1) || clip["width"] != float64(400) {
		t.Errorf("screenshot clip = %v", clip)
	}
	if hidden, _ := find(t, calls, "Emulation.setScrollbarsHidden", "page1").Params["hidden"].(bool); !hidden {
		t.Error("scrollbars are not hidden, so a tall document draws one into its tile")
	}
	if dispose := find(t, calls, "Target.disposeBrowserContext", ""); dispose.Params["browserContextId"] != "ctx1" {
		t.Errorf("disposed %v, want the render's own context", dispose.Params)
	}
}

// A page reduced below its size is painted at full size and resampled, rather
// than painted small by the browser, which sets a document's text a few pixels
// tall (#1789).
func TestRender_AReducedPageIsPaintedFullSizeThenResampled(t *testing.T) {
	full := base64.StdEncoding.EncodeToString(pngOf(t, 1280, 960))
	fb := newFakeBrowser(t, happy(map[string]func(call) answer{
		"Page.captureScreenshot": func(call) answer { return ok(map[string]any{"data": full}) },
	}))
	p := tile()
	p.Width, p.Height, p.Scale = 1280, 960, 0.625
	got, err := New(fb.endpoint(), nil).Render(context.Background(), p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(got))
	if err != nil {
		t.Fatalf("the result is not a PNG: %v", err)
	}
	if cfg.Width != 800 || cfg.Height != 600 {
		t.Errorf("reduced to %dx%d, want 800x600", cfg.Width, cfg.Height)
	}
	calls := fb.recorded()
	if dsf := find(t, calls, "Emulation.setDeviceMetricsOverride", "page1").Params["deviceScaleFactor"]; dsf != float64(1) {
		t.Errorf("deviceScaleFactor = %v, want the page painted at full size", dsf)
	}
	if clip, _ := find(t, calls, "Page.captureScreenshot", "page1").Params["clip"].(map[string]any); clip["scale"] != float64(1) {
		t.Errorf("the browser was asked for a scaled picture: %v", clip)
	}
}

// A page that names no scale is captured as painted, not reduced to nothing.
func TestRender_AnUnsetScaleIsCapturedAsPainted(t *testing.T) {
	fb := newFakeBrowser(t, happy(nil))
	p := tile()
	p.Scale = 0
	got, err := New(fb.endpoint(), nil).Render(context.Background(), p)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("Render returned %q, want the screenshot's bytes untouched", got)
	}
	if dsf := find(t, fb.recorded(), "Emulation.setDeviceMetricsOverride", "page1").Params["deviceScaleFactor"]; dsf != float64(1) {
		t.Errorf("deviceScaleFactor = %v, want 1", dsf)
	}
}

func TestRender_DarkEmulatesADarkScheme(t *testing.T) {
	fb := newFakeBrowser(t, happy(nil))
	p := tile()
	p.Dark = true
	if _, err := New(fb.endpoint(), nil).Render(context.Background(), p); err != nil {
		t.Fatalf("Render: %v", err)
	}
	media := firstFeature(t, find(t, fb.recorded(), "Emulation.setEmulatedMedia", "page1"))
	if media["value"] != "dark" {
		t.Errorf("color scheme = %v, want dark", media["value"])
	}
}

// A transparent page is captured with no default background, set before the
// page loads, so an SVG or image's transparent areas stay transparent in the
// PNG (#1991); every other page keeps the browser's opaque default.
func TestRender_TransparentLeavesTheBackgroundUnpainted(t *testing.T) {
	fb := newFakeBrowser(t, happy(nil))
	p := tile()
	p.Transparent = true
	if _, err := New(fb.endpoint(), nil).Render(context.Background(), p); err != nil {
		t.Fatalf("Render: %v", err)
	}
	calls := fb.recorded()
	override := indexOf(calls, "Emulation.setDefaultBackgroundColorOverride", "page1")
	if override < 0 || override > indexOf(calls, "Page.navigate", "page1") {
		t.Fatalf("the background override was not set before the page loaded: %v", methods(calls))
	}
	color, _ := calls[override].Params["color"].(map[string]any)
	if color["a"] != float64(0) {
		t.Errorf("background override = %v, want fully transparent", color)
	}

	opaque := newFakeBrowser(t, happy(nil))
	if _, err := New(opaque.endpoint(), nil).Render(context.Background(), tile()); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if has(opaque.recorded(), "Emulation.setDefaultBackgroundColorOverride") {
		t.Error("an opaque page must keep the default background")
	}
}

func TestRender_LayerSwitchesTurnOffOnlyTheirLayer(t *testing.T) {
	fb := newFakeBrowser(t, happy(nil))
	r := New(fb.endpoint(), nil)
	r.withoutProxy, r.withoutScrub = true, true
	if _, err := r.Render(context.Background(), tile()); err != nil {
		t.Fatalf("Render: %v", err)
	}
	calls := fb.recorded()
	if _, ok := find(t, calls, "Target.createBrowserContext", "").Params["proxyServer"]; ok {
		t.Error("withoutProxy still set a proxy")
	}
	for _, c := range calls {
		if c.Params["source"] == scrub {
			t.Error("withoutScrub still installed the scrub")
		}
	}
	if indexOf(calls, "Fetch.enable", "page1") < 0 {
		t.Error("switching layers off must never switch interception off")
	}
}

func TestRender_EachFailureIsReported(t *testing.T) {
	refuse := func(call) answer { return refused("nope") }
	for _, tc := range []struct {
		name      string
		overrides map[string]func(call) answer
		want      string
	}{
		{"context", map[string]func(call) answer{"Target.createBrowserContext": refuse}, "createBrowserContext"},
		{"target", map[string]func(call) answer{"Target.createTarget": refuse}, "createTarget"},
		{"attach", map[string]func(call) answer{"Target.attachToTarget": refuse}, "attachToTarget"},
		{"arming", map[string]func(call) answer{"Fetch.enable": refuse}, "Fetch.enable"},
		{"navigate refused", map[string]func(call) answer{"Page.navigate": refuse}, "Page.navigate"},
		{"navigate error", map[string]func(call) answer{"Page.navigate": func(call) answer {
			return ok(map[string]any{"errorText": "net::ERR_BLOCKED"})
		}}, "did not load: net::ERR_BLOCKED"},
		{"ready refused", map[string]func(call) answer{"Runtime.evaluate": refuse}, "Runtime.evaluate"},
		{"ready threw", map[string]func(call) answer{"Runtime.evaluate": func(call) answer {
			return ok(map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "TypeError: boom"}}})
		}}, "TypeError: boom"},
		{"ready threw without description", map[string]func(call) answer{"Runtime.evaluate": func(call) answer {
			return ok(map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught"}})
		}}, "threw: Uncaught"},
		{"ready reason", map[string]func(call) answer{"Runtime.evaluate": func(call) answer {
			return ok(map[string]any{"result": map[string]any{"value": "a referenced file did not load"}})
		}}, "a referenced file did not load"},
		{"screenshot refused", map[string]func(call) answer{"Page.captureScreenshot": refuse}, "captureScreenshot"},
		{"screenshot garbled", map[string]func(call) answer{"Page.captureScreenshot": func(call) answer {
			return ok(map[string]any{"data": "%%%"})
		}}, "decoding the screenshot"},
		{"screenshot empty", map[string]func(call) answer{"Page.captureScreenshot": func(call) answer {
			return ok(map[string]any{"data": ""})
		}}, "empty screenshot"},
		// Reducing decodes the capture; bytes that are not a PNG cannot be.
		{"screenshot not an image", nil, "decoding the screenshot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fb := newFakeBrowser(t, happy(tc.overrides))
			p := tile()
			if tc.overrides == nil {
				p.Scale = 0.5
			}
			_, err := New(fb.endpoint(), nil).Render(context.Background(), p)
			if err == nil || !contains(err.Error(), tc.want) {
				t.Fatalf("Render = %v, want an error naming %q", err, tc.want)
			}
		})
	}
}

func TestRender_APageThatNeverSettlesIsAbandonedAtTheDeadline(t *testing.T) {
	// The deadline passes exactly when the page is asked whether it is ready,
	// so the test does not race a timer against the setup before it: under
	// -race at -cpu=1 the setup alone outran a 150ms deadline (#1983).
	ctx := newExpiringContext()
	fb := newFakeBrowser(t, happy(map[string]func(call) answer{
		"Runtime.evaluate": func(call) answer {
			ctx.expire()
			return answer{silent: true}
		},
	}))
	_, err := New(fb.endpoint(), nil).Render(ctx, tile())
	if err == nil || !contains(err.Error(), "did not finish drawing") {
		t.Fatalf("Render = %v, want the deadline named", err)
	}
	fb.waitFor(func(c []call) bool { return has(c, "Target.disposeBrowserContext") })
}

// expiringContext is a context whose deadline passes when expire is called.
type expiringContext struct {
	context.Context
	done chan struct{}
	once sync.Once
}

func newExpiringContext() *expiringContext {
	return &expiringContext{Context: context.Background(), done: make(chan struct{})}
}

func (c *expiringContext) expire() { c.once.Do(func() { close(c.done) }) }

func (c *expiringContext) Done() <-chan struct{} { return c.done }

func (c *expiringContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (*expiringContext) Deadline() (time.Time, bool) { return time.Time{}, false }

func TestRender_NoRendererAnswers(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := New(srv.URL, nil).Render(context.Background(), tile()); err == nil || !contains(err.Error(), "no renderer answers") {
		t.Fatalf("Render = %v, want the renderer named as unreachable", err)
	}
}

func TestBrowserSocket(t *testing.T) {
	serve := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	good := serve(http.StatusOK, `{"webSocketDebuggerUrl":"ws://0.0.0.0:9222/devtools/browser/abc"}`)
	socket, err := browserSocket(context.Background(), &http.Client{}, strings.Replace(good, "http://", "ws://", 1))
	if err != nil {
		t.Fatalf("browserSocket: %v", err)
	}
	if want := strings.Replace(good, "http://", "ws://", 1) + "/devtools/browser/abc"; socket != want {
		t.Errorf("socket = %q, want %q: the reported in-container host must be replaced", socket, want)
	}

	for _, tc := range []struct{ name, endpoint, want string }{
		{"not a URL", "::nope", "not a URL with a host"},
		{"no host", "renderer", "not a URL with a host"},
		{"refused status", serve(http.StatusBadGateway, ""), "HTTP 502"},
		{"garbled", serve(http.StatusOK, "{"), "unreadable discovery"},
		{"no socket", serve(http.StatusOK, `{"webSocketDebuggerUrl":"http://x/y"}`), "no DevTools socket"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := browserSocket(context.Background(), &http.Client{}, tc.endpoint); err == nil || !contains(err.Error(), tc.want) {
				t.Fatalf("browserSocket(%q) = %v, want %q", tc.endpoint, err, tc.want)
			}
		})
	}

	t.Run("https becomes wss", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"ws://0.0.0.0:9222/devtools/browser/abc"}`))
		}))
		defer srv.Close()
		socket, err := browserSocket(context.Background(), srv.Client(), srv.URL)
		if err != nil {
			t.Fatalf("browserSocket: %v", err)
		}
		if !strings.HasPrefix(socket, "wss://") {
			t.Errorf("socket = %q, want wss", socket)
		}
	})
}

func TestConn_ACommandThatCannotBeCompletedSaysWhy(t *testing.T) {
	fb := newFakeBrowser(t, func(c call) answer {
		if c.Method == "Slow.command" {
			time.Sleep(300 * time.Millisecond)
		}
		if c.Method == "Wrong.shape" {
			return ok([]int{1})
		}
		return answer{}
	})
	c, err := dial(context.Background(), &http.Client{}, fb.endpoint(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.close()

	if err := c.call(context.Background(), "", "Bad.params", map[string]any{"x": make(chan int)}, nil); err == nil || !contains(err.Error(), "encoding") {
		t.Errorf("unencodable params = %v", err)
	}
	var out struct{ A string }
	if err := c.call(context.Background(), "", "Wrong.shape", nil, &out); err == nil || !contains(err.Error(), "decoding") {
		t.Errorf("wrong-shaped result = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := c.call(ctx, "", "Slow.command", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a command outliving its context = %v, want the deadline", err)
	}

	fb.dropClient()
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := c.call(context.Background(), "", "After.close", nil, nil)
		if errors.Is(err, errConnClosed) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a command after the browser went away = %v, want errConnClosed", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.close() // a second close is harmless
}

// TestConn_ACommandInFlightWhenTheBrowserGoesAwayIsReleased pins that a render
// cannot hang on a renderer that died mid-command: the command waiting on it
// returns rather than waiting out its whole deadline.
func TestConn_ACommandInFlightWhenTheBrowserGoesAwayIsReleased(t *testing.T) {
	fb := newFakeBrowser(t, func(c call) answer {
		if c.Method == "Never.answered" {
			time.Sleep(2 * time.Second)
		}
		return answer{}
	})
	c, err := dial(context.Background(), &http.Client{}, fb.endpoint(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.close()
	done := make(chan error, 1)
	go func() { done <- c.call(context.Background(), "", "Never.answered", nil, nil) }()
	fb.waitFor(func(calls []call) bool { return has(calls, "Never.answered") })
	fb.dropClient()
	select {
	case err := <-done:
		if !errors.Is(err, errConnClosed) {
			t.Fatalf("the in-flight command returned %v, want errConnClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("the in-flight command was not released when the browser went away")
	}
}

func TestConn_EventsReachTheHandler(t *testing.T) {
	fb := newFakeBrowser(t, nil)
	got := make(chan message, 1)
	c, err := dial(context.Background(), &http.Client{}, fb.endpoint(), func(m message) { got <- m })
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.close()
	if err := c.call(context.Background(), "", "Hello.world", nil, nil); err != nil {
		t.Fatalf("call: %v", err)
	}
	fb.emit("s1", "Some.event", map[string]any{"k": "v"})
	select {
	case m := <-got:
		if m.Method != "Some.event" || m.SessionID != "s1" {
			t.Errorf("event = %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the event never reached the handler")
	}
}

// harness is a render wired to a fake browser, for driving arm and answer
// directly.
func harness(t *testing.T, reply func(call) answer, public *http.Client) (*render, *fakeBrowser) {
	t.Helper()
	fb := newFakeBrowser(t, reply)
	rs := &render{r: New(fb.endpoint(), public), host: "t-0.render.invalid", sessions: map[string]bool{}}
	c, err := dial(context.Background(), &http.Client{}, fb.endpoint(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(c.close)
	rs.c = c
	rs.own("page1")
	rs.page = Page{
		Document: []byte("<p>doc</p>"),
		Files: func(path string, _ http.Header) (File, bool) {
			if path == "/theme.css" {
				return File{Body: []byte("css"), ContentType: "text/css"}, true
			}
			return File{}, false
		},
	}
	return rs, fb
}

func event(session, method string, params any) message {
	raw, _ := json.Marshal(params)
	return message{Method: method, SessionID: session, Params: raw}
}

func TestArm_AFrameIsArmedThenReleased(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.onEvent(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "frame1", "targetInfo": map[string]any{"type": "iframe"}}))
	calls := fb.recorded()
	release := indexOf(calls, "Runtime.runIfWaitingForDebugger", "frame1")
	for _, m := range []string{"Fetch.enable", "Page.addScriptToEvaluateOnNewDocument", "Target.setAutoAttach"} {
		if i := indexOf(calls, m, "frame1"); i < 0 || i > release {
			t.Errorf("%s was not issued on the frame before it was released: %v", m, methods(calls))
		}
	}
	if !rs.owns("frame1") {
		t.Error("the frame's session is not the render's to answer")
	}
}

func TestArm_AWorkerIsScrubbedThenReleased(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.onEvent(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "w1", "targetInfo": map[string]any{"type": "worker"}}))
	calls := fb.recorded()
	scrubAt := indexOf(calls, "Runtime.evaluate", "w1")
	if scrubAt < 0 || scrubAt > indexOf(calls, "Runtime.runIfWaitingForDebugger", "w1") {
		t.Fatalf("the worker was not scrubbed before it ran: %v", methods(calls))
	}
	if expr, _ := calls[scrubAt].Params["expression"].(string); !contains(expr, "WebSocket") {
		t.Errorf("the worker's scrub does not remove WebSocket: %q", expr)
	}
}

func TestArm_AChildThatCannotBeArmedIsNeverReleased(t *testing.T) {
	rs, fb := harness(t, func(c call) answer {
		if c.Session == "frame1" && c.Method == "Fetch.enable" {
			return refused("no")
		}
		return answer{}
	}, nil)
	rs.onEvent(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "frame1", "targetInfo": map[string]any{"type": "iframe"}}))
	if indexOf(fb.recorded(), "Runtime.runIfWaitingForDebugger", "frame1") >= 0 {
		t.Fatal("a frame that could not be armed was released")
	}
	if err := rs.failedArming(); err == nil || !contains(err.Error(), "could not be secured") {
		t.Fatalf("failedArming = %v, want the arming failure", err)
	}
}

func TestOnEvent_IgnoresWhatIsNotTheRendersOwn(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.onEvent(event("someone-else", "Target.attachedToTarget", map[string]any{"sessionId": "x", "targetInfo": map[string]any{"type": "iframe"}}))
	rs.onEvent(event("someone-else", "Fetch.requestPaused", map[string]any{"requestId": "r1", "request": map[string]any{"url": "http://t-0.render.invalid/"}}))
	rs.onEvent(message{Method: "Target.attachedToTarget", SessionID: "page1", Params: json.RawMessage(`{`)})
	rs.onEvent(message{Method: "Fetch.requestPaused", SessionID: "page1", Params: json.RawMessage(`{`)})
	time.Sleep(50 * time.Millisecond)
	if calls := fb.recorded(); len(calls) != 0 {
		t.Fatalf("answered events that were not the render's own: %v", methods(calls))
	}
}

func paused(id, method, url string, headers map[string]string) message {
	return event("page1", "Fetch.requestPaused", map[string]any{
		"requestId": id, "request": map[string]any{"url": url, "method": method, "headers": headers},
	})
}

func decodedBody(t *testing.T, c call) string {
	t.Helper()
	body, _ := c.Params["body"].(string)
	b, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("fulfilled body is not base64: %v", err)
	}
	return string(b)
}

func headerOf(c call, name string) string {
	hs, _ := c.Params["responseHeaders"].([]any)
	for _, h := range hs {
		m, _ := h.(map[string]any)
		if n, _ := m["name"].(string); strings.EqualFold(n, name) {
			v, _ := m["value"].(string)
			return v
		}
	}
	return ""
}

func TestAnswer_ThePagesOwnOrigin(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.answer(paused("doc", "GET", "http://t-0.render.invalid/", nil))
	rs.answer(paused("css", "GET", "http://t-0.render.invalid/theme.css", nil))
	rs.answer(paused("missing", "GET", "http://T-0.RENDER.INVALID/nothing.js", nil))
	calls := fb.recorded()
	byID := map[string]call{}
	for _, c := range calls {
		if id, _ := c.Params["requestId"].(string); id != "" {
			byID[id] = c
		}
	}
	if c := byID["doc"]; c.Method != "Fetch.fulfillRequest" || decodedBody(t, c) != "<p>doc</p>" || headerOf(c, "Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("the document was answered with %+v", c)
	}
	if c := byID["css"]; decodedBody(t, c) != "css" || headerOf(c, "Content-Type") != "text/css" {
		t.Errorf("a declared file was answered with %+v", c)
	}
	if c := byID["missing"]; c.Params["responseCode"] != float64(http.StatusNotFound) {
		t.Errorf("a file the page does not have was answered %v, want 404", c.Params["responseCode"])
	}
}

// TestAnswer_ASubstitutedRequestIsNeverFetched: a request the page's
// Substitute claims is answered with what it returns, on the page's own
// origin and on a public host alike, and the public host is never asked; the
// document itself and what Substitute declines go on as before (#2431).
func TestAnswer_ASubstitutedRequestIsNeverFetched(t *testing.T) {
	fetched := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched++
		_, _ = w.Write([]byte("live"))
	}))
	defer upstream.Close()
	rs, fb := harness(t, nil, upstream.Client())
	var owns []bool
	rs.page.Substitute = func(u *url.URL, own bool, _ http.Header) (File, bool) {
		owns = append(owns, own)
		if strings.HasPrefix(u.Path, "/forms/") || u.Path == "/" {
			return File{Body: []byte("card"), ContentType: "text/html"}, true
		}
		return File{}, false
	}
	rs.answer(paused("own", "GET", "http://t-0.render.invalid/forms/a?form_embed=x", nil))
	rs.answer(paused("pub", "GET", upstream.URL+"/forms/a?form_embed=x", nil))
	rs.answer(paused("doc", "GET", "http://t-0.render.invalid/", nil))
	rs.answer(paused("css", "GET", "http://t-0.render.invalid/theme.css", nil))
	byID := map[string]call{}
	for _, c := range fb.recorded() {
		if id, _ := c.Params["requestId"].(string); id != "" {
			byID[id] = c
		}
	}
	for _, id := range []string{"own", "pub"} {
		if c := byID[id]; decodedBody(t, c) != "card" || headerOf(c, "Content-Type") != "text/html" {
			t.Errorf("%s was answered with %+v, want the substitute", id, c)
		}
	}
	if fetched != 0 {
		t.Errorf("the public host was asked %d times for a substituted request", fetched)
	}
	if c := byID["doc"]; decodedBody(t, c) != "<p>doc</p>" {
		t.Errorf("the document was substituted: %+v", c)
	}
	if c := byID["css"]; decodedBody(t, c) != "css" {
		t.Errorf("a file Substitute declines was answered with %+v", c)
	}
	if want := []bool{true, false, true}; !slices.Equal(owns, want) {
		t.Errorf("Substitute was told own = %v, want %v (own form, public form, own stylesheet)", owns, want)
	}
}

func TestAnswer_EverythingElseIsRefusedWithoutAPublicClient(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.answer(paused("pub", "GET", "https://example.com/logo.png", nil))
	rs.answer(paused("bad", "GET", "http://%zz", nil))
	calls := fb.waitFor(func(c []call) bool { return count(c, "Fetch.failRequest") == 2 })
	for _, c := range calls {
		if c.Method == "Fetch.failRequest" && c.Params["errorReason"] != "BlockedByClient" {
			t.Errorf("refusal reason = %v", c.Params["errorReason"])
		}
	}
	if has(calls, "Fetch.fulfillRequest") || has(calls, "Fetch.continueRequest") {
		t.Fatalf("a request outside the page's origin was served without a public client: %v", methods(calls))
	}
}

func TestAnswer_APublicResourceIsFetchedByThePlatform(t *testing.T) {
	var gotUA, gotCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotCookie = r.Header.Get("User-Agent"), r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Set-Cookie", "session=secret")
		_, _ = w.Write([]byte("export default 1"))
	}))
	defer upstream.Close()
	rs, fb := harness(t, nil, upstream.Client())

	rs.answer(paused("mod", "GET", upstream.URL+"/react.js", map[string]string{"user-agent": "Chrome/151", "Cookie": "c=1"}))
	c := find(t, fb.recorded(), "Fetch.fulfillRequest", "page1")
	if decodedBody(t, c) != "export default 1" || c.Params["responseCode"] != float64(http.StatusOK) {
		t.Fatalf("the public resource was answered with %+v", c)
	}
	if headerOf(c, "Access-Control-Allow-Origin") != "*" {
		t.Error("the CORS header a cross-origin module needs was dropped")
	}
	if headerOf(c, "Set-Cookie") != "" {
		t.Error("a header outside the allow-list reached the page")
	}
	if gotUA != "Chrome/151" || gotCookie != "" {
		t.Errorf("forwarded User-Agent %q, Cookie %q: only the allow-listed request headers may be sent", gotUA, gotCookie)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestAnswer_APublicFetchThatCannotCompleteFails(t *testing.T) {
	huge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, MaxFileBytes+1))
	}))
	defer huge.Close()
	for _, tc := range []struct {
		name   string
		client *http.Client
		url    string
		method string
		reason string
	}{
		{"the guard refuses it", &http.Client{Transport: failingTransport{&egressguard.BlockedError{Host: "10.0.0.1", Reason: "private"}}}, "http://10.0.0.1/x", "GET", "BlockedByClient"},
		{"the network fails", &http.Client{Transport: failingTransport{errors.New("boom")}}, "https://example.com/x", "GET", "Failed"},
		{"the body is too large", huge.Client(), huge.URL + "/x", "GET", "Failed"},
		{"it is not a read", huge.Client(), huge.URL + "/x", "POST", "BlockedByClient"},
		{"it is not http", huge.Client(), "ftp://example.com/x", "GET", "BlockedByClient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs, fb := harness(t, nil, tc.client)
			rs.answer(paused("r", tc.method, tc.url, nil))
			c := find(t, fb.recorded(), "Fetch.failRequest", "page1")
			if c.Params["errorReason"] != tc.reason {
				t.Errorf("reason = %v, want %s", c.Params["errorReason"], tc.reason)
			}
		})
	}
}

func TestOriginHost_IsUniqueAndReserved(t *testing.T) {
	a, b := originHost(), originHost()
	if a == b {
		t.Errorf("two renders share origin %q", a)
	}
	if !strings.HasSuffix(a, originSuffix) {
		t.Errorf("origin %q is not under %s", a, originSuffix)
	}
}

func TestRender_AnUnreachableRendererIsTellableFromABadDocument(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	r := New(srv.URL, nil)
	if err := r.Ping(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Ping = %v, want ErrUnavailable", err)
	}
	if _, err := r.Render(context.Background(), tile()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Render = %v, want ErrUnavailable", err)
	}

	fb := newFakeBrowser(t, happy(map[string]func(call) answer{
		"Runtime.evaluate": func(call) answer {
			return ok(map[string]any{"result": map[string]any{"value": "a referenced file did not load"}})
		},
	}))
	good := New(fb.endpoint(), nil)
	if err := good.Ping(context.Background()); err != nil {
		t.Fatalf("Ping of a live renderer = %v", err)
	}
	if _, err := good.Render(context.Background(), tile()); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("a document's own failure = %v; it must not read as the renderer being unavailable", err)
	}
}

// TestRender_TheTimelineIsStoppedBeforeLoadAndSettledBeforeCapture holds
// #1868 at the protocol: the page's animation timeline is stopped and reduced
// motion asked for before it navigates, and every frame of the page is
// settled, in an isolated world of its own, before the capture.
func TestRender_TheTimelineIsStoppedBeforeLoadAndSettledBeforeCapture(t *testing.T) {
	fb := newFakeBrowser(t, happy(map[string]func(call) answer{
		"Page.getFrameTree": func(call) answer {
			return ok(map[string]any{"frameTree": map[string]any{
				"frame":       map[string]any{"id": "top"},
				"childFrames": []any{map[string]any{"frame": map[string]any{"id": "sandboxed"}}},
			}})
		},
		"Page.createIsolatedWorld": func(c call) answer {
			if c.Params["frameId"] == "sandboxed" {
				return ok(map[string]any{"executionContextId": 7})
			}
			return ok(map[string]any{"executionContextId": 3})
		},
	}))
	if _, err := New(fb.endpoint(), nil).Render(context.Background(), tile()); err != nil {
		t.Fatalf("Render: %v", err)
	}
	calls := fb.waitFor(func(c []call) bool { return has(c, "Target.disposeBrowserContext") })

	nav := indexOf(calls, "Page.navigate", "page1")
	for _, m := range []string{"Animation.enable", "Animation.setPlaybackRate"} {
		if i := indexOf(calls, m, "page1"); i < 0 || i > nav {
			t.Errorf("%s was not issued before the page navigated: %v", m, methods(calls))
		}
	}
	if rate := find(t, calls, "Animation.setPlaybackRate", "page1").Params["playbackRate"]; rate != float64(0) {
		t.Errorf("playbackRate = %v, want the timeline stopped", rate)
	}
	features, _ := find(t, calls, "Emulation.setEmulatedMedia", "page1").Params["features"].([]any)
	reduced := false
	for _, f := range features {
		if m, _ := f.(map[string]any); m["name"] == "prefers-reduced-motion" && m["value"] == "reduce" {
			reduced = true
		}
	}
	if !reduced {
		t.Errorf("reduced motion was not asked for: %v", features)
	}

	shot := indexOf(calls, "Page.captureScreenshot", "page1")
	var settled []float64
	for i, c := range calls {
		if c.Method != "Runtime.evaluate" || c.Params["contextId"] == nil {
			continue
		}
		if i > shot {
			t.Errorf("a frame was settled after the capture")
		}
		if expr, _ := c.Params["expression"].(string); expr != snapAnimations {
			t.Errorf("evaluated %q in a frame's world, want the settle", expr)
		}
		id, _ := c.Params["contextId"].(float64)
		settled = append(settled, id)
	}
	if len(settled) != 2 || settled[0] != 3 || settled[1] != 7 {
		t.Errorf("settled the worlds %v, want the top frame's and the sandboxed frame's", settled)
	}
	if w := find(t, calls, "Page.createIsolatedWorld", "page1"); w.Params["worldName"] != snapWorld {
		t.Errorf("the settle runs in world %v", w.Params["worldName"])
	}
}

// TestRender_AFrameThatCannotBeSettledIsDrawnFrozen: a frame tree or world the
// renderer will not give is a frame drawn as its stopped timeline left it,
// not a failed render.
func TestRender_AFrameThatCannotBeSettledIsDrawnFrozen(t *testing.T) {
	for _, method := range []string{"Page.getFrameTree", "Page.createIsolatedWorld"} {
		fb := newFakeBrowser(t, happy(map[string]func(call) answer{method: func(call) answer { return refused("no") }}))
		if _, err := New(fb.endpoint(), nil).Render(context.Background(), tile()); err != nil {
			t.Errorf("%s refused: Render = %v, want the picture drawn", method, err)
		}
	}
}

// TestRender_ATeardownTheRendererDoesNotConfirmIsUnavailable holds #1868: a
// renderer that does not confirm it disposed of the page may still be busy
// with it, so the render is reported unavailable and its picture is not used;
// beside a render that failed on its own, the render's failure is kept.
func TestRender_ATeardownTheRendererDoesNotConfirmIsUnavailable(t *testing.T) {
	refuse := func(call) answer { return refused("busy") }
	fb := newFakeBrowser(t, happy(map[string]func(call) answer{"Target.disposeBrowserContext": refuse}))
	picture, err := New(fb.endpoint(), nil).Render(context.Background(), tile())
	if !errors.Is(err, ErrUnavailable) || !contains(err.Error(), "did not release the page") {
		t.Fatalf("Render = %v, want the renderer unavailable for not releasing the page", err)
	}
	if picture != nil {
		t.Error("a picture was returned from a renderer that did not release its page")
	}

	fb = newFakeBrowser(t, happy(map[string]func(call) answer{
		"Target.disposeBrowserContext": refuse,
		"Runtime.evaluate": func(call) answer {
			return ok(map[string]any{"result": map[string]any{"value": "a referenced file did not load"}})
		},
	}))
	_, err = New(fb.endpoint(), nil).Render(context.Background(), tile())
	if err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("Render = %v, want the document's own failure, not the teardown's", err)
	}
	if !contains(err.Error(), "a referenced file did not load") || !contains(err.Error(), "did not release the page") {
		t.Errorf("Render = %q, want both named", err)
	}
}

// TestArm_AFramesTimelineIsStoppedAndItIsSettledLater: a frame in its own
// process has its own timeline, stopped when it is armed and recorded for the
// settle; a worker has no document and is neither.
func TestArm_AFramesTimelineIsStoppedAndItIsSettledLater(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	rs.onEvent(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "frame1", "targetInfo": map[string]any{"type": "iframe"}}))
	rs.onEvent(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "w1", "targetInfo": map[string]any{"type": "worker"}}))
	calls := fb.recorded()
	release := indexOf(calls, "Runtime.runIfWaitingForDebugger", "frame1")
	if i := indexOf(calls, "Animation.setPlaybackRate", "frame1"); i < 0 || i > release {
		t.Errorf("the frame's timeline was not stopped before it ran: %v", methods(calls))
	}
	if indexOf(calls, "Animation.setPlaybackRate", "w1") >= 0 {
		t.Error("a worker was sent an animation command")
	}
	if got := rs.frameSessions(); len(got) != 1 || got[0] != "frame1" {
		t.Errorf("sessions to settle = %v, want the frame alone", got)
	}
}

// TestRouteFile_KeepsWhatAPageReadsARangeBy: a platform route's 206 reaches
// the page with its Content-Range and CORS headers, and nothing else the
// route set (#2068).
func TestRouteFile_KeepsWhatAPageReadsARangeBy(t *testing.T) {
	h := http.Header{}
	h.Set("Content-Type", "application/vnd.pmtiles")
	h.Set("Content-Range", "bytes 0-3/10")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Set-Cookie", "s=1")
	f := RouteFile(http.StatusPartialContent, h, []byte("abcd"))
	r := ownReply(f)
	if r.status != http.StatusPartialContent || string(r.body) != "abcd" {
		t.Fatalf("reply = %d %q", r.status, r.body)
	}
	if r.headers["Content-Range"] != "bytes 0-3/10" || r.headers["Access-Control-Allow-Origin"] != "*" ||
		r.headers["Content-Type"] != "application/vnd.pmtiles" {
		t.Errorf("headers = %v", r.headers)
	}
	if _, ok := r.headers["Set-Cookie"]; ok {
		t.Error("a header outside the list reached the page")
	}
	if got := ownReply(File{Body: []byte("x"), ContentType: "text/css"}); got.status != http.StatusOK {
		t.Errorf("a file with no status = %d, want 200", got.status)
	}
	if got := requestHeader(map[string]string{"range": "bytes=0-1"}); got.Get("Range") != "bytes=0-1" {
		t.Errorf("requestHeader = %v", got)
	}
}

// TestAnswer_AWriteIsNeverAnswered: a page being drawn reads and changes
// nothing (#2747). A POST, PUT or DELETE to the page's own origin answers 405
// without asking Files or Substitute, and one to another origin is refused
// as the public fetch refuses it; HEAD reads.
func TestAnswer_AWriteIsNeverAnswered(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		t.Run(method, func(t *testing.T) {
			rs, fb := harness(t, nil, nil)
			asked := 0
			rs.page.Files = func(string, http.Header) (File, bool) { asked++; return File{Body: []byte("ran")}, true }
			rs.page.Substitute = func(*url.URL, bool, http.Header) (File, bool) { asked++; return File{Body: []byte("ran")}, true }
			rs.answer(paused("own", method, "http://t-0.render.invalid/endpoints/app/state", nil))
			c := find(t, fb.recorded(), "Fetch.fulfillRequest", "page1")
			if c.Params["responseCode"] != float64(http.StatusMethodNotAllowed) || headerOf(c, "Allow") != "GET, HEAD" {
				t.Fatalf("a %s to the page's own origin was answered %v %v, want 405", method, c.Params["responseCode"], headerOf(c, "Allow"))
			}
			rs.answer(paused("other", method, "https://shop.example.com/endpoints/app/state", nil))
			if f := find(t, fb.recorded(), "Fetch.failRequest", "page1"); f.Params["errorReason"] != "BlockedByClient" {
				t.Errorf("a %s to another origin failed with %v", method, f.Params["errorReason"])
			}
			if asked != 0 {
				t.Errorf("a %s was handed to what serves the page %d times", method, asked)
			}
		})
	}
	rs, fb := harness(t, nil, nil)
	rs.answer(paused("head", "HEAD", "http://t-0.render.invalid/theme.css", nil))
	if c := find(t, fb.recorded(), "Fetch.fulfillRequest", "page1"); c.Params["responseCode"] != float64(http.StatusOK) {
		t.Errorf("a HEAD of a file was answered %v", c.Params["responseCode"])
	}
}
