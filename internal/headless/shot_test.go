package headless

import (
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sized is a browser whose page is w by h.
func sized(w, h int, shot func(call) answer) func(call) answer {
	return happy(map[string]func(call) answer{
		"Runtime.evaluate": func(c call) answer {
			if c.Params["expression"] == measure {
				return ok(map[string]any{"result": map[string]any{"value": []int{w, h}}})
			}
			if c.Params["expression"] == scrolled {
				return ok(map[string]any{"result": map[string]any{"value": []int{0, 0}}})
			}
			return ok(map[string]any{"result": map[string]any{"value": ""}})
		},
		"Page.captureScreenshot": shot,
	})
}

func TestShot_MeasuresThePageAndCapturesToItsFoot(t *testing.T) {
	for _, c := range []struct{ full, page, want int }{
		{0, 3000, 844},     // the first screen
		{5000, 3000, 3000}, // the page
		{5000, 9000, 5000}, // as far as is captured
		{5000, 100, 844},   // a short page
	} {
		fb := newFakeBrowser(t, sized(612, c.page, func(call) answer { return ok(map[string]any{"data": shot}) }))
		got, err := New(fb.endpoint(), nil).Shot(context.Background(), Page{Address: "/a/?q=1", Ready: "x", Phone: true, Width: 390, Height: 844, FullHeight: c.full})
		require.NoError(t, err)
		assert.Equal(t, []int{390, c.want, 612, c.page}, []int{got.Width, got.Height, got.PageWidth, got.PageHeight})
		assert.Equal(t, "image/png", got.ContentType)
		assert.NotNil(t, got.Failed)
		calls := fb.waitFor(func(cs []call) bool { return has(cs, "Target.disposeBrowserContext") })
		address, _ := find(t, calls, "Page.navigate", "page1").Params["url"].(string)
		assert.True(t, strings.HasSuffix(address, originSuffix+"/a/?q=1"))
		assert.Equal(t, true, find(t, calls, "Emulation.setDeviceMetricsOverride", "page1").Params["mobile"])
		assert.Equal(t, c.want > 844, find(t, calls, "Page.captureScreenshot", "page1").Params["captureBeyondViewport"])
	}
}

// TestShot_AScrolledPageIsTakenWhereItIs holds #3034: an address's fragment
// scrolls the page, and the picture of its screen starts where it is scrolled
// to, while one of the whole page starts at its top.
func TestShot_AScrolledPageIsTakenWhereItIs(t *testing.T) {
	for name, c := range map[string]struct {
		page   Page
		x, y   float64
		beyond bool
	}{
		"the screen":        {Page{}, 12, 1500, false},
		"the whole page":    {Page{FullHeight: 5000}, 0, 0, true},
		"an output width":   {Page{OutputWidth: 640}, 12, 1500, true},
		"a region":          {Page{Clip: &Rect{X: 3, Y: 4, Width: 5, Height: 6}}, 3, 4, true},
		"after steps taken": {Page{Steps: []Step{{Action: StepClick, Selector: "#b"}}}, 12, 1500, false},
	} {
		t.Run(name, func(t *testing.T) {
			base := looking(1280, 3000, nil, nil)
			p := c.page
			p.Address, p.Ready, p.Width, p.Height = "/#mid", "x", 1280, 800
			_, calls, err := shotOf(t, func(cl call) answer {
				if cl.Params["expression"] == scrolled {
					return ok(map[string]any{"result": map[string]any{"value": []float64{12, 1500}}})
				}
				return base(cl)
			}, p)
			require.NoError(t, err)
			params := find(t, calls, "Page.captureScreenshot", "page1").Params
			clip, _ := params["clip"].(map[string]any)
			assert.InDelta(t, c.x, clip["x"], 0)
			assert.InDelta(t, c.y, clip["y"], 0)
			assert.Equal(t, c.beyond, params["captureBeyondViewport"])
			if len(p.Steps) > 0 {
				assert.True(t, slices.ContainsFunc(calls, func(cl call) bool {
					expr, _ := cl.Params["expression"].(string)
					return strings.Contains(expr, `scrollTo({left:12,top:1500,behavior:"instant"})`)
				}), "the steps leave the page where the fragment put it")
			}
		})
	}
}

func TestShot_ALargePictureIsAJPEG(t *testing.T) {
	large := base64.StdEncoding.EncodeToString(make([]byte, maxPNG+1))
	fb := newFakeBrowser(t, sized(10, 10, func(c call) answer {
		if c.Params["format"] == formatPNG {
			return ok(map[string]any{"data": large})
		}
		return ok(map[string]any{"data": shot})
	}))
	got, err := New(fb.endpoint(), nil).Shot(context.Background(), Page{Address: "/", Ready: "x", Width: 10, Height: 10})
	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", got.ContentType)
	assert.Equal(t, "hello", string(got.Image))
}

func TestShot_Failures(t *testing.T) {
	page := Page{Address: "/", Ready: "x", Width: 10, Height: 10}
	for name, reply := range map[string]func(call) answer{
		"no size":       happy(nil),
		"empty":         sized(1, 1, func(call) answer { return ok(map[string]any{"data": ""}) }),
		"not base64":    sized(1, 1, func(call) answer { return ok(map[string]any{"data": "!"}) }),
		"refused":       sized(1, 1, func(call) answer { return refused("no") }),
		"not measured":  happy(map[string]func(call) answer{"Runtime.evaluate": func(c call) answer { return pick(c.Params["expression"] == measure) }}),
		"scale refused": nil,
		"not told how far it is scrolled": func(c call) answer {
			if c.Params["expression"] == scrolled {
				return refused("no")
			}
			return sized(1, 1, func(call) answer { return ok(map[string]any{"data": shot}) })(c)
		},
	} {
		p := page
		if name == "scale refused" {
			p.Phone = true
			base := sized(1, 1, func(call) answer { return ok(map[string]any{"data": shot}) })
			reply = func(c call) answer {
				if c.Method == "Emulation.setPageScaleFactor" {
					return refused("no")
				}
				return base(c)
			}
		}
		_, err := New(newFakeBrowser(t, reply).endpoint(), nil).Shot(context.Background(), p)
		assert.Error(t, err, name)
	}
}

func pick(refuse bool) answer {
	if refuse {
		return refused("no")
	}
	return ok(map[string]any{"result": map[string]any{"value": ""}})
}

func TestDrawn_ReportsThePageAndWhatItDidNotGet(t *testing.T) {
	d := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}}
	answer := func(id, frame, kind, url string, status int, reason string) {
		p := pausedRequest{RequestID: id, FrameID: frame, ResourceType: kind}
		p.Request.URL = url
		d.asked("s", p, "h")
		d.answered("s", id, status, reason)
	}
	answer("1", "f", "Document", "http://h/old", http.StatusFound, "")
	answer("2", "f", "Document", "http://h/gone", http.StatusNotFound, "")
	answer("3", "g", "Document", "http://h/frame", http.StatusForbidden, "")
	answer("4", "f", "Image", "http://h/team.jpg?v=1", http.StatusNotFound, "")
	answer("5", "f", "Image", "http://h/team.jpg?v=1", http.StatusNotFound, "")
	answer("6", "f", "Image", "http://h/fine.jpg", http.StatusOK, "")
	answer("7", "f", "Script", "http://10.0.0.1/x.js", 0, "refused")
	answer("8", "f", "Image", "http://h/"+strings.Repeat("é", maxFailedURL), http.StatusNotFound, "")
	d.answered("s", "never asked", http.StatusNotFound, "")

	status, failed := d.report()
	assert.Equal(t, http.StatusNotFound, status, "the page's own last answer, never a frame's")
	require.Len(t, failed, 4)
	assert.Equal(t, []FailedFile{
		{URL: "/frame", Status: http.StatusForbidden}, {URL: "/team.jpg?v=", Status: http.StatusNotFound}, {URL: "http://10.0.0.1/x.js", Reason: "refused"},
	}, failed[:3])
	assert.LessOrEqual(t, len(failed[3].URL), maxFailedURL+3)
	for i := range maxFailed * 2 {
		answer("n", "f", "Image", strings.Repeat("x", i), http.StatusNotFound, "")
	}
	_, failed = d.report()
	assert.Len(t, failed, maxFailed)

	var none *drawn
	none.asked("s", pausedRequest{}, "h")
	none.answered("s", "1", 0, "")
}

