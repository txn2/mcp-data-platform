//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"net/http"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/thumbworker"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// Acceptance for #3672: the tile of an image is never stored larger than the
// image, so a bulk import of images adds at most their own size again, and a
// tile drawn before the change is drawn again by the worker with nobody asking.
// The portal shows the same tiles in the same places.
//
// Wire forms: POST /api/v1/resources is a multipart upload whose part carries
// image/jpeg; the thumbnail route takes variant in the query.

func photo3672(t *testing.T, w, h int, seed uint64) []byte {
	t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 7)) //nolint:gosec // a picture's grain
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(128 + 90*math.Sin(float64(x)/40+float64(y)/60+float64(seed)) + float64(rnd.IntN(24)) - 12)
			img.Set(x, y, color.RGBA{R: v, G: 255 - v, B: 90, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func image3672(t *testing.T, c *client, data []byte) (id string) {
	t.Helper()
	id, _ = uploadResource1568(t, c, fmt.Sprintf("photo-%d.jpg", time.Now().UnixNano()), "image/jpeg", data)
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id
}

func tile3672(t *testing.T, c *client, id string) []byte {
	t.Helper()
	awaitResourceTile1787(t, c, id, false)
	status, data := readTile1787(t, c, "/api/v1/resources/"+id, "light")
	if status != http.StatusOK || contenttype.OfPicture(data) == "" {
		t.Fatalf("the tile of %s answered %d with %d bytes", id, status, len(data))
	}
	return data
}

func TestIssue3672_AnImagesTileIsNoLargerThanTheImage(t *testing.T) {
	c := connectFor(t, 4*tileWait1787)
	var sources, tiles int
	ids, images := []string{}, [][]byte{}
	for i, size := range [][2]int{{60, 40}, {200, 150}, {320, 240}, {640, 480}, {1600, 1200}} {
		data := photo3672(t, size[0], size[1], uint64(i))
		ids, images = append(ids, image3672(t, c, data)), append(images, data)
	}
	for i, id := range ids {
		tile := tile3672(t, c, id)
		if len(tile) > len(images[i]) {
			t.Errorf("image %d is %d bytes and its tile %d", i, len(images[i]), len(tile))
		}
		sources, tiles = sources+len(images[i]), tiles+len(tile)
	}
	t.Logf("%d images of %d bytes added %d bytes of tiles", len(ids), sources, tiles)
}

func TestIssue3672_AnOlderTileIsDrawnAgainWithNobodyAsking(t *testing.T) {
	c := connectFor(t, 3*tileWait1787)
	data := photo3672(t, 200, 150, 9)
	id := image3672(t, c, data)
	tile3672(t, c, id)
	db := devDB(t)
	if _, err := db.Exec(`UPDATE resources SET thumbnail_renderer = $1 WHERE id = $2`, thumbworker.Renderer-1, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the tile an earlier release drew is drawn again", func() (bool, string) {
		var by int
		if err := db.QueryRow(`SELECT thumbnail_renderer FROM resources WHERE id = $1`, id).Scan(&by); err != nil {
			t.Fatal(err)
		}
		return by == thumbworker.Renderer, fmt.Sprintf("drawn by generation %d", by)
	})
	if tile := tile3672(t, c, id); len(tile) > len(data) {
		t.Errorf("the tile drawn again is %d bytes, its image %d", len(tile), len(data))
	}
}
