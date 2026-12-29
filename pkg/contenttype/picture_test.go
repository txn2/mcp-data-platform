package contenttype

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOfTile_IsAlwaysAnImage(t *testing.T) {
	for data, want := range map[string]string{
		"\x89PNG\r\n\x1a\n": "image/png", "RIFF\x00\x00\x00\x00WEBPVP8 ": "image/webp", "\x00\x00\x00\x20ftypavif": "image/avif", "GIF89a": "image/gif", "\xff\xd8\xff": "image/jpeg",
		"": "image/png", "<html><script>alert(1)</script>": "image/png", `<svg xmlns="http://www.w3.org/2000/svg"/>`: "image/png",
	} {
		assert.Equal(t, want, OfTile([]byte(data)), "%q", data)
	}
}
