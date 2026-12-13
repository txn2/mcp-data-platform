package siterender

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gzipped(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write(raw)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// A stored index decodes to what was stored; one that is not gzip, or not
// JSON inside, decodes to nil and costs a full render.
func TestDecodeIndexReadsAStoredIndex(t *testing.T) {
	stored := &Index{Version: indexVersion, Entries: []Entry{{Output: "index.html", Source: "index.html"}}}
	raw, err := json.Marshal(stored)
	require.NoError(t, err)
	got := DecodeIndex(gzipped(t, raw))
	require.NotNil(t, got)
	assert.Equal(t, "index.html", got.SourceOf("index.html"))

	assert.Nil(t, DecodeIndex([]byte("not gzip")))
	assert.Nil(t, DecodeIndex(gzipped(t, []byte("not json"))))
}
