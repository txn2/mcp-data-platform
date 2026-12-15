package headless

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless/axe"
)

// TestListedURL holds #3075's promise: a listed address names its file, and
// never a query value or a reference's token.
func TestListedURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://h/img/hero-1280.webp":                        "/img/hero-1280.webp",
		"https://h/a.js?token=s3cr3t&v=2":                     "/a.js?token=&v=",
		"https://p.example.com/portal/refs/a1/tok?x=1":        "https://p.example.com/portal/refs/…?x=",
		"https://h/portal/refs/a1/tok":                        "/portal/refs/…",
		"https://p.example.com/api/v1/portal/content/abc.def": "https://p.example.com/api/v1/portal/content/…",
		"https://cdn.example.com/x.css?sig=abc#frag":          "https://cdn.example.com/x.css?sig=",
		"https://h/" + strings.Repeat("a", 2*maxFailedURL):    "/" + strings.Repeat("a", maxFailedURL-1) + "...",
	} {
		assert.Equal(t, want, ListedURL(raw, "h"), raw)
	}
}

func TestWriteRefused_NamesTheMethod(t *testing.T) {
	assert.Equal(t, "not sent: a page being captured makes no POST request", WriteRefused("post"))
	assert.Equal(t, "not sent: a page being captured makes no write request", WriteRefused("X\nY"))
	assert.Equal(t, "not sent: a page being captured makes no write request", WriteRefused(strings.Repeat("A", 40)))
}

func TestIsPageOrigin(t *testing.T) {
	assert.True(t, IsPageOrigin("https://t-abc"+originSuffix))
	for _, o := range []string{"", "null", "https://example.com", "http://t-abc" + originSuffix, "https://t-abc" + originSuffix + "/x", "https://render.invalid.example.com"} {
		assert.False(t, IsPageOrigin(o), o)
	}
}

// TestDrawn_ListsEachFileLoadedOnce: a page that asks lists each address it
// loaded once, with its status, bounded and counted.
func TestDrawn_ListsEachFileLoadedOnce(t *testing.T) {
	d := &drawn{asks: map[pausedAt]ask{}, seen: map[string]bool{}, failed: []FailedFile{}, loaded: &Loaded{Files: []LoadedFile{}}, loadedSeen: map[string]bool{}}
	answer := func(id, url string, status int) {
		p := pausedRequest{RequestID: id, FrameID: "f", ResourceType: "Image"}
		p.Request.URL = url
		d.asked("s", p, "h")
		d.answered("s", id, status, "")
	}
	answer("1", "https://h/a.png?t=1", http.StatusOK)
	answer("2", "https://h/a.png?t=2", http.StatusOK)
	answer("3", "https://h/gone.png", http.StatusNotFound)
	answer("4", "http://10.0.0.1/x.js", 0)
	got := d.loadedReport(&Loaded{Images: []ChosenImage{{Image: "img.hero", URL: "/a.png"}}, ImagesTotal: 1})
	assert.Equal(t, []LoadedFile{{URL: "/a.png?t=", Status: 200}, {URL: "/gone.png", Status: 404}}, got.Files)
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, 1, got.ImagesTotal)
	for i := range maxLoaded + 5 {
		answer(fmt.Sprint("n", i), fmt.Sprintf("https://h/%d.js", i), http.StatusOK)
	}
	got = d.loadedReport(nil)
	assert.Len(t, got.Files, maxLoaded)
	assert.Equal(t, maxLoaded+7, got.Total)
	assert.Nil(t, (&drawn{}).loadedReport(nil), "a page that did not ask lists nothing")
}

