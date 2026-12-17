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

// TestAnswer_AWriteGoesToWriteOnTheOwnOrigin holds #3113: a page with Write
// has a write on its own origin answered by it, with its body; Write's
// refusal, a write to another host, and a body the browser did not hand over
// are refused as every write is.
func TestAnswer_AWriteGoesToWriteOnTheOwnOrigin(t *testing.T) {
	rs, fb := harness(t, nil, nil)
	var gotMethod, gotPath, gotBody string
	rs.page.Write = func(method string, u *url.URL, _ http.Header, body []byte) (File, bool) {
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

	rs2, fb2 := harness(t, nil, nil)
	rs2.page.Write = rs.page.Write
	rs2.answer(paused("w2", "POST", "https://t-0.render.invalid/endpoints/nope", nil))
	assert.Equal(t, float64(http.StatusMethodNotAllowed), find(t, fb2.recorded(), "Fetch.fulfillRequest", "page1").Params["responseCode"], "declined by Write")
	gotPath = ""
	rs2.answer(paused("w3", "POST", "https://other.example.com/endpoints/save", nil))
	assert.Empty(t, gotPath, "another host is never offered to Write")
	rs2.answer(event("page1", "Fetch.requestPaused", map[string]any{"requestId": "w4", "request": map[string]any{
		"url": "https://t-0.render.invalid/endpoints/save", "method": "POST", "hasPostData": true,
	}}))
	assert.Empty(t, gotPath, "a body not handed over is refused")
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
