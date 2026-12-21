package sitecapture

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/headless"
)

// The color schemes a page is drawn in.
const (
	SchemeLight = "light"
	SchemeDark  = "dark"
)

// The picture formats a capture takes.
const (
	FormatPNG  = "png"
	FormatJPEG = "jpeg"
	FormatWebP = headless.FormatWebP
)

const (
	// MaxSteps is how many steps one capture takes before its picture.
	MaxSteps = 10
	// maxSelector bounds a CSS selector a step or a clip names.
	maxSelector = 500
	// maxValue bounds the text a fill step types.
	maxValue = 10_000
	// minOutputWidth and maxOutputWidth bound a picture's width in pixels.
	minOutputWidth, maxOutputWidth = 16, 4000
	// maxClipSide bounds a region's width and height in CSS pixels.
	maxClipSide = 10_000
	// maxQuality is the highest quality a jpeg or webp picture takes.
	maxQuality = 100
	// MinWidth is the narrowest screen a look takes, in CSS pixels (#3075).
	MinWidth = 320
	// MaxWidth is the widest screen a look takes, in CSS pixels.
	MaxWidth = 2560
	// MinHeight is the shortest screen a look takes, in CSS pixels.
	MinHeight = 480
	// MaxHeight is the tallest screen a look takes, in CSS pixels.
	MaxHeight = 2000

	// keyDescription is the schema key of an argument's description.
	keyDescription = "description"
	keyType        = "type"
	keyEnum        = "enum"
)

// Look is how a captured page is drawn beyond its screen (#3029): its color
// scheme, the part of it in the picture, the picture's width and format, and
// what is done on the page first. The zero Look draws what a capture drew
// before it.
type Look struct {
	ColorScheme  string         `json:"color_scheme,omitempty"`
	ClipSelector string         `json:"clip_selector,omitempty"`
	Clip         *headless.Rect `json:"clip,omitempty"`
	OutputWidth  int            `json:"output_width,omitempty"`
	Format       string         `json:"format,omitempty"`
	Quality      int            `json:"quality,omitempty"`
	Steps        []Step         `json:"steps,omitempty"`
	// Width, in place of a size, is the width of the screen the page is
	// drawn at in CSS pixels (#3075). Height is its height, with a width or a
	// size (#3228): the size's own when it is not given, and a desktop's for
	// a width.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// KeepScroll draws the screen where the page is after the steps
	// (#3075).
	KeepScroll bool `json:"keep_scroll,omitempty"`
	// Loaded lists the files the page loaded and the file each image on the
	// screen chose (#3075).
	Loaded bool `json:"loaded,omitempty"`
	// Accessibility runs the accessibility rule set on the page as drawn,
	// after its steps (#3076).
	Accessibility bool `json:"accessibility,omitempty"`
}

// Step is one thing done on the page before its picture: {"click": "#open"},
// {"wait_for": ".menu"} or {"fill": "#q", "value": "orders"}, or the same
// with action and selector named, {"action": "click", "selector": "#open"}.
type Step struct{ headless.Step }

// stepForm is every key a step is written with.
type stepForm struct {
	Action   string  `json:"action"`
	Selector string  `json:"selector"`
	Value    *string `json:"value"`
	Fill     string  `json:"fill"`
	Click    string  `json:"click"`
	WaitFor  string  `json:"wait_for"`
}

// errStepForm is the refusal of a step written in no form a step takes.
var errStepForm = errors.New(`each step is {"click": "<selector>"}, {"wait_for": "<selector>"} or {"fill": "<selector>", "value": "<text>"}`)

// UnmarshalJSON reads a step in either form.
func (s *Step) UnmarshalJSON(b []byte) error {
	var f stepForm
	if err := json.Unmarshal(b, &f); err != nil {
		return errStepForm
	}
	if f.Value != nil {
		s.Value = *f.Value
	}
	short := 0
	for action, sel := range map[string]string{headless.StepFill: f.Fill, headless.StepClick: f.Click, headless.StepWaitFor: f.WaitFor} {
		if sel != "" {
			short++
			s.Action, s.Selector = action, sel
		}
	}
	switch {
	case short > 1 || (short == 1 && (f.Action != "" || f.Selector != "")):
		return errStepForm
	case short == 0:
		s.Action, s.Selector = f.Action, f.Selector
	}
	return nil
}

// MarshalJSON writes a step in its short form, without the value it types.
func (s Step) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{s.Action: s.Selector}) //nolint:wrapcheck // a map of strings always encodes
}

