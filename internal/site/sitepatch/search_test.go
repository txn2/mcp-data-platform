package sitepatch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func TestCollect_ReportsUpToTheLimit(t *testing.T) {
	match := func(n int) []textpatch.Match { return make([]textpatch.Match, n) }
	var got TreeMatches
	got.Collect([]*FileMatches{nil, {Path: "a", Count: 2, Matches: match(2)}, {Path: "b", Count: 3, Matches: match(3)}, {Path: "c", Count: 1, Matches: match(1)}}, Page{}, 3)
	assert.Equal(t, 6, got.Count)
	assert.True(t, got.Truncated)
	assert.Len(t, got.Files, 2)
	assert.Len(t, got.Files[1].Matches, 1)
	assert.True(t, got.Files[1].Truncated)

	var empty TreeMatches
	empty.Collect(nil, Page{}, 0)
	assert.NotNil(t, empty.Files)
}
