package exportrecord

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
)

func TestHeadOf(t *testing.T) {
	long := strings.Repeat("a", 9) + "é" + "tail"
	for name, c := range map[string]struct {
		data, contentType string
		limit             int
		want              *Head
	}{
		"all of a short text":            {"# Report\n", "text/markdown", 2048, &Head{Body: "# Report\n"}},
		"exactly the limit":              {"abcd", "text/csv", 4, &Head{Body: "abcd"}},
		"cut":                            {"abcde", "application/x-ndjson", 4, &Head{Body: "abcd", Truncated: true}},
		"cut between characters":         {long, "text/html", 10, &Head{Body: strings.Repeat("a", 9), Truncated: true}},
		"an empty file":                  {"", "text/csv", 10, &Head{}},
		"a workbook":                     {"PK\x03\x04", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", 10, nil},
		"a PDF":                          {"%PDF-1.7", "application/pdf", 10, nil},
		"an image":                       {"\x89PNG", "image/png", 10, nil},
		"bytes that are not text":        {"\xff\xfe\x00", "text/plain", 10, nil},
		"a run that asks for no preview": {"abc", "text/csv", 0, nil},
	} {
		assert.Equal(t, c.want, HeadOf([]byte(c.data), c.contentType, c.limit), name)
	}
	assert.Equal(t, Head{Truncated: true}, Head{Body: "ab"}.Cut(0))
	assert.Equal(t, Head{Truncated: true}, Head{Body: "ab"}.Cut(-1))
}

// A record stored or handed to the script carries nothing of the body.
func TestARecordKeepsItsHeadOutOfStorageAndTheScript(t *testing.T) {
	r := Record{Name: "o", Format: "csv", Head: &Head{Body: "region\nwest\n"}}
	stored, err := json.Marshal(r)
	require.NoError(t, err)
	assert.NotContains(t, string(stored), "west")
	d, ok := Value(r).(*starlark.Dict)
	require.True(t, ok)
	assert.NotContains(t, d.String(), "west")
}