// A page loaded at an address is asked of Files with its query, its root too,
// and its files that fail are reported.
func TestShot_AnAddressIsAnsweredByFiles(t *testing.T) {
	asked := make(chan string, 4)
	fb := newFakeBrowser(t, nil)
	base := sized(10, 10, func(call) answer { return ok(map[string]any{"data": shot}) })
	fb.reply = func(c call) answer {
		if c.Method == "Page.navigate" {
			u, _ := c.Params["url"].(string)
			for id, target := range map[string]string{"r1": u, "r2": strings.TrimSuffix(u, "/") + "/x.png?v=2"} {
				fb.emit("page1", "Fetch.requestPaused", map[string]any{
					"requestId": id, "frameId": "f1", "resourceType": map[string]string{"r1": "Document", "r2": "Image"}[id],
					"request": map[string]any{"url": target, "method": "GET"},
				})
			}
		}
		return base(c)
	}
	got, err := New(fb.endpoint(), nil).Shot(context.Background(), Page{Address: "/", Ready: "x", Width: 10, Height: 10, Quiet: 50 * time.Millisecond, QuietMax: 5 * time.Second, Files: func(p string, _ http.Header) (File, bool) {
		asked <- p
		return File{Status: map[string]int{"/": http.StatusOK}[p]}, p == "/"
	}})
	require.NoError(t, err)
	targets := []string{<-asked, <-asked}
	slices.Sort(targets)
	assert.Equal(t, []string{"/", "/x.png?v=2"}, targets)
	assert.Equal(t, http.StatusOK, got.Status)
	assert.Equal(t, []FailedFile{{URL: "/x.png?v=", Status: http.StatusNotFound}}, got.Failed)
}

