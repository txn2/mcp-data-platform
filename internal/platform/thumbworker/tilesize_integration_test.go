//go:build integration

package thumbworker

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/contentviewer"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/headless/headlesstest"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// photograph is a JPEG with a photograph's gradients and grain, which is what
// a PNG tile stored many times larger than its source.
func photograph(t *testing.T, w, h int) []byte {
	t.Helper()
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a picture's grain
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			at := func(f float64) uint8 {
				return uint8(128 + 90*math.Sin(f*float64(x)/float64(w)*9+float64(y)/float64(h)*5) + float64(rnd.IntN(24)) - 12)
			}
			img.Set(x, y, color.RGBA{R: at(1), G: at(1.7), B: at(2.3), A: 255})
		}
	}
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 75}))
	return b.Bytes()
}

// TestImageTilesAreNoLargerThanTheirSource_RealDB draws photographs of several
// sizes through the real page in the pinned renderer (#3672): what is stored is
// an image, and never more bytes than the file it previews.
func TestImageTilesAreNoLargerThanTheirSource_RealDB(t *testing.T) {
	if contentviewer.TileEntryURL() == "" {
		t.Skip("no viewer bundle embedded; run make content-viewer-embed")
	}
	w := pdfWorker()
	w.deps.Drawer, w.cfg = headless.New(headlesstest.Start(t), nil), Tuning{}.withDefaults()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, size := range [][2]int{{64, 48}, {300, 200}, {800, 600}, {2400, 1800}} {
		source, blobs := photograph(t, size[0], size[1]), newBlobs()
		_, reason, err := w.drawVariants(ctx, target{
			src: tileSource{contentType: "image/jpeg", content: source, name: "photo.jpg"}, bucket: bucket, blobs: blobs,
			keyFor: func(string) string { return "tile" },
		}, variantsOf("image/jpeg"))
		require.NoError(t, err)
		require.Empty(t, reason)
		stored := blobs.objects[bucket+"/tile"]
		require.NotEmpty(t, stored)
		assert.LessOrEqual(t, len(stored), len(source), "%dx%d", size[0], size[1])
		assert.NotEmpty(t, contenttype.OfPicture(stored))
		assert.Less(t, len(stored), 200<<10, "a tile's own bound")
		t.Logf("%dx%d: source %d bytes, tile %d bytes, %s", size[0], size[1], len(source), len(stored), contenttype.OfPicture(stored))
	}
}
