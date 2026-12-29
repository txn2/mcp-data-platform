package rasterfit

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Four squares of 16 pixels, white, black, red and blue, as cwebp writes them;
// in the second the last two are transparent.
const (
	opaqueWebP      = "UklGRmIAAABXRUJQVlA4IFYAAACQBACdASpAABAAPjEWiUOiISEUBAAgAwSgYoAKcO4L4B+IH6AcYFyAAWVaaQAA/v89oH5mVtpKH/2Tz8QH//+g57V7zD5uuspBMWA4ys5uySI4BeAAAA=="
	transparentWebP = "UklGRn4AAABXRUJQVlA4WAoAAAAQAAAAPwAADwAAQUxQSBQAAAABDzD/ERFCLJjMXzqC/oj+RxV8AVZQOCBEAAAAEAMAnQEqQAAQAD4xEodCoiEN/VYAEAGCWUAdgABxzHWAAP7+3aA/+H8P/ukN/+6E3mtKP//9Ch/+hQ//Qof/QSAAAAA="
)

var squares = []color.NRGBA{{255, 255, 255, 255}, {0, 0, 0, 255}, {200, 30, 60, 255}, {20, 120, 220, 255}}

func webpBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	return data
}

func assertSquares(t *testing.T, img image.Image, count int) {
	t.Helper()
	for i, want := range squares[:count] {
		got, ok := color.NRGBAModel.Convert(img.At(i*16+8, 8)).(color.NRGBA)
		require.True(t, ok)
		for _, pair := range [][2]uint8{{want.R, got.R}, {want.G, got.G}, {want.B, got.B}, {want.A, got.A}} {
			assert.InDelta(t, pair[0], pair[1], 4, "square %d is %v, want %v", i, got, want)
		}
	}
}

func TestDecode_ALossyWebPHasTheColorsABrowserShows(t *testing.T) {
	img, err := Decode(webpBytes(t, opaqueWebP))
	require.NoError(t, err)
	assertSquares(t, img, len(squares))
	assert.Equal(t, color.NRGBA{}, img.At(-1, 0), "outside the image")

	img, err = Decode(webpBytes(t, transparentWebP))
	require.NoError(t, err)
	assertSquares(t, img, 2)
	_, _, _, alpha := img.At(56, 8).RGBA()
	assert.Zero(t, alpha)

	_, err = Decode([]byte("<html>"))
	assert.ErrorIs(t, err, ErrUnreadable)
}

func TestPNG(t *testing.T) {
	ctx := context.Background()
	out, err := PNG(ctx, webpBytes(t, opaqueWebP), 1<<20)
	require.NoError(t, err)
	img, format, err := image.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, "png", format)
	assertSquares(t, img, len(squares))

	same, err := PNG(ctx, out, 1<<20)
	require.NoError(t, err)
	assert.Equal(t, out, same, "a PNG is itself")

	_, err = PNG(ctx, webpBytes(t, opaqueWebP), 100)
	var large *TooLargeError
	assert.ErrorAs(t, err, &large)
	_, err = PNG(ctx, []byte("<html>"), 1<<20)
	assert.ErrorIs(t, err, ErrUnreadable)
}
