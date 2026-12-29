package sitecapture

import (
	"cmp"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

func TestStep_ReadsEveryFormItIsWrittenIn(t *testing.T) {
	var steps []Step
	require.NoError(t, json.Unmarshal([]byte(`[
		{"click": "#open-menu"},
		{"wait_for": ".menu"},
		{"fill": "#q", "value": "orders"},
		{"action": "click", "selector": "#go"},
		{"action": "fill", "selector": "#name", "value": ""}
	]`), &steps))
	assert.Equal(t, []headless.Step{
		{Action: headless.StepClick, Selector: "#open-menu"},
		{Action: headless.StepWaitFor, Selector: ".menu"},
		{Action: headless.StepFill, Selector: "#q", Value: "orders"},
		{Action: headless.StepClick, Selector: "#go"},
		{Action: headless.StepFill, Selector: "#name"},
	}, []headless.Step{steps[0].Step, steps[1].Step, steps[2].Step, steps[3].Step, steps[4].Step})
	for _, bad := range []string{`{"click": "#a", "wait_for": ".b"}`, `{"click": "#a", "action": "click"}`, `"#a"`, `{"click": 3}`} {
		var s Step
		assert.ErrorIs(t, json.Unmarshal([]byte(bad), &s), errStepForm, bad)
	}
}

func TestStep_IsWrittenWithoutTheTextItTypes(t *testing.T) {
	b, err := json.Marshal(Step{headless.Step{Action: headless.StepFill, Selector: "#q", Value: "private"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"fill": "#q"}`, string(b))
}

func TestLook_Check(t *testing.T) {
	click := func(sel string) Step { return Step{headless.Step{Action: headless.StepClick, Selector: sel}} }
	many := make([]Step, MaxSteps+1)
	for i := range many {
		many[i] = click("#a")
	}
	for _, c := range []struct {
		look Look
		want string
	}{
		{Look{}, ""},
		{Look{ClipSelector: ".hero", OutputWidth: 400, Format: FormatWebP, Quality: 70, Steps: []Step{click("#a")}, ColorScheme: SchemeDark}, ""},
		{Look{Clip: &headless.Rect{Width: 10, Height: 10}, Format: FormatJPEG}, ""},
		{Look{ColorScheme: "sepia"}, "color_scheme is light or dark"},
		{Look{ClipSelector: ".a", Clip: &headless.Rect{Width: 1, Height: 1}}, "not both"},
		{Look{ClipSelector: "  "}, "clip_selector is a CSS selector"},
		{Look{ClipSelector: strings.Repeat("a", maxSelector+1)}, "clip_selector is a CSS selector"},
		{Look{Clip: &headless.Rect{X: -1, Width: 1, Height: 1}}, "clip is a region"},
		{Look{Clip: &headless.Rect{Width: 0, Height: 1}}, "clip is a region"},
		{Look{Clip: &headless.Rect{Width: maxClipSide + 1, Height: 1}}, "clip is a region"},
		{Look{OutputWidth: 8}, "output_width is a width"},
		{Look{OutputWidth: 5000}, "output_width is a width"},
		{Look{Format: "gif"}, "format is png, jpeg or webp"},
		{Look{Quality: 50}, "quality is 1 to 100"},
		{Look{Format: FormatPNG, Quality: 50}, "quality is 1 to 100"},
		{Look{Format: FormatJPEG, Quality: 101}, "quality is 1 to 100"},
		{Look{Steps: many}, "at most 10 steps"},
		{Look{Steps: []Step{{headless.Step{Action: "hover", Selector: "#a"}}}}, "step 1: each step is"},
		{Look{Steps: []Step{click("")}}, "step 1: the selector"},
		{Look{Steps: []Step{{headless.Step{Action: headless.StepClick, Selector: "#a", Value: "x"}}}}, "only a fill step takes a value"},
		{Look{Steps: []Step{{headless.Step{Action: headless.StepFill, Selector: "#a", Value: strings.Repeat("v", maxValue+1)}}}}, "types at most"},
	} {
		err := c.look.Check()
		if c.want == "" {
			assert.NoError(t, err)
			continue
		}
		assert.Contains(t, refusal(t, err), c.want)
		assert.NotContains(t, refusal(t, err), "vvvv")
	}
}

func TestLook_Apply(t *testing.T) {
	p := headless.Page{Steps: []headless.Step{{Action: "stale"}}}
	clip := &headless.Rect{Width: 5, Height: 6}
	Look{Clip: clip, OutputWidth: 100, Format: FormatJPEG, Quality: 9, Steps: []Step{{headless.Step{Action: headless.StepClick, Selector: "#a"}}}, ColorScheme: SchemeDark}.Apply(&p)
	assert.True(t, p.Dark)
	assert.Same(t, clip, p.Clip)
	assert.Equal(t, []any{100, FormatJPEG, 9}, []any{p.OutputWidth, p.Format, p.Quality})
	assert.Equal(t, []headless.Step{{Action: headless.StepClick, Selector: "#a"}}, p.Steps)
	Look{}.Apply(&p)
	assert.False(t, p.Dark)
	assert.Nil(t, p.Steps)
}

func TestExtension(t *testing.T) {
	assert.Equal(t, ".png", Extension("image/png"))
	assert.Equal(t, ".jpg", Extension("image/jpeg"))
	assert.Equal(t, ".webp", Extension("image/webp"))
	assert.Empty(t, Extension("text/html"))
}

func TestOptionsSchema_NamesEveryArgument(t *testing.T) {
	props := map[string]any{}
	OptionsSchema(props, "capture: ")
	for _, k := range []string{"size", "clip_selector", "clip", "output_width", "format", "quality", "loaded", "accessibility", "steps"} {
		require.Contains(t, props, k)
		desc, _ := props[k].(map[string]any)["description"].(string)
		assert.True(t, strings.HasPrefix(desc, "capture: "), k)
	}
	assert.Len(t, props, 9)
}

// A size is a named screen or a width and height within the limits, and a
// refusal says them (#3693).
func TestScreen_ASizeInPixels(t *testing.T) {
	for size, want := range map[string]tilepage.View{
		"1100x800": {Width: 1100, Height: 800}, "320x480": {Width: 320, Height: 480, Phone: true}, "2560x2000": {Width: 2560, Height: 2000},
		"820x700": {Width: 820, Height: 700, Phone: true}, "821x700": {Width: 821, Height: 700},
	} {
		v, name, ok := Screen(size)
		require.True(t, ok, size)
		assert.Equal(t, want, v, size)
		assert.Equal(t, size, name)
		assert.Regexp(t, SizePattern, size)
	}
	for _, size := range []string{"319x800", "2561x800", "1100x479", "1100x2001", "1100", "1100x", "x800", "0390x800", "1100X800", "1100x800x2", "-400x800", " 1100x800", "99999x800"} {
		_, _, err := ScreenOf(size, 0, 0)
		require.Error(t, err, size)
		assert.Contains(t, err.Error(), "320 to 2560 wide and 480 to 2000 tall", size)
	}
	views, err := screensOf(Request{Sizes: []string{SizePhone, "1100x800", "1100x800"}})
	require.NoError(t, err)
	require.Len(t, views, 2, "a size named twice is drawn once")
	assert.Equal(t, []string{SizePhone, "1100x800"}, []string{views[0].size, views[1].size})
	_, err = screensOf(Request{Sizes: []string{SizePhone, "1100x100"}})
	assert.ErrorContains(t, err, "480 to 2000 tall")
	_, err = screensOf(Request{Sizes: []string{"400x800", "500x800", "600x800", "700x800"}})
	assert.ErrorContains(t, err, "at most 3 sizes; this call lists 4")
}

func TestCapture_DrawsThePageAsItsLookAsks(t *testing.T) {
	f, s := newFakes()
	look := Look{ClipSelector: ".hero", Format: FormatWebP, OutputWidth: 400, Steps: []Step{{headless.Step{Action: headless.StepFill, Selector: "#q", Value: "orders"}}}, ColorScheme: SchemeDark}
	_, err := s.Capture(as("x"), pat, Request{Site: "news", Look: look})
	require.NoError(t, err)
	require.Len(t, f.drawn, 1)
	assert.True(t, f.drawn[0].Dark)
	assert.Equal(t, ".hero", f.drawn[0].ClipSelector)
	assert.Equal(t, FormatWebP, f.drawn[0].Format)
	assert.Equal(t, []headless.Step{{Action: headless.StepFill, Selector: "#q", Value: "orders"}}, f.drawn[0].Steps)

	_, err = s.Capture(as("x"), pat, Request{Site: "news", Look: Look{Options: Options{Format: "gif"}}})
	assert.Contains(t, refusal(t, err), "format is png")
	assert.Len(t, f.drawn, 1, "a look that cannot be drawn is refused before the renderer")

	f.err["shot"] = &headless.PageError{Msg: `clip_selector ".hero" matches no element on the page`}
	_, err = s.Capture(as("x"), pat, Request{Site: "news", Look: Look{Options: Options{ClipSelector: ".hero"}}})
	assert.Equal(t, `clip_selector ".hero" matches no element on the page`, refusal(t, err))
}

// TestLook_Screen holds #3075's bounds: a width from 320 to 2560 and a height
// from 480 to 2000, each refused naming its limits, the height with a width or
// without one (#3228); and a width is never given with a size, naming both.
func TestLook_Screen(t *testing.T) {
	for _, c := range []struct {
		look Look
		want string
	}{
		{Look{Width: MinWidth}, ""},
		{Look{Width: MaxWidth, Height: MaxHeight}, ""},
		{Look{Width: 1100, Height: MinHeight}, ""},
		{Look{Width: MinWidth - 1}, "from 320 to 2560"},
		{Look{Width: MaxWidth + 1}, "from 320 to 2560"},
		{Look{Width: 1100, Height: MinHeight - 1}, "from 480 to 2000"},
		{Look{Width: 1100, Height: MaxHeight + 1}, "from 480 to 2000"},
		{Look{Height: 900}, ""},
		{Look{Height: 200}, "from 480 to 2000"},
		{Look{Height: 5000}, "from 480 to 2000"},
	} {
		err := c.look.Check()
		if c.want == "" {
			assert.NoError(t, err, c.look)
			continue
		}
		assert.Contains(t, refusal(t, err), c.want)
	}
	assert.NoError(t, Look{}.CheckSize(SizePhone, nil))
	assert.NoError(t, Look{Width: 1100}.CheckSize("", nil))
	assert.Equal(t, "give size or width, not both", refusal(t, Look{Width: 1100}.CheckSize(SizePhone, nil)))
	assert.Equal(t, "give sizes or width, not both", refusal(t, Look{Width: 1100}.CheckSize("", []string{SizePhone})))
}

func TestLook_ApplyReports(t *testing.T) {
	var p headless.Page
	Look{Loaded: true, Accessibility: true, KeepScroll: true}.Apply(&p)
	assert.True(t, p.KeepScroll && p.ListLoaded && p.Accessibility)
	Look{}.Apply(&p)
	assert.False(t, p.KeepScroll || p.ListLoaded || p.Accessibility)
}

func TestScreenOf(t *testing.T) {
	v, name, err := ScreenOf("", 1100, 0)
	require.NoError(t, err)
	assert.Equal(t, "1100px", name)
	assert.Equal(t, []any{1100, 800, false}, []any{v.Width, v.Height, v.Phone})
	v, _, err = ScreenOf("", 400, 900)
	require.NoError(t, err)
	assert.Equal(t, []any{400, 900, true}, []any{v.Width, v.Height, v.Phone}, "a narrow screen is drawn as a touch screen")
	v, name, err = ScreenOf(SizeTablet, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, []any{SizeTablet, 820}, []any{name, v.Width})
	_, _, err = ScreenOf("watch", 0, 0)
	assert.Contains(t, refusal(t, err), "size is")
	_, _, err = ScreenOf("watch", 0, 900)
	assert.Contains(t, refusal(t, err), "size is")

	// A height leaves a named size everything else it means (#3228).
	for size, want := range map[string]tilepage.View{
		SizePhone:   {Width: 390, Height: 1400, Phone: true},
		SizeTablet:  {Width: 820, Height: 1400, Phone: true},
		SizeDesktop: {Width: 1280, Height: 1400},
		"":          {Width: 1280, Height: 1400},
	} {
		v, name, err := ScreenOf(size, 0, 1400)
		require.NoError(t, err, size)
		assert.Equal(t, want, v, size)
		assert.Equal(t, cmp.Or(size, SizeDesktop), name)
	}
}

// TestCapture_DrawsAtAWidthAndReportsWhatItFound holds #3075 and #3076 on a
// site page: a width is the screen the page is drawn at, and scroll_y, the
// files it loaded and what the rules found are answered with the picture.
func TestCapture_DrawsAtAWidthAndReportsWhatItFound(t *testing.T) {
	f, s := newFakes()
	f.shot = headless.Shot{
		Status: http.StatusOK, PageWidth: 1100, ScrollY: 2310, ScrollX: 0,
		Loaded:        &headless.Loaded{Files: []headless.LoadedFile{{URL: "/", Status: 200}}, Total: 1, Images: []headless.ChosenImage{}},
		Accessibility: &headless.Accessibility{Problems: []headless.Problem{{Rule: "image-alt", Impact: "serious"}}, Total: 1, ByImpact: map[string]int{"serious": 1}},
	}
	got, err := s.Capture(as("x"), pat, Request{Site: "news", Look: Look{Options: Options{Loaded: true, Accessibility: true}, Width: 1100, KeepScroll: true}})
	require.NoError(t, err)
	require.Len(t, f.views, 1)
	assert.Equal(t, []int{1100, 800}, []int{f.views[0].Width, f.views[0].Height})
	assert.Equal(t, "https://news--dev.pages.example", f.views[0].Origin, "the page is drawn as from its environment's address")
	assert.True(t, f.drawn[0].KeepScroll && f.drawn[0].ListLoaded && f.drawn[0].Accessibility)
	assert.Equal(t, "1100px", got.Size)
	assert.Equal(t, 2310, got.ScrollY)
	assert.Equal(t, f.shot.Loaded, got.Loaded)
	assert.Equal(t, f.shot.Accessibility, got.Accessibility)
	assert.Contains(t, got.Notes, "Accessibility: 1 problem.")
	assert.Empty(t, got.Pictures, "one picture is the answer itself")

	got, err = s.Capture(as("x"), pat, Request{Site: "news", Sizes: []string{SizePhone, SizeDesktop}, Look: Look{Options: Options{Accessibility: true}}})
	require.NoError(t, err)
	require.Len(t, got.Pictures, 2)
	for _, p := range got.Pictures {
		assert.Equal(t, 2310, p.ScrollY, p.Size)
		assert.Equal(t, f.shot.Accessibility, p.Accessibility, "each size its own check: %s", p.Size)
	}
	f.drawn, f.views = f.drawn[:1], f.views[:1]

	_, err = s.Capture(as("x"), pat, Request{Site: "news", Size: SizePhone, Look: Look{Width: 1100}})
	assert.Equal(t, "give size or width, not both", refusal(t, err))
	_, err = s.Capture(as("x"), pat, Request{Site: "news", Look: Look{Width: 100}})
	assert.Contains(t, refusal(t, err), "from 320 to 2560")
	assert.Len(t, f.drawn, 1, "a refused screen never reaches the renderer")

	_, err = s.Capture(as("x"), pat, Request{Site: "news", Environment: "prod"})
	require.NoError(t, err)
	assert.Empty(t, f.views[1].Origin, "an environment with no address is drawn as from nowhere")
}

func TestReportNotes(t *testing.T) {
	for _, c := range []struct {
		a    *headless.Accessibility
		want []string
	}{
		{nil, nil},
		{&headless.Accessibility{Error: headless.CheckFailed}, []string{"Accessibility: The check could not run on this page."}},
		{&headless.Accessibility{}, []string{"Accessibility: the rules found no problem."}},
		{&headless.Accessibility{Total: 3, Problems: make([]headless.Problem, 3)}, []string{"Accessibility: 3 problems."}},
		{&headless.Accessibility{Total: 212, Problems: make([]headless.Problem, 100)}, []string{"Accessibility: 212 problems, the first 100 listed."}},
	} {
		assert.Equal(t, c.want, ReportNotes(&headless.Shot{Accessibility: c.a}))
	}
}
