package scaledown

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDensity(t *testing.T) {
	assert.Equal(t, 2.0, Density(2), "an enlarged page is painted at its scale")
	assert.Equal(t, 1.0, Density(0.3), "a reduced one at full size")
}

func TestPNG(t *testing.T) {
	var src bytes.Buffer
	require.NoError(t, png.Encode(&src, image.NewNRGBA(image.Rect(0, 0, 100, 40))))
	small, err := PNG(src.Bytes(), 100, 40, 0.5)
	require.NoError(t, err)
	cfg, err := png.DecodeConfig(bytes.NewReader(small))
	require.NoError(t, err)
	assert.Equal(t, [2]int{50, 20}, [2]int{cfg.Width, cfg.Height})

	_, err = PNG([]byte("no picture"), 1, 1, 1)
	assert.Error(t, err)
}