// reporting is a browser whose page answers the scroll, the images it chose
// and the accessibility rules as given.
func reporting(after []float64, chosen string, rules func(expr string) answer) func(call) answer {
	if after == nil {
		after = []float64{0, 0}
	}
	scrolls := 0
	base := looking(1280, 6000, nil, nil)
	return func(c call) answer {
		expr, _ := c.Params["expression"].(string)
		switch {
		case c.Method == "Page.getFrameTree":
			return ok(map[string]any{"frameTree": map[string]any{"frame": map[string]any{"id": "f1"}}})
		case c.Method == "Page.createIsolatedWorld":
			return ok(map[string]any{"executionContextId": 7})
		case expr == scrolled:
			scrolls++
			if scrolls > 1 {
				return ok(map[string]any{"result": map[string]any{"value": after}})
			}
			return ok(map[string]any{"result": map[string]any{"value": []float64{0, 0}}})
		case expr == chosenImages:
			return ok(map[string]any{"result": map[string]any{"value": chosen}})
		case c.Params["contextId"] == float64(7) && rules != nil:
			return rules(expr)
		}
		return base(c)
	}
}

// TestShot_KeepScrollDrawsWhereTheStepsLeftThePage holds #3075: scroll_y is
// where the steps left the page either way, and only keep_scroll draws it
// there.
func TestShot_KeepScrollDrawsWhereTheStepsLeftThePage(t *testing.T) {
	for _, keep := range []bool{false, true} {
		p := Page{Address: "/", Ready: "x", Width: 1280, Height: 800, KeepScroll: keep, Steps: []Step{{Action: StepClick, Selector: "a.foot"}}}
		got, calls, err := shotOf(t, reporting([]float64{0, 5200}, "", nil), p)
		require.NoError(t, err)
		assert.Equal(t, 5200, got.ScrollY)
		restore := `scrollTo({left:0,top:0,behavior:"instant"})`
		if keep {
			restore = `scrollTo({left:0,top:5200,behavior:"instant"})`
		}
		assert.True(t, slices.ContainsFunc(calls, func(cl call) bool {
			expr, _ := cl.Params["expression"].(string)
			return strings.Contains(expr, restore)
		}), "keep_scroll %v puts the page at %s", keep, restore)
		assert.Nil(t, got.Loaded)
		assert.Nil(t, got.Accessibility, "no rule runs without the flag")
		assert.False(t, has(calls, "Page.createIsolatedWorld") && slices.ContainsFunc(calls, func(cl call) bool { return cl.Params["worldName"] == a11yWorld }))
	}
}

func TestShot_WithoutStepsScrollYIsWhereThePageIs(t *testing.T) {
	got, _, err := shotOf(t, reporting(nil, "", nil), Page{Address: "/", Ready: "x", Width: 1280, Height: 800})
	require.NoError(t, err)
	assert.Equal(t, 0, got.ScrollY)
}

func TestShot_ListsTheImagesChosen(t *testing.T) {
	chosen, _ := json.Marshal([][2]string{{"img.hero", "https://t-1" + originSuffix + "/img/hero-1280.webp?v=9"}, {"img#\x00x", "https://cdn.example.com/a.png"}})
	p := Page{Address: "/", Ready: "x", Width: 1280, Height: 800, ListLoaded: true}
	fb := newFakeBrowser(t, reporting(nil, string(chosen), nil))
	got, err := New(fb.endpoint(), nil).Shot(context.Background(), p)
	require.NoError(t, err)
	require.NotNil(t, got.Loaded)
	assert.Equal(t, 2, got.Loaded.ImagesTotal)
	assert.Equal(t, "img#x", got.Loaded.Images[1].Image)
	assert.Equal(t, "https://cdn.example.com/a.png", got.Loaded.Images[1].URL)
	assert.True(t, strings.HasSuffix(got.Loaded.Images[0].URL, "/img/hero-1280.webp?v="), got.Loaded.Images[0].URL)
	assert.NotNil(t, got.Loaded.Files)

	_, _, err = shotOf(t, func(c call) answer {
		if c.Params["expression"] == chosenImages {
			return refused("no")
		}
		return reporting(nil, "", nil)(c)
	}, p)
	assert.Error(t, err)
}

