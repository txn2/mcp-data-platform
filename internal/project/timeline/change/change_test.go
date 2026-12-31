package change

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

func TestSharedIsTheDiscussions(t *testing.T) {
	assert.Equal(t, threads.VisibilityShared, visibilityShared)
}

// TestAReaderOfNoDiscussions: no statement of theirs reads a comment.
func TestAReaderOfNoDiscussions(t *testing.T) {
	statements := func(r Reader) map[string]int {
		r.Opens = func() []string { return nil }
		a, out := &Args{Reader: r}, map[string]int{}
		for _, s := range Sources() {
			if s.SQL(a) != "" {
				out[s.Actions[0]]++
			}
		}
		return out
	}
	assert.Zero(t, statements(Reader{})[Commented])
	assert.Equal(t, 2, statements(Reader{Discusses: true})[Commented])
	assert.NotContains(t, workCommentSQL(&Args{Discusses: true}), "visibility")
	assert.Contains(t, workCommentSQL(&Args{Discusses: true, SharedOnly: true}), "t.visibility = 'shared'")
}

// TestAnArgumentIsPassedOnce, however often a statement names it.
func TestAnArgumentIsPassedOnce(t *testing.T) {
	a := &Args{}
	assert.Equal(t, []string{"$1", "$2", "$1"}, []string{a.Add("from", 1), a.Add("to", 2), a.Add("from", 1)})
	assert.Equal(t, []any{1, 2}, a.Values)
}
