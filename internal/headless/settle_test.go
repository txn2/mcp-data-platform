package headless

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestShot_APageThatNeverSettlesIsTakenAsItStands holds #3112: a page whose
// readiness never resolves within SettleWithin is captured anyway, reported
// as not settled, and its animation frame loops are stopped first.
func TestShot_APageThatNeverSettlesIsTakenAsItStands(t *testing.T) {
	base := sized(100, 100, func(call) answer { return ok(map[string]any{"data": shot}) })
	reply := func(c call) answer {
		if c.Method == "Runtime.evaluate" && c.Params["expression"] == "never" {
			return answer{silent: true}
		}
		return base(c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fb := newFakeBrowser(t, reply)
	got, err := New(fb.endpoint(), nil).Shot(ctx, Page{Address: "/", Ready: "never", Width: 100, Height: 100, SettleWithin: 100 * time.Millisecond})
	require.NoError(t, err)
	assert.True(t, got.Unsettled)
	assert.NotEmpty(t, got.Image)
	calls := fb.waitFor(func(cs []call) bool { return has(cs, "Target.disposeBrowserContext") })
	stopped := false
	for _, c := range calls {
		if c.Method == "Runtime.evaluate" && c.Params["expression"] == stopFrames {
			stopped = true
		}
	}
	assert.True(t, stopped, "a page that never settled has its frame loops stopped before the picture")
}

// A page that settles is taken as before, and reported settled; without
// SettleWithin a page that never settles fails at the render's deadline.
func TestShot_APageThatSettlesIsSettled(t *testing.T) {
	got, calls, err := shotOf(t, sized(100, 100, func(call) answer { return ok(map[string]any{"data": shot}) }),
		Page{Address: "/", Ready: "x", Width: 100, Height: 100, SettleWithin: time.Second})
	require.NoError(t, err)
	assert.False(t, got.Unsettled)
	for _, c := range calls {
		assert.NotEqual(t, stopFrames, c.Params["expression"])
	}

	reply := func(c call) answer {
		if c.Method == "Runtime.evaluate" && c.Params["expression"] == "never" {
			return answer{silent: true}
		}
		return sized(100, 100, func(call) answer { return ok(map[string]any{"data": shot}) })(c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err = New(newFakeBrowser(t, reply).endpoint(), nil).Shot(ctx, Page{Address: "/", Ready: "never", Width: 100, Height: 100})
	require.Error(t, err)
}

// The snap pauses every SVG's SMIL animations at their start (#3112).
func TestSnapAnimations_PausesSMIL(t *testing.T) {
	assert.Contains(t, snapAnimations, "pauseAnimations()")
	assert.Contains(t, snapAnimations, "setCurrentTime(0)")
}

// TestShot_APageIsLoadedAtItsHost holds #3126: a page given a Host is loaded
// there over https, and its requests to that host are its own files; a Host
// that is not a bare host is not used.
func TestShot_APageIsLoadedAtItsHost(t *testing.T) {
	_, calls, err := shotOf(t, looking(100, 100, nil, nil), Page{Address: "/a?b=1", Host: "Shop--Dev.Pages.Example.com:8443", Ready: "x", Width: 100, Height: 100})
	require.NoError(t, err)
	address, _ := find(t, calls, "Page.navigate", "page1").Params["url"].(string)
	assert.Equal(t, "https://shop--dev.pages.example.com:8443/a?b=1", address)

	for _, bad := range []string{"shop.example.com/x", "a@shop.example.com", "shop.example.com?x", ":443"} {
		assert.True(t, strings.HasSuffix(pageHost(Page{Host: bad}), originSuffix), bad)
	}
	assert.Equal(t, "shop.example.com", pageHost(Page{Host: "shop.example.com"}))
}

// TestAnswer_AWriteGoesToWrite holds #3113 and #3186: a page with Write has a
// write answered by it, with its body and whether it is on the page's own
// origin; Write's refusal and a body the browser did not hand over are
// refused as every write is.
func TestAnswer_AWriteGoesToWrite(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	var gotMethod, gotPath, gotBody string
	var gotOwn bool
	rs.page.Write = func(method string, u *url.URL, own bool, _ http.Header, body []byte) (File, bool) {
		gotOwn = own
		gotMethod, gotPath, gotBody = method, u.Path, string(body)
		if u.Path == "/endpoints/nope" {
			return File{}, false
		}
		return File{Status: http.StatusCreated, Body: []byte(`{"ok":true}`), ContentType: "application/json"}, true
	}
	rs.answer(event("page1", "Fetch.requestPaused", map[string]any{"requestId": "w1", "request": map[string]any{
		"url": "https://t-0.render.invalid/endpoints/save", "method": "POST", "hasPostData": true,
		"postDataEntries": []map[string]string{{"bytes": base64.StdEncoding.EncodeToString([]byte(`{"theme":`))}, {"bytes": base64.StdEncoding.EncodeToString([]byte(`"dark"}`))}},
	}}))
	c := find(t, fb.recorded(), "Fetch.fulfillRequest", "page1")
	assert.Equal(t, float64(http.StatusCreated), c.Params["responseCode"])
	assert.JSONEq(t, `{"ok":true}`, decodedBody(t, c))
	assert.Equal(t, []string{"POST", "/endpoints/save", `{"theme":"dark"}`}, []string{gotMethod, gotPath, gotBody})
	assert.True(t, gotOwn)

	rs2, fb2 := harness(t, nil, nil)
	rs2.page.Write = rs.page.Write
	rs2.answer(paused("w2", "POST", "https://t-0.render.invalid/endpoints/nope", nil))
	assert.Equal(t, float64(http.StatusMethodNotAllowed), find(t, fb2.recorded(), "Fetch.fulfillRequest", "page1").Params["responseCode"], "declined by Write")
	rs2.answer(paused("w3", "POST", "https://other.example.com/endpoints/nope", nil))
	assert.False(t, gotOwn, "another host is offered as not the page's own")
	assert.Equal(t, "BlockedByClient", find(t, fb2.recorded(), "Fetch.failRequest", "page1").Params["errorReason"])
	gotPath = ""
	rs2.answer(event("page1", "Fetch.requestPaused", map[string]any{"requestId": "w4", "request": map[string]any{
		"url": "https://t-0.render.invalid/endpoints/save", "method": "POST", "hasPostData": true,
	}}))
	assert.Empty(t, gotPath, "a body not handed over is refused")
}

// TestAnswer_APreflightGoesToPreflight holds #3186: what a browser asks
// another origin before a request is answered by Preflight, never by Write,
// whether or not the page may write; declined, it is refused as every write
// is. It is no file the page loaded, and one refused says why in the failed
// list.
func TestAnswer_APreflightGoesToPreflight(t *testing.T) {
	const platform = "https://platform.example.com/endpoints/"
	asking := map[string]string{"Origin": "https://shop.example.com", "access-control-request-method": "POST"}
	rs, fb := harness(t, nil, nil)
	rs.drawn = &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}, loaded: &Loaded{Files: []LoadedFile{}}, loadedSeen: map[string]bool{}}
	rs.page.Write = func(string, *url.URL, bool, http.Header, []byte) (File, bool) {
		t.Error("a preflight was offered to Write")
		return File{}, false
	}
	rs.page.Preflight = func(u *url.URL, h http.Header) (File, bool) {
		assert.Equal(t, "https://shop.example.com", h.Get("Origin"))
		switch u.Path {
		case "/endpoints/join":
			return File{Status: http.StatusNoContent, Header: map[string]string{"Access-Control-Allow-Origin": "https://shop.example.com"}}, true
		case "/endpoints/closed":
			return File{Status: http.StatusForbidden, Reason: "not that origin"}, true
		}
		return File{}, false
	}
	rs.answer(paused("p1", "OPTIONS", platform+"join", asking))
	c := find(t, fb.recorded(), "Fetch.fulfillRequest", "page1")
	assert.Equal(t, float64(http.StatusNoContent), c.Params["responseCode"])
	assert.Equal(t, "https://shop.example.com", headerOf(c, "Access-Control-Allow-Origin"))
	rs.answer(paused("p2", "OPTIONS", platform+"closed", asking))
	rs.answer(paused("p3", "OPTIONS", platform+"declined", asking))
	_, failed := rs.drawn.report()
	assert.Equal(t, []FailedFile{
		{URL: platform + "closed", Status: http.StatusForbidden, Reason: "not that origin"},
		{URL: platform + "declined", Reason: WriteRefused("OPTIONS")},
	}, failed)
	assert.Zero(t, rs.drawn.loaded.Total)

	// An OPTIONS a page's script sends is a write like any other, and one on
	// the page's own origin is no preflight of another's.
	rs.page.Write = nil
	rs.answer(paused("p4", "OPTIONS", platform+"join", nil))
	rs.answer(paused("p5", "OPTIONS", "https://"+rs.host+"/endpoints/join", asking))
	_, failed = rs.drawn.report()
	assert.Len(t, failed, 4)
}

func TestPausedRequestBody(t *testing.T) {
	var p pausedRequest
	p.Request.PostData = "a=1"
	b, ok := p.body()
	assert.True(t, ok)
	assert.Equal(t, "a=1", string(b))
	p.Request.PostData = strings.Repeat("x", MaxWriteBody+1)
	_, ok = p.body()
	assert.False(t, ok)
	p.Request.PostDataEntries = []struct {
		Bytes string `json:"bytes"`
	}{{Bytes: "!!"}}
	_, ok = p.body()
	assert.False(t, ok, "an entry that is not base64")
}

// A Ready wrapped in AfterLoad is evaluated inside the wait for the load
// event, never as the document is still being parsed.
func TestAfterLoad_EvaluatesTheCheckOnceThePageHasLoaded(t *testing.T) {
	got := AfterLoad("window.drawn")
	wait, check := strings.Index(got, `addEventListener("load"`), strings.Index(got, "return window.drawn;")
	if wait < 0 || check < wait || !strings.Contains(got[:check], "}).then(function(){") {
		t.Errorf("the check does not wait for the load event: %s", got)
	}
	if strings.Count(got, "window.drawn") != 1 {
		t.Errorf("the check is evaluated more than once: %s", got)
	}
}
