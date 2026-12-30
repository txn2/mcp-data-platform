package waitson

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOn(t *testing.T) {
	mine := ByName(Owner, "site", "Dana@example.com")
	assert.True(t, mine.Is("dana@example.com"))
	assert.False(t, mine.Is("lee@example.com"))
	assert.False(t, ByName(Named, "", "").Is(""), "no address is nobody's")
	assert.Empty(t, mine.Queue)

	assert.Equal(t, On{People: []string{}, Why: Queue, Queue: Administrators}, InQueue())
	assert.Equal(t, "finance, operations", InQueue("finance", "operations").Queue)
	assert.False(t, InQueue().Is("dana@example.com"))
}
