package headless

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// looking is a browser whose page is w by h, whose steps resolve to what step
// answers for their expression, and whose element rect is rect.
func looking(w, h int, step func(expr string) answer, rect any) func(call) answer {
	return happy(map[string]func(call) answer{
		"Runtime.evaluate": func(c call) answer {
			expr, _ := c.Params["expression"].(string)
			switch {
			case expr == measure:
				return ok(map[string]any{"result": map[string]any{"value": []int{w, h}}})
			case expr == scrolled:
				return ok(map[string]any{"result": map[string]any{"value": []int{0, 0}}})
			case strings.Contains(expr, "r.left+scrollX"):
				return ok(map[string]any{"result": map[string]any{"value": rect}})
			case step != nil && strings.Contains(expr, "querySelector"):
				return step(expr)
			}
			return ok(map[string]any{"result": map[string]any{"value": ""}})
		},
		"Page.captureScreenshot": func(call) answer { return ok(map[string]any{"data": shot}) },
	})
}

func shotOf(t *testing.T, reply func(call) answer, p Page) (*Shot, []call, error) {
	t.Helper()
	fb := newFakeBrowser(t, reply)
	got, err := New(fb.endpoint(), nil).Shot(context.Background(), p)
	calls := fb.waitFor(func(cs []call) bool { return has(cs, "Target.disposeBrowserContext") })
	return got, calls, err
}

func TestShot_LoadsThePageOverHTTPS(t *testing.T) {
	_, calls, err := shotOf(t, looking(100, 100, nil, nil), Page{Address: "/", Ready: "x", Width: 100, Height: 100})
	require.NoError(t, err)
	address, _ := find(t, calls, "Page.navigate", "page1").Params["url"].(string)
	assert.True(t, strings.HasPrefix(address, "https://t-"), address)
}

func TestShot_ClipsToAnElementAtTheOutputWidthInTheFormatAsked(t *testing.T) {
	got, calls, err := shotOf(t, looking(1280, 3000, nil, []float64{10, 1200, 600, 300}), Page{
		Address: "/", Ready: "x", Width: 1280, Height: 800,
		ClipSelector: ".hero", OutputWidth: 400, Format: FormatWebP, Quality: 60,
	})
	require.NoError(t, err)
	assert.Equal(t, []int{400, 200}, []int{got.Width, got.Height})
	assert.Equal(t, "image/webp", got.ContentType)
	params := find(t, calls, "Page.captureScreenshot", "page1").Params
	assert.Equal(t, "webp", params["format"])
	assert.InDelta(t, 60, params["quality"], 0)
	assert.Equal(t, true, params["captureBeyondViewport"])
	clip, _ := params["clip"].(map[string]any)
	assert.InDelta(t, 1200, clip["y"], 0)
	assert.InDelta(t, 400.0/600.0, clip["scale"], 1e-9)
}

func TestShot_ClipsToARegion(t *testing.T) {
	got, calls, err := shotOf(t, looking(1280, 800, nil, nil), Page{
		Address: "/", Ready: "x", Width: 1280, Height: 800, Clip: &Rect{X: 5, Y: 6, Width: 300, Height: 100}, Format: formatJPEG,
	})
	require.NoError(t, err)
	assert.Equal(t, []int{300, 100}, []int{got.Width, got.Height})
	assert.Equal(t, "image/jpeg", got.ContentType)
	assert.InDelta(t, jpegQuality, find(t, calls, "Page.captureScreenshot", "page1").Params["quality"], 0)
}

func TestShot_AClipSelectorThatMatchesNothingIsRefusedNamingIt(t *testing.T) {
	for name, c := range map[string]struct {
		rect  any
		throw bool
		want  string
	}{
		"none":    {nil, false, `clip_selector ".hero" matches no element on the page`},
		"no size": {[]float64{0, 0, 0, 10}, false, `clip_selector ".hero" matches an element with no size`},
		"invalid": {nil, true, `clip_selector ".hero" is not a valid CSS selector`},
	} {
		t.Run(name, func(t *testing.T) {
			reply := looking(10, 10, nil, c.rect)
			if c.throw {
				base := reply
				reply = func(cl call) answer {
					if expr, _ := cl.Params["expression"].(string); strings.Contains(expr, "r.left+scrollX") {
						return ok(map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "SyntaxError: '.hero' is not a valid selector."}}})
					}
					return base(cl)
				}
			}
			_, _, err := shotOf(t, reply, Page{Address: "/", Ready: "x", Width: 10, Height: 10, ClipSelector: ".hero"})
			var pe *PageError
			require.ErrorAs(t, err, &pe)
			assert.Equal(t, c.want, pe.Msg)
		})
	}
}

func TestShot_TakesItsStepsInOrderBeforeThePicture(t *testing.T) {
	var asked []string
	_, calls, err := shotOf(t, looking(10, 10, func(expr string) answer {
		asked = append(asked, expr)
		return ok(map[string]any{"result": map[string]any{"value": ""}})
	}, nil), Page{
		Address: "/", Ready: "x", Width: 10, Height: 10, Quiet: 1, QuietMax: 1,
		Steps: []Step{{Action: StepFill, Selector: "#q", Value: "secret-typed"}, {Action: StepClick, Selector: "#open-menu"}, {Action: StepWaitFor, Selector: ".menu"}},
	})
	require.NoError(t, err)
	require.Len(t, asked, 3)
	assert.Contains(t, asked[0], `"secret-typed"`)
	assert.Contains(t, asked[1], `.click()`)
	assert.Contains(t, asked[2], `setTimeout`)
	assert.Contains(t, asked[2], `getBoundingClientRect`, "wait_for waits for the element to be shown")
	assert.Contains(t, asked[2], `visibility!=="hidden"`)
	assert.Less(t, indexOf(calls, "Runtime.evaluate", "page1"), indexOf(calls, "Page.captureScreenshot", "page1"))
}

