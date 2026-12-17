package sitecapture

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

// TestCapture_SaysWhereThePageWasDrawn holds #3126: drawn_at is the
// environment's own address with the page's path, empty for an environment
// with no address.
func TestCapture_SaysWhereThePageWasDrawn(t *testing.T) {
	_, s := newFakes()
	got, err := s.Capture(as("x"), pat, Request{Site: "news", Path: "/blog/launch/?q=1"})
	require.NoError(t, err)
	assert.Equal(t, "https://news--dev.pages.example/blog/launch/?q=1", got.DrawnAt)
	assert.True(t, got.Settled)

	got, err = s.Capture(as("x"), pat, Request{Site: "news", Environment: "prod"})
	require.NoError(t, err)
	assert.Empty(t, got.DrawnAt, "an environment with no address")
	assert.Contains(t, got.Notes, NoAddressNote)
}

// TestCapture_APageStillBusyIsTakenAsItStood holds #3112: the page is given
// DrawTimeout to settle, and one still busy then is answered settled:false
// with a note, at any size.
func TestCapture_APageStillBusyIsTakenAsItStood(t *testing.T) {
	f, s := newFakes()
	f.shot.Unsettled = true
	got, err := s.Capture(as("x"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.False(t, got.Settled)
	assert.Contains(t, got.Notes, UnsettledNote)
	assert.Contains(t, UnsettledNote, "45 seconds")
	assert.Equal(t, DrawTimeout, f.drawn[0].SettleWithin)

	got, err = s.Capture(as("x"), pat, Request{Site: "news", Sizes: []string{SizePhone, SizeDesktop}})
	require.NoError(t, err)
	assert.False(t, got.Settled)
	assert.Contains(t, got.Notes, SizePhone+": "+UnsettledNote)
	assert.Contains(t, got.Notes, SizeDesktop+": "+UnsettledNote)
}

// TestCapture_AllowWrites holds #3113: allow_writes runs on the site's
// default environment only, for someone it opens for, under a context that
// still writes while the drawing's refuses; without it nothing is handed on.
func TestCapture_AllowWrites(t *testing.T) {
	f, s := newFakes()
	got, err := s.Capture(as("x"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.Nil(t, f.views[0].Writes)
	assert.Equal(t, []tilepage.Write{}, got.Writes)

	var writes *tilepage.Writes
	f.during = func(ctx context.Context) { assert.True(t, scriptsession.NoWrites(ctx)) }
	got, err = s.Capture(as("x"), pat, Request{Site: "news", AllowWrites: true})
	require.NoError(t, err)
	writes = f.views[1].Writes
	require.NotNil(t, writes)
	assert.False(t, scriptsession.NoWrites(writes.Ctx), "a write runs as an ordinary call")
	assert.Equal(t, []tilepage.Write{}, got.Writes)
	assert.Contains(t, got.Notes, "The page made no write.")

	n := len(f.drawn)
	_, err = s.Capture(as("x"), pat, Request{Site: "news", Environment: site.EnvProd, AllowWrites: true})
	assert.Contains(t, refusal(t, err), "only on the site's default environment, dev")
	f.tree = site.TreeOutput
	_, err = s.Capture(as("x"), pat, Request{Site: "news", AllowWrites: true})
	assert.Contains(t, refusal(t, err), "runs the page's writes as you")
	assert.Len(t, f.drawn, n, "a refused capture draws nothing")
}

func TestResultFinish_ListsTheWrites(t *testing.T) {
	w := &tilepage.Writes{Ctx: context.Background()}
	r := &Result{Notes: []string{}, Writes: []tilepage.Write{}, DrawnAt: "https://news.pages.example/"}
	r.finish(nil)
	assert.Equal(t, []tilepage.Write{}, r.Writes)
	assert.Empty(t, r.Notes)
	r.finish(w)
	assert.Equal(t, []tilepage.Write{}, r.Writes)
}
