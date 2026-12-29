package contenttype

import (
	"bytes"
	"net/http"
	"strings"
)

// avifBrand is how an AVIF file opens, past the length of its first box.
var avifBrand = []byte("ftypavi")

// typePNG is what a thumbnail of no known format is served as.
const typePNG = "image/png"

// OfPicture is the raster format data is in, read from its own bytes, or ""
// for anything else: a name or a declared type is not asked.
func OfPicture(data []byte) string {
	const boxLength = 4
	if len(data) > boxLength && bytes.HasPrefix(data[boxLength:], avifBrand) {
		return "image/avif"
	}
	if t := http.DetectContentType(data); strings.HasPrefix(t, "image/") {
		return t
	}
	return ""
}

// OfTile is the media type a stored thumbnail is served with. One is a WebP, a
// copy of its own small source, or a PNG drawn by an earlier release, and it
// is never served as anything but an image (#3672).
func OfTile(data []byte) string {
	if t := OfPicture(data); t != "" {
		return t
	}
	return typePNG
}