// TestShot_AFragmentIsLoadedButNeverAsked holds #3005: a page loaded at an
// address with a fragment navigates with it, so the page's script reads it,
// and is asked of Files with its path and query alone, as a browser sends no
// fragment: what serves the page is the same with or without one.
func TestShot_AFragmentIsLoadedButNeverAsked(t *testing.T) {
	asked := make(chan string, 2)
	fb := newFakeBrowser(t, nil)
	base := sized(10, 10, func(call) answer { return ok(map[string]any{"data": shot}) })
	fb.reply = func(c call) answer {
		if c.Method == "Page.navigate" {
			u, _ := c.Params["url"].(string)
			sent, _, _ := strings.Cut(u, "#")
			fb.emit("page1", "Fetch.requestPaused", map[string]any{
				"requestId": "r1", "frameId": "f1", "resourceType": "Document",
				"request": map[string]any{"url": sent, "method": "GET"},
			})
		}
		return base(c)
	}
	got, err := New(fb.endpoint(), nil).Shot(context.Background(), Page{Address: "/app?tab=2#/orders/42", Ready: "x", Width: 10, Height: 10, Quiet: 50 * time.Millisecond, QuietMax: 5 * time.Second, Files: func(p string, _ http.Header) (File, bool) {
		asked <- p
		return File{}, true
	}})
	require.NoError(t, err)
	assert.Equal(t, "/app?tab=2", <-asked)
	assert.Equal(t, http.StatusOK, got.Status)
	calls := fb.waitFor(func(cs []call) bool { return has(cs, "Target.disposeBrowserContext") })
	address, _ := find(t, calls, "Page.navigate", "page1").Params["url"].(string)
	assert.True(t, strings.HasSuffix(address, originSuffix+"/app?tab=2#/orders/42"), address)
}

