package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FormatWebP is the WebP picture format a Shot can take (#3029).
const FormatWebP = "webp"

// The things a Step does.
const (
	StepFill    = "fill"
	StepClick   = "click"
	StepWaitFor = "wait_for"
)

const (
	// StepWait is the longest a wait_for step waits for its element.
	StepWait = 10 * time.Second
	// maxShownSelector bounds how much of a selector an error repeats.
	maxShownSelector = 200
	// maxQuality is the highest quality a lossy picture takes.
	maxQuality = 100
)

// The places in the [x, y, width, height] an element's region arrives as.
const (
	rectX = iota
	rectY
	rectWidth
	rectHeight
	rectLen
)

// Rect is a region of a page in CSS pixels, from the page's top left corner.
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Step is one thing done on a page before its picture is taken (#3029): a
// value typed into a field, a click, or a wait for an element to appear.
// Value is the text a fill types. It is the caller's own and may be private,
// so no error, log line or result ever repeats it.
type Step struct {
	Action   string
	Selector string
	Value    string
}

// PageError is a picture asked of a page that the page could not give: a step
// whose element never appeared, a clip whose element is not there. Its message
// is the caller's to read, and names only the step and the selector the caller
// sent.
type PageError struct{ Msg string }

func (e *PageError) Error() string { return e.Msg }

// pageErr is a PageError about step n, or about the clip when n is 0.
func pageErr(n int, s Step, format string, args ...any) error {
	what := fmt.Sprintf("step %d (%s %s)", n, s.Action, shownSelector(s.Selector))
	if n == 0 {
		what = "clip_selector " + shownSelector(s.Selector)
	}
	return &PageError{Msg: what + " " + fmt.Sprintf(format, args...)}
}

// shownSelector is a selector as an error repeats it: quoted, and cut short.
func shownSelector(sel string) string {
	if len(sel) > maxShownSelector {
		sel = strings.ToValidUTF8(sel[:maxShownSelector], "") + "..."
	}
	return strconv.Quote(sel)
}

// jsString is s as a JavaScript string literal. JSON's encoding is one, with
// the characters that would end a script escaped.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// stepScript is the expression that does s, resolving to "" when it was done
// or to why it was not: "none" for no element, "notext" for an element that
// takes no text, "timeout" for one that was not shown in time. wait_for waits
// for the element to be shown -- laid out with a size and not hidden -- since
// a page usually holds its menu or dialog from the start and only shows it.
func stepScript(s Step) string {
	sel := jsString(s.Selector)
	switch s.Action {
	case StepClick:
		return `(()=>{const e=document.querySelector(` + sel + `);if(!e)return "none";e.scrollIntoView({block:"center"});e.click();return ""})()`
	case StepFill:
		return `(()=>{const e=document.querySelector(` + sel + `);if(!e)return "none";const v=` + jsString(s.Value) + `;` +
			`e.focus&&e.focus();const d=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(e),"value");` +
			`if(d&&d.set){d.set.call(e,v)}else if(e.isContentEditable){e.textContent=v}else{return "notext"}` +
			`e.dispatchEvent(new Event("input",{bubbles:true}));e.dispatchEvent(new Event("change",{bubbles:true}));return ""})()`
	}
	return `new Promise(r=>{const end=Date.now()+` + strconv.Itoa(int(StepWait/time.Millisecond)) +
		`;(function t(){if(shown(document.querySelector(` + sel + `)))return r("");if(Date.now()>end)return r("timeout");setTimeout(t,50)})()` +
		`;function shown(e){if(!e)return false;const b=e.getBoundingClientRect();return b.width>0&&b.height>0&&getComputedStyle(e).visibility!=="hidden"}})`
}

// afterSteps puts the page back at x, y and resolves once two frames have been
// painted, so the picture shows what the steps left.
func afterSteps(x, y float64) string {
	const float64Bits = 64
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, float64Bits) }
	return `new Promise(r=>{scrollTo({left:` + num(x) + `,top:` + num(y) + `,behavior:"instant"});` +
		`requestAnimationFrame(()=>requestAnimationFrame(()=>r("")))})`
}

// awaitMapsAgain waits for the page's maps after its steps, which can move one
// or open another, until what the page was given to settle ends: a page with a
// map not drawn by then is taken as it stands (#3729). Steps may end after
// that, which alone does not make the page unsettled.
func (rs *render) awaitMapsAgain(ctx context.Context) error {
	if rs.settleBy.IsZero() {
		return rs.awaitMaps(ctx)
	}
	sctx, cancel := context.WithDeadline(ctx, rs.settleBy)
	defer cancel()
	err := rs.awaitMaps(sctx)
	if err != nil && sctx.Err() != nil && ctx.Err() == nil {
		before := rs.unsettled
		drawn := rs.noteUnsettled(ctx)
		rs.unsettled = before || !drawn
		return nil
	}
	return err
}

