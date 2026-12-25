package usecount

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWords(t *testing.T) {
	order := []string{"project", "site"}
	none := func(string) bool { return false }
	assert.Empty(t, Usage{}.Words(none, order), "nothing uses it")
	assert.Equal(t, "3 items use it: 2 projects and 1 site have the group. Clear them first, or retire its attributes to stop them being offered.",
		Usage{Added: map[string]int{"site": 1, "project": 2}}.Words(none, order))
	assert.Contains(t, Usage{Holding: map[string]int{"project": 1}}.Words(func(string) bool { return true }, order),
		"1 item uses it: 1 project holds a value.")
	assert.Contains(t, Usage{Holding: map[string]int{"site": 1}}.Words(none, order),
		"1 site it was removed from still holds a value")
}
