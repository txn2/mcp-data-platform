package sitecache

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestForms is which form of a file each request is sent: what it accepts, the
// file itself when compressing is not worth it, and the file itself to someone
// who would otherwise wait.
func TestForms(t *testing.T) {
	forms := NewForms(NewFiles(1<<20, "", 0))
	text := bytes.Repeat([]byte("a line of a stylesheet\n"), 500)

	for accept, want := range map[string]string{"br, gzip": "br", "gzip": "gz", "": ""} {
		var enc string
		require.Eventually(t, func() bool {
			var form []byte
			form, enc = forms.For(t.Context(), accept, "text", text)
			return enc == want && (enc == "") == bytes.Equal(form, text)
		}, time.Minute, time.Millisecond, "%q was sent %q", accept, enc)
	}

	tiny := []byte("x")
	form, enc := forms.For(t.Context(), "br", "tiny", tiny)
	assert.Equal(t, tiny, form)
	assert.Empty(t, enc, "a form that is no smaller is not sent")

	gone, cancel := context.WithCancel(t.Context())
	cancel()
	forms.one <- struct{}{} // another file is being compressed
	form, enc = forms.For(gone, "br", "other", text)
	<-forms.one
	assert.Equal(t, text, form)
	assert.Empty(t, enc)
}