// TestShot_ALongPageIsTakenInParts holds #3066: each picture starts where the
// one before it ends, the last holds what is left, they stop at FullHeight,
// and a page that fits one picture is one.
func TestShot_ALongPageIsTakenInParts(t *testing.T) {
	for name, c := range map[string]struct {
		page, output int
		clip         *Rect
		want         []Part
	}{
		"three":        {page: 12_000, want: []Part{{Y: 0, PageHeight: 5000, Width: 390, Height: 5000}, {Y: 5000, PageHeight: 5000, Width: 390, Height: 5000}, {Y: 10_000, PageHeight: 2000, Width: 390, Height: 2000}}},
		"at the bound": {page: 40_000, want: []Part{{Y: 0, PageHeight: 5000, Width: 390, Height: 5000}, {Y: 5000, PageHeight: 5000, Width: 390, Height: 5000}, {Y: 10_000, PageHeight: 5000, Width: 390, Height: 5000}}},
		"one":          {page: 3000, want: []Part{{PageHeight: 3000, Width: 390, Height: 3000}}},
		"scaled":       {page: 6000, output: 195, want: []Part{{PageHeight: 5000, Width: 195, Height: 2500}, {Y: 5000, PageHeight: 1000, Width: 195, Height: 500}}},
		"a clip":       {page: 12_000, clip: &Rect{Width: 10, Height: 9000}},
	} {
		t.Run(name, func(t *testing.T) {
			fb := newFakeBrowser(t, sized(390, c.page, func(call) answer { return ok(map[string]any{"data": shot}) }))
			got, err := New(fb.endpoint(), nil).Shot(context.Background(), Page{Address: "/", Ready: "x", Width: 390, Height: 844, FullHeight: 15_000, PartHeight: 5000, OutputWidth: c.output, Clip: c.clip})
			require.NoError(t, err)
			require.Len(t, got.Parts, len(c.want))
			for i, p := range got.Parts {
				assert.NotEmpty(t, p.Image)
				assert.Equal(t, "image/png", p.ContentType)
				p.Image, p.ContentType = nil, ""
				assert.Equal(t, c.want[i], p)
			}
			if len(c.want) > 0 {
				assert.Equal(t, []int{c.want[0].Width, c.want[0].Height}, []int{got.Width, got.Height})
				assert.NotEmpty(t, got.Image)
			}
		})
	}
	failing := newFakeBrowser(t, sized(390, 9000, func(call) answer { return ok(map[string]any{"data": ""}) }))
	_, err := New(failing.endpoint(), nil).Shot(context.Background(), Page{Ready: "x", Width: 390, Height: 844, FullHeight: 15_000, PartHeight: 5000})
	require.ErrorContains(t, err, "empty picture")
}

// TestDrawn_AFailedFileCarriesItsReason holds #3070: a file that failed for a
// reason the page is not told is listed with it, and one that arrived is not
// listed whatever it carries.
func TestDrawn_AFailedFileCarriesItsReason(t *testing.T) {
	d := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}}
	ask := func(id, path string) {
		p := pausedRequest{RequestID: id, ResourceType: "Fetch", FrameID: "f"}
		p.Request.URL = "https://own" + path
		d.asked("s", p, "own")
	}
	ask("1", "/endpoints/a")
	ask("2", "/endpoints/b")
	d.answered("s", "1", http.StatusInternalServerError, ownReply(File{Status: http.StatusInternalServerError, Reason: "why"}).reason)
	d.answered("s", "2", http.StatusOK, "")
	_, failed := d.report()
	assert.Equal(t, []FailedFile{{URL: "/endpoints/a", Status: http.StatusInternalServerError, Reason: "why"}}, failed)
}

// Two requests to one path with other query values are two failures, each
// listed with its values blanked (#3075): blanking never folds them into one.
func TestDrawn_TwoQueriesOfOnePathAreTwoFailures(t *testing.T) {
	d := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}}
	for id, q := range map[string]string{"1": "post", "2": "header"} {
		p := pausedRequest{RequestID: id, ResourceType: "Fetch", FrameID: "f"}
		p.Request.URL = "https://own/endpoints/a/?how=" + q
		d.asked("s", p, "own")
	}
	d.answered("s", "1", http.StatusInternalServerError, "refused")
	d.answered("s", "2", http.StatusInternalServerError, "refused")
	d.answered("s", "1", http.StatusInternalServerError, "refused")
	_, failed := d.report()
	want := FailedFile{URL: "/endpoints/a/?how=", Status: http.StatusInternalServerError, Reason: "refused"}
	assert.Equal(t, []FailedFile{want, want}, failed)
}
