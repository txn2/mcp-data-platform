package siteshown

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Of the files a page can show, those there is room for are taken.
func TestRoom(t *testing.T) {
	takes := Room()
	assert.False(t, takes("text/html", 1), "another page is not part of how this one looks")
	assert.False(t, takes("text/css; charset=utf-8", MaxFile+1))
	taken := 0
	for range 10 {
		if takes("text/css; charset=utf-8", MaxFile) {
			taken++
		}
	}
	assert.Equal(t, Max/MaxFile, taken)
	assert.False(t, takes("image/png", 1), "it is full")
	assert.True(t, Room()("font/woff2", 1), "each page has room of its own")
}
