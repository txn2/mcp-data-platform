package sitecapture

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// A capture that cannot be made is refused before it starts (#3385).
func TestRequestCheck(t *testing.T) {
	assert.NoError(t, Request{Sizes: []string{SizePhone, SizeDesktop}}.Check())
	assert.ErrorContains(t, Request{Environment: site.EnvProd, AllowWrites: true}.Check(), "allow_writes")
	assert.Error(t, Request{Size: "poster"}.Check())
}

func TestShowsOf(t *testing.T) {
	shot := &headless.Shot{Parts: []headless.Part{{Y: 0, PageHeight: 900}, {Y: 900, PageHeight: 300}}}
	shot.Shows.Width, shot.Shows.Height = 390, 1200
	second := showsOf(shot, 1)
	assert.InDelta(t, 900, second.Y, 0)
	assert.InDelta(t, 300, second.Height, 0)
	assert.InDelta(t, 390, second.Width, 0)
	assert.InDelta(t, 1200, showsOf(&headless.Shot{Shows: shot.Shows}, 0).Height, 0, "one picture shows all of it")
}
