package siteescape

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatchingReadsAMarkAsItsCharacter(t *testing.T) {
	s := Mark("red;green;blue")
	assert.NotContains(t, s, ";", "the record is marked")
	assert.True(t, Contains(s, ";"))
	assert.Equal(t, 3, len(Split(s, ";")))
	assert.Equal(t, "redgreenblue", Replace(s, ";", "", -1))
	assert.Equal(t, "red-green"+Mark(";")+"blue", Replace(s, ";", "-", 1))
	assert.Equal(t, "red"+Mark(";")+"green-blue", ReplaceLast(s, ";", "-"))
	assert.Equal(t, s, ReplaceLast(s, "?", "-"))
	assert.Equal(t, 3, Index(s, ";"))
	assert.Equal(t, len(s)-len("blue")-len(Mark(";")), LastIndex(s, ";"))
	assert.Equal(t, -1, Index(s, "?"))
	assert.Equal(t, -1, LastIndex(s, "?"))
	assert.True(t, Same(s, "red;green;blue"))
	assert.False(t, Same(s, "red;green"))
	assert.Equal(t, "red;green;blue", Compared(s))
	assert.Equal(t, "plain", Compared("plain"))
	assert.Equal(t, 0, Index(s, ""))
	assert.Equal(t, []string{"a", "b"}, Split("a,b", ","), "unmarked text is split as strings.Split does")
	assert.Equal(t, "a-b", Replace("a,b", ",", "-", -1))
	assert.Equal(t, 1, Index("a,b", ","))
	assert.Equal(t, 1, LastIndex("a,b", ","))
	assert.Equal(t, "xax"+Mark(";"), Replace(Mark("a;"), "", "x", 2), "an empty match is put between characters")
}

func TestMatchingNeverUnmarksWhatItReturns(t *testing.T) {
	s := Mark(`<x" onload="y">`)
	for _, out := range []string{Replace(s, "x", "", -1), ReplaceLast(s, "y", ""), Split(s, "o")[0]} {
		assert.NotContains(t, out, `"`)
	}
}

func TestSameReadsMarksOnEitherSide(t *testing.T) {
	assert.True(t, Same("a;b", "a;b"))
	assert.True(t, Same(Mark("a;b"), "a;b"))
	assert.False(t, Same(Mark("a;b"), "a:b"))
}

func TestComparedReadsEachMark(t *testing.T) {
	assert.Equal(t, "a;b=c", Compared(Mark("a;b=c")))
	assert.Equal(t, "plain", Compared("plain"))
}

// Text with marks still compares the characters no mark stands for as they are.
func TestSameKeepsUnmarkedCharacters(t *testing.T) {
	assert.True(t, Same(Mark("x;y")+"z", "x;yz"))
	assert.False(t, Same(Mark("x;y")+"z", "x;yq"))
	unassigned := string(firstMark + 0x30) // in the marks' range, standing for no character
	assert.True(t, Same(Mark(";")+unassigned, ";"+unassigned))
}
