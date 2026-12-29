package thumbtypes

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	pngHead  = "\x89PNG\r\n\x1a\n"
	webpHead = "RIFF\x00\x00\x00\x00WEBPVP8 "
)

func TestSmallest(t *testing.T) {
	drawn := []byte(webpHead + strings.Repeat("d", 100))
	small, large := []byte(pngHead+"s"), []byte(pngHead+strings.Repeat("s", 500))
	assert.Equal(t, small, Smallest(drawn, small, "image/png; charset=binary"), "a source smaller than its tile is the tile")
	assert.Equal(t, drawn, Smallest(drawn, large, "image/png"))
	assert.Equal(t, drawn, Smallest(drawn, []byte("<html>"), "image/png"), "bytes that are not the image they are called")
	assert.Equal(t, drawn, Smallest(drawn, small, "text/markdown"), "a document is drawn")
	assert.Equal(t, drawn, Smallest(drawn, []byte("<svg/>"), "image/svg+xml"))
	assert.Equal(t, drawn, Smallest(drawn, nil, "image/png"))
}
