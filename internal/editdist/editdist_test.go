package editdist

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBetween(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "abc", 3},
		{"abc", "", 3},
		{"kitten", "sitting", 3},
		{"photo.jpg", "photo.png", 2},
		{"café", "cafe", 1},
		{strings.Repeat("a", 900), strings.Repeat("b", 900), maxRunes},
	} {
		assert.Equal(t, c.want, Between(c.a, c.b), "%q %q", c.a, c.b)
	}
}
