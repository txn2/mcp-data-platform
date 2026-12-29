package sitecapture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
