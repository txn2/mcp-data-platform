package sitetree

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func TestNewOutputs_IsBounded(t *testing.T) {
	many := make([]site.File, 0, MaxOutputs+5)
	for i := range MaxOutputs + 5 {
		many = append(many, site.File{Path: fmt.Sprintf("p%d", i)})
	}
	out := NewOutputs(many[:1], many, []string{"gone"})
	assert.Equal(t, []string{"p0"}, out.Changed)
	assert.Len(t, out.Added, MaxOutputs-1)
	assert.Empty(t, out.Removed)
	assert.True(t, out.Truncated)

	none := NewOutputs(nil, nil, nil)
	assert.NotNil(t, none.Added)
	assert.NotNil(t, none.Changed)
	assert.NotNil(t, none.Removed)
	assert.False(t, none.Truncated)
}

func TestCollect_ReportsUpToTheLimit(t *testing.T) {
	match := func(n int) []textpatch.Match { return make([]textpatch.Match, n) }
	var got TreeMatches
	got.Collect([]*FileMatches{nil, {Path: "a", Count: 2, Matches: match(2)}, {Path: "b", Count: 3, Matches: match(3)}, {Path: "c", Count: 1, Matches: match(1)}}, 3)
	assert.Equal(t, 6, got.Count)
	assert.True(t, got.Truncated)
	assert.Len(t, got.Files, 2)
	assert.Len(t, got.Files[1].Matches, 1)
	assert.True(t, got.Files[1].Truncated)

	var empty TreeMatches
	empty.Collect(nil, 0)
	assert.NotNil(t, empty.Files)
}
