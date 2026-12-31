package discussed

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

func TestTheFormatIsTheDiscussions(t *testing.T) {
	assert.Equal(t, threads.FormatMarkdown, formatMarkdown)
}

// TestTheStartOfAComment: Markdown is read without its marks, plain text as it
// is, and either is cut on a line's length.
func TestTheStartOfAComment(t *testing.T) {
	for _, c := range []struct {
		body, format string
		onPage       bool
		want         string
	}{
		{"**January**  works\nfor the desk", threads.FormatMarkdown, false, "January works"},
		{"**January** works", threads.FormatPlain, true, "**January** works"},
		{"\n \n  two   words \nmore", "", false, "two words"},
		{"# Opening\n\nmore", "", true, "Opening"},
		{"# Opening", "", false, "# Opening"},
		{"", "", false, ""},
		{" \n\n", threads.FormatPlain, false, ""},
	} {
		assert.Equal(t, c.want, written{c.body, c.format}.first(c.onPage), "%q", c.body)
	}
	long := written{strings.Repeat("é", 300), threads.FormatPlain}.first(false)
	assert.Equal(t, strings.Repeat("é", MaxText)+"…", long)
}
