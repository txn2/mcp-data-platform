package dataregion

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

func TestInMarkdownFence(t *testing.T) {
	doc := "line1\n```\nfenced backtick\n```\nline5\n~~~\ntilde fenced\n```\nstill tilde fenced\n~~~\nline11\n"
	tests := map[int]bool{
		1:  false, // plain text
		3:  true,  // inside a backtick fence
		5:  false, // after it closed
		7:  true,  // inside a tilde fence
		9:  true,  // a ``` line inside a tilde fence is content, not a close
		11: false, // after the tilde fence closed
	}
	for line, want := range tests {
		assert.Equal(t, want, inMarkdownFence(doc, line), "line %d", line)
	}
	assert.False(t, inMarkdownFence(doc, 99), "past the document is not in a fence")
}

func TestSplice(t *testing.T) {
	html := `<h1>Revenue</h1><script type="application/json" id="data">{"old":1}</script>`
	out, err := Splice("dash", html, contenttype.HTML, []byte(`{"new":2}`))
	assert.NoError(t, err)
	assert.Equal(t, `<h1>Revenue</h1><script type="application/json" id="data">{"new":2}</script>`, out)

	jsx := "export default () => <script id=\"data\">{`x`}</script>"
	out, err = Splice("dash", jsx, contenttype.JSX, []byte("{\"a\":\"`${b}`\\\\\"}"))
	assert.NoError(t, err)
	assert.Contains(t, out, "{`{\"a\":\"\\`\\${b}\\`\\\\\\\\\"}`}")

	_, err = Splice("dash", "<p>no region</p>", contenttype.HTML, []byte(`{}`))
	assert.ErrorContains(t, err, `output "dash" has no data region`)

	two := `<div id="data">1</div><div id="data">2</div>`
	_, err = Splice("dash", two, contenttype.HTML, []byte(`{}`))
	assert.ErrorContains(t, err, "marks more than one element")
	assert.NotContains(t, err.Error(), "fenced code block")
	_, err = Splice("dash", two, contenttype.Markdown, []byte(`{}`))
	assert.ErrorContains(t, err, "fenced code block also matches")

	fenced := "# Title\n\n```\n<div id=\"data\">x</div>\n```\n"
	_, err = Splice("dash", fenced, contenttype.Markdown, []byte(`{}`))
	assert.ErrorContains(t, err, "inside a fenced code block")
}
