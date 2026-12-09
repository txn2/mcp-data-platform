package sitelimit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLimiter_OneSiteCannotTakeTheOthersShare(t *testing.T) {
	l := New(3, 2)
	assert.True(t, l.Take("a"))
	assert.True(t, l.Take("a"))
	assert.False(t, l.Take("a"), "a site's own limit")
	assert.True(t, l.Take("b"), "another site still answers")
	assert.False(t, l.Take("c"), "the limit in all")

	l.Done("a")
	assert.True(t, l.Take("c"))
	l.Done("a")
	l.Done("b")
	l.Done("c")
	assert.Empty(t, l.by, "a site with nothing in flight is not held")
	assert.Zero(t, l.inUse)
}