func TestShot_AStepThatFailsNamesTheStepAndNeverTheValue(t *testing.T) {
	for answerValue, want := range map[string]string{
		"none":    `step 1 (fill "#q") matches no element on the page`,
		"notext":  `step 1 (fill "#q") matches an element that takes no text`,
		"timeout": `step 1 (fill "#q") did not appear within 10 seconds`,
		"odd":     `step 1 (fill "#q") could not be done on the page`,
	} {
		_, _, err := shotOf(t, looking(10, 10, func(string) answer {
			return ok(map[string]any{"result": map[string]any{"value": answerValue}})
		}, nil), Page{Address: "/", Ready: "x", Width: 10, Height: 10, Steps: []Step{{Action: StepFill, Selector: "#q", Value: "secret-typed"}}})
		var pe *PageError
		require.ErrorAs(t, err, &pe)
		assert.Equal(t, want, pe.Msg)
		assert.NotContains(t, err.Error(), "secret-typed")
	}
}

func TestShot_AStepThatThrowsSaysWhyWithoutThePagesWords(t *testing.T) {
	for desc, want := range map[string]string{
		"SyntaxError: '##' is not a valid selector.":  `step 1 (click "##") is not a valid CSS selector`,
		"Error: the page said secret-typed somewhere": `step 1 (click "##") failed on the page`,
	} {
		_, _, err := shotOf(t, looking(10, 10, func(string) answer {
			return ok(map[string]any{"exceptionDetails": map[string]any{"exception": map[string]any{"description": desc}}})
		}, nil), Page{Address: "/", Ready: "x", Width: 10, Height: 10, Steps: []Step{{Action: StepClick, Selector: "##"}}})
		var pe *PageError
		require.ErrorAs(t, err, &pe)
		assert.Equal(t, want, pe.Msg)
	}
}

func TestShot_AStepTheRendererRefusesFails(t *testing.T) {
	_, _, err := shotOf(t, looking(10, 10, func(string) answer { return refused("gone") }, nil),
		Page{Address: "/", Ready: "x", Width: 10, Height: 10, Steps: []Step{{Action: StepWaitFor, Selector: ".x"}}})
	require.Error(t, err)
	var pe *PageError
	assert.False(t, errors.As(err, &pe))
}

func TestShownSelector_IsQuotedAndCut(t *testing.T) {
	assert.Equal(t, `"a\"b"`, shownSelector(`a"b`))
	long := shownSelector(strings.Repeat("x", 500))
	assert.True(t, strings.HasSuffix(long, `..."`))
	assert.Less(t, len(long), 210)
}

func TestStepScript_KeepsTheCallersTextAString(t *testing.T) {
	s := stepScript(Step{Action: StepFill, Selector: `"]);alert(1);//`, Value: "</script> "})
	assert.Contains(t, s, `"\"]);alert(1);//"`)
	assert.NotContains(t, s, "</script>")
	assert.NotContains(t, s, " ")
}

func TestPage_FormatAndQuality(t *testing.T) {
	assert.Equal(t, formatPNG, Page{}.format())
	assert.Equal(t, formatPNG, Page{Format: "gif"}.format())
	assert.Equal(t, formatJPEG, Page{Format: formatJPEG}.format())
	assert.Equal(t, jpegQuality, Page{Quality: 0}.quality())
	assert.Equal(t, jpegQuality, Page{Quality: 101}.quality())
	assert.Equal(t, 55, Page{Quality: 55}.quality())
}

func TestOwnPath_ListsTheOwnOriginByPath(t *testing.T) {
	assert.Equal(t, "/a.css", ownPath("https://t-1.render.invalid/a.css", "t-1.render.invalid"))
	assert.Equal(t, "/b.css", ownPath("http://t-1.render.invalid/b.css", "t-1.render.invalid"))
	assert.Equal(t, "https://cdn.example.com/c.js", ownPath("https://cdn.example.com/c.js", "t-1.render.invalid"))
}

// TestDrawnWhole_APartMissingIsReportedBeforeAnyStep: a child that could not
// be armed, then a file that could not be fetched, fail the draw before the
// page's steps are taken.
func TestDrawnWhole_APartMissingIsReportedBeforeAnyStep(t *testing.T) {
	armed := errors.New("a frame could not be armed")
	rs := &render{armErr: armed, missing: []string{"/logo.png"}, page: Page{Steps: []Step{{Action: StepClick, Selector: "#x"}}}}
	if err := rs.drawnWhole(t.Context(), "s"); !errors.Is(err, armed) {
		t.Fatalf("arming: %v", err)
	}
	rs.armErr = nil
	if err := rs.drawnWhole(t.Context(), "s"); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("a missing file: %v", err)
	}
}

// TestExceptionDetails_Text names the exception's description, else the words.
func TestExceptionDetails_Text(t *testing.T) {
	d := &exceptionDetails{Text: "Uncaught"}
	if d.text() != "Uncaught" {
		t.Errorf("text: %q", d.text())
	}
	d.Exception = &struct {
		Description string `json:"description"`
	}{Description: "SyntaxError: bad selector"}
	if d.text() != "SyntaxError: bad selector" {
		t.Errorf("description: %q", d.text())
	}
}