// Check refuses a look a capture cannot draw, saying what it takes.
func (l Look) Check() error {
	for _, check := range []func() error{l.checkScheme, l.checkClip, l.checkOutput, l.checkSteps, l.checkScreen} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// CheckFullPage refuses a full page asked for with a part of it: each says how
// much of the page the picture holds (#3066).
func (l Look) CheckFullPage(fullPage bool) error {
	switch {
	case !fullPage:
		return nil
	case l.Clip != nil:
		return refused("give full_page or clip, not both")
	case l.ClipSelector != "":
		return refused("give full_page or clip_selector, not both")
	}
	return nil
}

func (l Look) checkScheme() error {
	switch l.ColorScheme {
	case "", SchemeLight, SchemeDark:
		return nil
	}
	return refused("color_scheme is light or dark")
}

func (l Look) checkClip() error {
	if l.ClipSelector != "" && l.Clip != nil {
		return refused("give clip_selector or clip, not both")
	}
	if len(l.ClipSelector) > maxSelector || (l.ClipSelector != "" && strings.TrimSpace(l.ClipSelector) == "") {
		return refused("clip_selector is a CSS selector of at most %d characters", maxSelector)
	}
	if l.Clip != nil && !onThePage(*l.Clip) {
		return refused("clip is a region of the page in CSS pixels: x and y from 0, width and height above 0 and at most %d", maxClipSide)
	}
	return nil
}

// onThePage reports whether c is a region a capture can draw.
func onThePage(c headless.Rect) bool {
	return c.X >= 0 && c.Y >= 0 && c.Width > 0 && c.Height > 0 && c.Width <= maxClipSide && c.Height <= maxClipSide
}

func (l Look) checkOutput() error {
	for _, check := range []func() error{l.checkWidth, l.checkFormat, l.checkQuality} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (l Look) checkWidth() error {
	if l.OutputWidth != 0 && (l.OutputWidth < minOutputWidth || l.OutputWidth > maxOutputWidth) {
		return refused("output_width is a width in pixels from %d to %d", minOutputWidth, maxOutputWidth)
	}
	return nil
}

func (l Look) checkFormat() error {
	switch l.Format {
	case "", FormatPNG, FormatJPEG, FormatWebP:
		return nil
	}
	return refused("format is png, jpeg or webp")
}

// checkQuality refuses a quality out of range, or one given for a picture
// that is not lossy.
func (l Look) checkQuality() error {
	if l.Quality == 0 {
		return nil
	}
	if l.Quality < 1 || l.Quality > maxQuality || l.Format == "" || l.Format == FormatPNG {
		return refused("quality is 1 to %d, for format jpeg or webp", maxQuality)
	}
	return nil
}

// WidthRefusal and HeightRefusal are the answers to a screen out of bounds.
var (
	WidthRefusal  = fmt.Sprintf("width is a screen's width in CSS pixels, from %d to %d", MinWidth, MaxWidth)
	HeightRefusal = fmt.Sprintf("height is a screen's height in CSS pixels, from %d to %d", MinHeight, MaxHeight)
)

// checkScreen refuses a width or a height out of bounds.
func (l Look) checkScreen() error {
	if l.Width != 0 && (l.Width < MinWidth || l.Width > MaxWidth) {
		return refused("%s", WidthRefusal)
	}
	if l.Height != 0 && (l.Height < MinHeight || l.Height > MaxHeight) {
		return refused("%s", HeightRefusal)
	}
	return nil
}

// CheckSize refuses a width given with size or sizes, naming both.
func (l Look) CheckSize(size string, sizes []string) error {
	switch {
	case l.Width == 0:
		return nil
	case size != "":
		return refused("give size or width, not both")
	case len(sizes) > 0:
		return refused("give sizes or width, not both")
	}
	return nil
}

func (l Look) checkSteps() error {
	if len(l.Steps) > MaxSteps {
		return refused("a capture takes at most %d steps", MaxSteps)
	}
	for i, s := range l.Steps {
		if err := checkStep(i+1, s); err != nil {
			return err
		}
	}
	return nil
}

// checkStep refuses step n, never repeating the text it types.
func checkStep(n int, s Step) error {
	switch s.Action {
	case headless.StepFill, headless.StepClick, headless.StepWaitFor:
	default:
		return refused("step %d: %s", n, errStepForm.Error())
	}
	if strings.TrimSpace(s.Selector) == "" || len(s.Selector) > maxSelector {
		return refused("step %d: the selector is a CSS selector of at most %d characters", n, maxSelector)
	}
	if s.Action != headless.StepFill && s.Value != "" {
		return refused("step %d: only a fill step takes a value", n)
	}
	if len(s.Value) > maxValue {
		return refused("step %d: a fill step types at most %d characters", n, maxValue)
	}
	return nil
}

// Apply draws p as l asks.
func (l Look) Apply(p *headless.Page) {
	p.Dark = l.ColorScheme == SchemeDark
	p.ClipSelector, p.Clip, p.OutputWidth, p.Format, p.Quality = l.ClipSelector, l.Clip, l.OutputWidth, l.Format, l.Quality
	p.KeepScroll, p.ListLoaded, p.Accessibility = l.KeepScroll, l.Loaded, l.Accessibility
	p.Steps = nil
	for _, s := range l.Steps {
		p.Steps = append(p.Steps, s.Step)
	}
}

// Extension is the file extension of a picture of contentType, "" for a type
// a capture does not take.
func Extension(contentType string) string {
	switch contentType {
	case "image/" + FormatPNG:
		return ".png"
	case "image/" + FormatJPEG:
		return ".jpg"
	case "image/" + FormatWebP:
		return ".webp"
	}
	return ""
}

// LookSchema adds a look's arguments to a tool's input schema, each described
// as for prefix ("capture: ").
func LookSchema(props map[string]any, prefix string) {
	str, integer, num, obj, arr, boolean := "string", "integer", "number", "object", "array", "boolean"
	props["color_scheme"] = map[string]any{keyType: str, keyEnum: []string{SchemeLight, SchemeDark}, keyDescription: prefix + "the color scheme the page is drawn in, light (the default) or dark (prefers-color-scheme: dark)."}
	props["clip_selector"] = map[string]any{keyType: str, keyDescription: prefix + "crop the picture to the first element matching this CSS selector (\".hero\"). Refused when nothing matches."}
	props["clip"] = map[string]any{
		keyType: obj, keyDescription: prefix + "crop the picture to a region of the page in CSS pixels. Give clip or clip_selector, not both.",
		"properties": map[string]any{
			"x": map[string]any{keyType: num}, "y": map[string]any{keyType: num},
			"width": map[string]any{keyType: num}, "height": map[string]any{keyType: num},
		},
		"required": []string{"x", "y", "width", "height"},
	}
	props["output_width"] = map[string]any{keyType: integer, "minimum": minOutputWidth, "maximum": maxOutputWidth, keyDescription: prefix + "the picture's width in pixels; it is scaled to it, keeping its proportions."}
	props["format"] = map[string]any{keyType: str, keyEnum: []string{FormatPNG, FormatJPEG, FormatWebP}, keyDescription: prefix + "the picture's format, png (the default), jpeg or webp."}
	props["quality"] = map[string]any{keyType: integer, "minimum": 1, "maximum": maxQuality, keyDescription: prefix + "quality for jpeg or webp, 1 to 100 (default 80)."}
	props["width"] = map[string]any{keyType: integer, keyDescription: prefix + fmt.Sprintf("the screen's width in CSS pixels, %d to %d, in place of size or sizes:", MinWidth, MaxWidth) + " draw a layout on either side of a breakpoint (1099 and 1100). output_width only scales the picture."}
	props["height"] = map[string]any{keyType: integer, keyDescription: prefix + fmt.Sprintf("the screen's height in CSS pixels, %d to %d, with width, size or sizes, or alone for a desktop (default: the size's own, 800 with width).", MinHeight, MaxHeight)}
	props["keep_scroll"] = map[string]any{keyType: boolean, keyDescription: prefix + "draw the screen where the page is after the steps (a click on an in-page link, a Back to top) instead of where it was before them. scroll_y always says where the steps left it."}
	props["loaded"] = map[string]any{keyType: boolean, keyDescription: prefix + "also list every file the page loaded with its status, and the file each image on the screen chose from its srcset (at most 200 files and 50 images, with totals). Query values and reference tokens are left out of each address."}
	props["accessibility"] = map[string]any{keyType: boolean, keyDescription: prefix + "also run the accessibility rules (axe-core) on the page as drawn, after its steps, at each size: each problem with its rule, impact, a one-line explanation, how many elements it affects and selectors for the first three; at most 100, with totals by impact. Adds a few seconds."}
	props["steps"] = map[string]any{
		keyType: arr, "maxItems": MaxSteps,
		keyDescription: fmt.Sprintf("%sthings done on the page, in order, before the picture (at most %d): {\"click\": \"#open-menu\"}, {\"wait_for\": \".menu\"} (waits up to %d seconds for it to be shown), {\"fill\": \"#search\", \"value\": \"orders\"}. A fill's value is never stored or logged. Writes the page tries are refused unless the capture allows them.", prefix, MaxSteps, int(headless.StepWait.Seconds())),
		"items": map[string]any{
			keyType: obj,
			"properties": map[string]any{
				"click": map[string]any{keyType: str}, "wait_for": map[string]any{keyType: str}, "fill": map[string]any{keyType: str},
				"value": map[string]any{keyType: str}, "action": map[string]any{keyType: str, keyEnum: []string{headless.StepFill, headless.StepClick, headless.StepWaitFor}},
				"selector": map[string]any{keyType: str},
			},
		},
	}
}
