package conversations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExcerptOf(t *testing.T) {
	assert.Equal(t, "Two lines", excerptOf("Two\n  lines", ""))
	long := strings.Repeat("filler ", 60) + "Bonuses at the end " + strings.Repeat("more ", 60)
	assert.True(t, strings.HasPrefix(excerptOf(long, ""), "filler"))
	got := excerptOf(long, "bonuses")
	assert.Contains(t, got, "Bonuses at the end")
	assert.True(t, strings.HasPrefix(got, "\u2026") && strings.HasSuffix(got, "\u2026"))
	assert.Equal(t, excerptOf(long, ""), excerptOf(long, "nowhere"))
	assert.LessOrEqual(t, len([]rune(got)), excerptRunes+2)
	assert.Contains(t, excerptOf(strings.Repeat("filler ", 60)+"last", "last"), "last")
}
