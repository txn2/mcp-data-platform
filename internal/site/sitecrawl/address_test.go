package sitecrawl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckRequest_AddsTheScheme(t *testing.T) {
	for typed, want := range map[string]string{
		"www.example.org":          "https://www.example.org",
		"www.example.org/a?b=c":    "https://www.example.org/a?b=c",
		"www.example.org:8443/a":   "https://www.example.org:8443/a",
		"http://www.example.org/a": "http://www.example.org/a",
	} {
		for _, start := range []string{typed, " " + typed + " "} {
			root, err := checkRequest(Request{Start: start})
			require.NoError(t, err, start)
			assert.Equal(t, want, root.String())
		}
	}
	assert.Equal(t, "https://www.example.org/a", SourceOf("www.example.org/a?token=x"))
	for _, bad := range []string{"", " ", "ftp://www.example.org", "file:///etc/hosts", "javascript:alert(1)", "me:pw@www.example.org"} {
		_, err := checkRequest(Request{Start: bad})
		require.Error(t, err, bad)
	}
}
