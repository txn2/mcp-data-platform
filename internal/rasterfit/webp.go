package rasterfit

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
)

// Decode reads an image of any format this package decodes, in the colors a
// browser shows it in. It holds the whole image: a caller with a file somebody
// sent uses Fit or PNG, which are bounded.
func Decode(data []byte) (image.Image, error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding: %w: %w", ErrUnreadable, err)
	}
	if format != "webp" {
		return img, nil
	}
	switch m := img.(type) {
	case *image.YCbCr:
		return videoRange{Image: m, at: m.YCbCrAt, alpha: opaque}, nil
	case *image.NYCbCrA:
		return videoRange{Image: m, at: m.YCbCrAt, alpha: func(x, y int) uint8 { return m.A[m.AOffset(x, y)] }}, nil
	}
	return img, nil
}

func opaque(int, int) uint8 { return math.MaxUint8 }

// The conversion of ITU-R BT.601 from the range video uses, in thousandths.
const (
	blackLuma   = 16
	noChroma    = 128
	thousandth  = 1000
	lumaGain    = 1164
	redFromCr   = 1596
	greenFromCr = 813
	greenFromCb = 392
	blueFromCb  = 2017
)

// videoRange is a lossy WebP. Its samples are in the range video uses, 16 for
// black and 235 for white, where Go's color model takes them as a JPEG's, 0 to
// 255: read so, white comes out as light gray (#3672).
type videoRange struct {
	image.Image
	at    func(x, y int) color.YCbCr
	alpha func(x, y int) uint8
}

// ColorModel is the model of what At answers.
func (videoRange) ColorModel() color.Model { return color.NRGBAModel }

// At is a pixel by the conversion of ITU-R BT.601, in thousandths.
func (v videoRange) At(x, y int) color.Color {
	if !(image.Point{X: x, Y: y}).In(v.Bounds()) {
		return color.NRGBA{}
	}
	c := v.at(x, y)
	luma, cb, cr := lumaGain*(int(c.Y)-blackLuma), int(c.Cb)-noChroma, int(c.Cr)-noChroma
	return color.NRGBA{
		R: sample(luma + redFromCr*cr), G: sample(luma - greenFromCr*cr - greenFromCb*cb), B: sample(luma + blueFromCb*cb), A: v.alpha(x, y),
	}
}

func sample(thousandths int) uint8 {
	return uint8(min(max((thousandths+thousandth/2)/thousandth, 0), math.MaxUint8))
}