// TestShot_RunsTheRulesInAWorldOfItsOwn holds #3076: the rule set is handed
// to an isolated world of the main frame over the protocol (so the page's
// Content-Security-Policy does not apply and nothing is fetched), and what it
// found is bounded and sorted.
func TestShot_RunsTheRulesInAWorldOfItsOwn(t *testing.T) {
	found, _ := json.Marshal([]any{
		[]any{"heading-order", "moderate", "Heading levels should only increase by one", 1, []string{"h4"}},
		[]any{"image-alt", "critical", "Images must have alternate text", 2, []string{"img.logo", "#x\x01y", `input[value="hunter2"]`, "img.d"}},
		[]any{"odd", "bogus", "x", 1, []string{}},
	})
	var evaluated []string
	p := Page{Address: "/", Ready: "x", Width: 1280, Height: 800, Accessibility: true}
	got, calls, err := shotOf(t, reporting(nil, "", func(expr string) answer {
		if expr == axe.Run || strings.HasPrefix(expr, axe.Source[:40]) {
			evaluated = append(evaluated, expr)
		}
		if expr == axe.Run {
			return ok(map[string]any{"result": map[string]any{"value": string(found)}})
		}
		return ok(map[string]any{"result": map[string]any{}})
	}), p)
	require.NoError(t, err)
	a := got.Accessibility
	require.NotNil(t, a)
	assert.Empty(t, a.Error)
	assert.Equal(t, 3, a.Total)
	assert.Equal(t, map[string]int{"critical": 1, "serious": 0, "moderate": 1, "minor": 1}, a.ByImpact)
	assert.Equal(t, "image-alt", a.Problems[0].Rule)
	assert.Equal(t, []string{"img.logo", "#xy", "input"}, a.Problems[0].Selectors, "three selectors, plain, with no field value")
	assert.Equal(t, "minor", a.Problems[2].Impact)
	require.Len(t, evaluated, 2)
	assert.True(t, strings.HasPrefix(evaluated[0], axe.Source[:40]), "the embedded rule set is handed over")
	worldAt := slices.IndexFunc(calls, func(c call) bool { return c.Params["worldName"] == a11yWorld })
	require.GreaterOrEqual(t, worldAt, 0, "the rules run in a world of their own")
	assert.Equal(t, "f1", calls[worldAt].Params["frameId"], "of the main frame")
	assert.Less(t, indexOf(calls, "Page.captureScreenshot", "page1"), worldAt, "the rules run after the picture")
}

func TestShot_ACheckThatCannotRunSaysSo(t *testing.T) {
	p := Page{Address: "/", Ready: "x", Width: 1280, Height: 800, Accessibility: true}
	for name, rules := range map[string]func(string) answer{
		"throws":     func(string) answer { return ok(map[string]any{"exceptionDetails": map[string]any{"text": "boom"}}) },
		"refused":    func(string) answer { return refused("no") },
		"not a list": func(string) answer { return ok(map[string]any{"result": map[string]any{"value": "{"}}) },
	} {
		got, _, err := shotOf(t, reporting(nil, "", rules), p)
		require.NoError(t, err, "the picture is still drawn: %s", name)
		assert.Equal(t, CheckFailed, got.Accessibility.Error, name)
		assert.NotNil(t, got.Accessibility.Problems)
	}
	got, _, err := shotOf(t, func(c call) answer {
		if c.Method == "Page.createIsolatedWorld" {
			return refused("no")
		}
		return reporting(nil, "", nil)(c)
	}, p)
	require.NoError(t, err)
	assert.Equal(t, CheckFailed, got.Accessibility.Error)
}

// An answer that is not a list of pairs lists no images and fails nothing.
func TestChosenPairs_ReadsOnlyAListOfPairs(t *testing.T) {
	pairs, ok := chosenPairs(`[["img#hero","https://x/a.png"]]`)
	assert.True(t, ok)
	assert.Equal(t, [][2]string{{"img#hero", "https://x/a.png"}}, pairs)
	_, ok = chosenPairs(`{"not":"pairs"}`)
	assert.False(t, ok)
}
