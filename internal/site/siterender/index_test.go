package siterender

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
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

// What reads a file, its collection or a page's front matter goes with it, and
// what reads the release does not.
func TestWithoutLeavesOutWhatReadAFile(t *testing.T) {
	in := &Index{Version: indexVersion, Entries: []Entry{
		{Output: "a.html", Inputs: []string{"_data/posts/a.json"}},
		{Output: "b.html", Inputs: []string{"_data/posts/b.json"}},
		{Output: "list.html", Inputs: []string{inputData + "posts"}},
		{Output: "tags.html", Inputs: []string{inputData + "tags", inputPages}},
		{Output: "app.js", Inputs: []string{sitebuild.SiteMetaInput}},
	}}
	kept, dropped := in.Without([]string{"_data/posts/a.json"})
	assert.Equal(t, map[string]bool{"a.html": true, "list.html": true}, dropped)
	assert.Len(t, kept.Entries, 3)
	assert.Equal(t, indexVersion, kept.Version)
	assert.Len(t, in.Entries, 5, "the index itself is as it was")
}
