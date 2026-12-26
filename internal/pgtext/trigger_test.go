package pgtext

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTrigger(t *testing.T) {
	for _, c := range []struct {
		tgtype        int
		timing, level string
		events        []string
	}{
		{0, "after", "statement", []string{}},
		{1 | 2 | 4 | 16, "before", "row", []string{"insert", "update"}},
		{64 | 8 | 1, "instead_of", "row", []string{"delete"}},
		{32, "after", "statement", []string{"truncate"}},
	} {
		timing, events, level := Trigger(c.tgtype)
		assert.Equal(t, c.timing, timing)
		assert.Equal(t, c.events, events)
		assert.Equal(t, c.level, level)
	}
}
