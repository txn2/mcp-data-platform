package sitefingerprint

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestHas: a name carries a content hash when a segment is hex with letters
// and digits, or mixes cases with digits; a page never does, and a word with a
// number in it or a date is not a hash.
func TestHas(t *testing.T) {
	for name, want := range map[string]bool{
		"site.3f2a9c1b.css":       true,
		"index-D1a2B3c4.js":       true,
		"chunk_a1b2c3d4e5.js":     false, // _ joins a word to the hex: one segment, not hex
		"page.3f2a9c1b.html":      false,
		"about.3f2a9c1b.htm":      false,
		"logo.svg":                false,
		"release-20261217.css":    false,
		"012345678905-480.webp":   false, // a product photo under its barcode
		"a482910573846-480.webp":  true,  // the CMS guide's name for a photo
		"report2026.js":           false,
		"photo-ABCDEFGH.png":      false,
		"vendor.ghijklm1.js":      false,
		"bundle.a1b2c3.js":        false,
		"mixed-aBcDeFgH1.js":      true,
		"spaces-a1b2c3d4 x.css":   false,
		"under_score-1a2b3c4d.js": true,
	} {
		assert.Equal(t, want, Has(name), name)
	}
}