// runSteps does the page's steps in order, waits for what they started to
// settle, notes where they left the page, and puts it back where it was
// before them: its top, or where its address's fragment scrolled it (#3034).
// A step scrolls to what it acts on, which is not part of what it was asked
// to do, unless the page is to be drawn where the steps leave it (#3075).
func (rs *render) runSteps(ctx context.Context, session string) error {
	if len(rs.page.Steps) == 0 {
		return nil
	}
	rs.page.at(StageSteps)
	x, y, err := rs.pair(ctx, session, scrolled, "how far it is scrolled")
	if err != nil {
		return err
	}
	for i, s := range rs.page.Steps {
		if err := rs.runStep(ctx, session, i+1, s); err != nil {
			return err
		}
	}
	if rs.page.Quiet > 0 {
		rs.awaitQuiet(ctx, rs.page.Quiet, rs.page.QuietMax)
	}
	if err := rs.awaitMapsAgain(ctx); err != nil {
		return err
	}
	leftX, leftY, err := rs.pair(ctx, session, scrolled, "how far it is scrolled")
	if err != nil {
		return err
	}
	rs.left = &[2]float64{leftX, leftY}
	if rs.page.KeepScroll {
		x, y = leftX, leftY
	}
	_, _, err = rs.evaluate(ctx, session, afterSteps(x, y))
	return err
}

// stepsLeft is where the page's steps left it scrolled, in whole CSS pixels:
// where it is now for a page that took none.
func (rs *render) stepsLeft(ctx context.Context, session string) (x, y int, err error) {
	if rs.left != nil {
		return int(rs.left[0]), int(rs.left[1]), nil
	}
	fx, fy, err := rs.pair(ctx, session, scrolled, "how far it is scrolled")
	return int(fx), int(fy), err
}

// runStep does step n, s.
func (rs *render) runStep(ctx context.Context, session string, n int, s Step) error {
	got, thrown, err := rs.evaluate(ctx, session, stepScript(s))
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return pageErr(n, s, "did not finish within the capture's time limit")
	case err != nil:
		return err
	case thrown != "":
		return pageErr(n, s, "%s", thrownReason(thrown))
	}
	switch got {
	case "":
		return nil
	case "none":
		return pageErr(n, s, "matches no element on the page")
	case "notext":
		return pageErr(n, s, "matches an element that takes no text")
	case "timeout":
		return pageErr(n, s, "did not appear within %d seconds", int(StepWait/time.Second))
	}
	return pageErr(n, s, "could not be done on the page")
}

// thrownReason is what an exception a step raised says, in words that repeat
// none of the page's own: only a selector the browser cannot read is named.
func thrownReason(thrown string) string {
	if strings.Contains(thrown, "is not a valid selector") {
		return "is not a valid CSS selector"
	}
	return "failed on the page"
}

// elementRectScript resolves to the first element matching sel as
// [x, y, width, height] in page coordinates, or null when there is none.
func elementRectScript(sel string) string {
	return `(()=>{const e=document.querySelector(` + jsString(sel) + `);if(!e)return null;const r=e.getBoundingClientRect();` +
		`return [r.left+scrollX,r.top+scrollY,r.width,r.height]})()`
}

// elementRect is the region of the first element matching sel.
func (rs *render) elementRect(ctx context.Context, session, sel string) (Rect, error) {
	var res struct {
		Result struct {
			Value []float64 `json:"value"`
		} `json:"result"`
		ExceptionDetails *exceptionDetails `json:"exceptionDetails"`
	}
	if err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{keyExpression: elementRectScript(sel), keyReturnByValue: true}, &res); err != nil {
		return Rect{}, err
	}
	asked := Step{Selector: sel}
	if d := res.ExceptionDetails; d != nil {
		return Rect{}, pageErr(0, asked, "%s", thrownReason(d.text()))
	}
	v := res.Result.Value
	if len(v) != rectLen {
		return Rect{}, pageErr(0, asked, "matches no element on the page")
	}
	if v[rectWidth] <= 0 || v[rectHeight] <= 0 {
		return Rect{}, pageErr(0, asked, "matches an element with no size")
	}
	return Rect{X: v[rectX], Y: v[rectY], Width: v[rectWidth], Height: v[rectHeight]}, nil
}

// quality is a lossy picture's quality, 80 when the page names none.
func (p Page) quality() int {
	if p.Quality < 1 || p.Quality > maxQuality {
		return jpegQuality
	}
	return p.Quality
}

// exceptionDetails is what Runtime.evaluate says of an exception.
type exceptionDetails struct {
	Text      string `json:"text"`
	Exception *struct {
		Description string `json:"description"`
	} `json:"exception"`
}

// text is the exception's own description, else the evaluation's words.
func (d *exceptionDetails) text() string {
	if d.Exception != nil && d.Exception.Description != "" {
		return d.Exception.Description
	}
	return d.Text
}

// evaluate runs expr in the page, awaiting a promise, and returns the string
// it resolved to, or what it threw.
func (rs *render) evaluate(ctx context.Context, session, expr string) (value, thrown string, err error) {
	var res struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		ExceptionDetails *exceptionDetails `json:"exceptionDetails"`
	}
	if err := rs.c.call(ctx, session, "Runtime.evaluate", map[string]any{
		keyExpression: expr, keyAwaitPromise: true, keyReturnByValue: true,
	}, &res); err != nil {
		return "", "", err
	}
	if d := res.ExceptionDetails; d != nil {
		return "", d.text(), nil
	}
	value, _ = res.Result.Value.(string)
	return value, "", nil
}
