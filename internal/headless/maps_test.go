package headless

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless/pagemaps"
)

// mapsOf is a page of the fake browser's that has as many maps as waits gives
// the wait for them, one answer after another, of which left are not drawn. A
// wait past the last answer is never answered.
func mapsOf(waits []int, left int) func(call) answer {
	base := sized(100, 100, func(call) answer { return ok(map[string]any{"data": shot}) })
	return func(c call) answer {
		if c.Method != "Runtime.evaluate" {
			return base(c)
		}
		value := func(n int) answer { return ok(map[string]any{"result": map[string]any{"value": n}}) }
		switch c.Params["expression"] {
		case pagemaps.WaitDrawn:
			if len(waits) == 0 {
				return answer{silent: true}
			}
			n := waits[0]
			waits = waits[1:]
			return value(n)
		case pagemaps.CountLeft:
			return value(left)
		}
		return base(c)
	}
}

// asked is how often the page was asked expr.
func asked(calls []call, expr string) int {
	n := 0
	for _, c := range calls {
		if c.Method == "Runtime.evaluate" && c.Params["expression"] == expr {
			n++
		}
	}
	return n
}

// TestShot_APageIsAskedForItsMapsOnlyWhenItSays holds #3729: a page with no
// map is asked once and never waited on, and one that does not set Maps is
// not asked at all.
func TestShot_APageIsAskedForItsMapsOnlyWhenItSays(t *testing.T) {
	at := time.Now()
	got, calls, err := shotOf(t, mapsOf([]int{0}, 0), Page{Address: "/", Ready: "x", Width: 100, Height: 100, Maps: true, SettleWithin: time.Minute})
	require.NoError(t, err)
	assert.Less(t, time.Since(at), pagemaps.Quiet, "a page with no map is not waited on")
	assert.False(t, got.Unsettled)
	assert.Equal(t, 1, asked(calls, pagemaps.WaitDrawn))
	assert.Zero(t, asked(calls, pagemaps.CountLeft))

	_, calls, err = shotOf(t, mapsOf([]int{1}, 1), Page{Address: "/", Ready: "x", Width: 100, Height: 100, SettleWithin: time.Minute})
	require.NoError(t, err)
	assert.Zero(t, asked(calls, pagemaps.WaitDrawn))
}

// TestShot_AMapIsLookedAtAgain: a map that has drawn is looked at again once
// the network is quiet, and after the steps.
func TestShot_AMapIsLookedAtAgain(t *testing.T) {
	p := Page{Address: "/", Ready: "x", Width: 100, Height: 100, Maps: true, SettleWithin: time.Minute, Steps: []Step{{Action: StepClick, Selector: "#open"}}}
	got, calls, err := shotOf(t, mapsOf([]int{1, 2}, 0), p)
	require.NoError(t, err)
	assert.False(t, got.Unsettled)
	assert.False(t, got.MapsUnfinished)
	assert.Equal(t, 2, asked(calls, pagemaps.WaitDrawn), "once before the step and once after")
	assert.Equal(t, 2, asked(calls, pagemaps.CountLeft))
}

// TestShot_AMapThatNeverDrawsIsTakenAsItStands: the page's own deadline ends
// the wait, before its steps or after them, and the picture says so.
func TestShot_AMapThatNeverDrawsIsTakenAsItStands(t *testing.T) {
	step := []Step{{Action: StepClick, Selector: "#open"}}
	for name, c := range map[string]struct {
		waits []int
		steps []Step
	}{"before the steps": {nil, nil}, "after them": {[]int{0}, step}} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		got, err := New(newFakeBrowser(t, mapsOf(c.waits, 1)).endpoint(), nil).Shot(ctx,
			Page{Address: "/", Ready: "x", Width: 100, Height: 100, Maps: true, SettleWithin: 200 * time.Millisecond, Steps: c.steps})
		cancel()
		require.NoError(t, err, name)
		assert.True(t, got.Unsettled, name)
		assert.True(t, got.MapsUnfinished, name)
		assert.NotEmpty(t, got.Image, name)
	}
}

// TestRender_EveryDocumentHasTheMapTrackerAndThePace: the page has both before
// it is navigated and a frame before it runs, whatever is drawn, so a PDF and a
// thumbnail wait for a map too (#2087), and none queues frames (#3751).
func TestRender_EveryDocumentHasTheMapTrackerAndThePace(t *testing.T) {
	has := func(calls []call, session, script string) bool {
		for _, c := range calls {
			if source, _ := c.Params["source"].(string); c.Session == session && c.Method == trackMaps.method && source == script {
				return true
			}
		}
		return false
	}
	_, calls, err := shotOf(t, mapsOf(nil, 0), Page{Address: "/", Ready: "x", Width: 100, Height: 100})
	require.NoError(t, err)
	page := calls[:indexOf(calls, "Page.navigate", "page1")]

	rs, fb := harness(t, nil, nil)
	rs.arm(event("page1", "Target.attachedToTarget", map[string]any{"sessionId": "frame1", "targetInfo": map[string]any{"type": "iframe"}}))
	calls = fb.recorded()
	frame := calls[:indexOf(calls, "Runtime.runIfWaitingForDebugger", "frame1")]
	for name, script := range map[string]string{"the map tracker": pagemaps.Tracker, "the pace": framePace} {
		assert.True(t, has(page, "page1", script), "the page has %s", name)
		assert.True(t, has(frame, "frame1", script), "a frame has %s", name)
	}
	assert.True(t, strings.Contains(pagemaps.Tracker, "window.__mapsDrawn=") && strings.Contains(pagemaps.Tracker, "window.__mapCount="),
		"the names the PDF print step and the thumbnail's frame wait on")
}

// TestShot_StepsThatOutlastTheSettleTime: steps that end after what the page was
// given to settle do not make it unsettled when no map is left to draw, and do
// when one is.
func TestShot_StepsThatOutlastTheSettleTime(t *testing.T) {
	step := Step{Action: StepWaitFor, Selector: "#open"}
	for left, want := range map[int]bool{0: false, 1: true} {
		base := mapsOf([]int{0, 0, 0}, left)
		slow := func(c call) answer {
			if c.Method == "Runtime.evaluate" && c.Params["expression"] == stepScript(step) {
				time.Sleep(300 * time.Millisecond)
				return ok(map[string]any{"result": map[string]any{"value": ""}})
			}
			return base(c)
		}
		got, err := New(newFakeBrowser(t, slow).endpoint(), nil).Shot(t.Context(), Page{
			Address: "/", Ready: "x", Width: 100, Height: 100, Maps: true, SettleWithin: 200 * time.Millisecond, Steps: []Step{step},
		})
		require.NoError(t, err)
		assert.Equal(t, want, got.Unsettled, "%d maps left", left)
		assert.Equal(t, want, got.MapsUnfinished, "%d maps left", left)
	}
}
