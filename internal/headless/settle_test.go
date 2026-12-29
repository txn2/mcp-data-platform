package headless

import (
	"context"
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

// TestAnswer_APreflightGoesToPreflight holds #3186: what a browser asks
// another origin before a request is answered by Preflight; declined, it is refused as every write
// is. It is no file the page loaded, and one refused says why in the failed
// list.
func TestAnswer_APreflightGoesToPreflight(t *testing.T) {
	const platform = "https://platform.example.com/endpoints/"
	asking := map[string]string{"Origin": "https://shop.example.com", "access-control-request-method": "POST"}
	rs, fb := harness(t, nil, nil)
	rs.drawn = &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}, loaded: &Loaded{Files: []LoadedFile{}}, loadedSeen: map[string]bool{}}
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
	rs.answer(paused("p4", "OPTIONS", platform+"join", nil))
	rs.answer(paused("p5", "OPTIONS", "https://"+rs.host+"/endpoints/join", asking))
	_, failed = rs.drawn.report()
	assert.Len(t, failed, 4)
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
