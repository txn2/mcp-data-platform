package sitecapture

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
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
		{Look{ColorScheme: SchemeDark, ClipSelector: ".hero", OutputWidth: 400, Format: FormatWebP, Quality: 70, Steps: []Step{click("#a")}}, ""},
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
	Look{
		ColorScheme: SchemeDark, Clip: clip, OutputWidth: 100, Format: FormatJPEG, Quality: 9,
		Steps: []Step{{headless.Step{Action: headless.StepClick, Selector: "#a"}}},
	}.Apply(&p)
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

func TestLookSchema_NamesEveryArgument(t *testing.T) {
	props := map[string]any{}
	LookSchema(props, "capture: ")
	for _, k := range []string{"color_scheme", "clip_selector", "clip", "output_width", "format", "quality", "steps"} {
		require.Contains(t, props, k)
		desc, _ := props[k].(map[string]any)["description"].(string)
		assert.True(t, strings.HasPrefix(desc, "capture: "), k)
	}
}

func TestCapture_DrawsThePageAsItsLookAsks(t *testing.T) {
	f, s := newFakes()
	look := Look{
		ColorScheme: SchemeDark, ClipSelector: ".hero", Format: FormatWebP, OutputWidth: 400,
		Steps: []Step{{headless.Step{Action: headless.StepFill, Selector: "#q", Value: "orders"}}},
	}
	_, err := s.Capture(as("x"), pat, Request{Site: "news", Look: look})
	require.NoError(t, err)
	require.Len(t, f.drawn, 1)
	assert.True(t, f.drawn[0].Dark)
	assert.Equal(t, ".hero", f.drawn[0].ClipSelector)
	assert.Equal(t, FormatWebP, f.drawn[0].Format)
	assert.Equal(t, []headless.Step{{Action: headless.StepFill, Selector: "#q", Value: "orders"}}, f.drawn[0].Steps)

	_, err = s.Capture(as("x"), pat, Request{Site: "news", Look: Look{Format: "gif"}})
	assert.Contains(t, refusal(t, err), "format is png")
	assert.Len(t, f.drawn, 1, "a look that cannot be drawn is refused before the renderer")

	f.err["shot"] = &headless.PageError{Msg: `clip_selector ".hero" matches no element on the page`}
	_, err = s.Capture(as("x"), pat, Request{Site: "news", Look: Look{ClipSelector: ".hero"}})
	assert.Equal(t, `clip_selector ".hero" matches no element on the page`, refusal(t, err))
}
