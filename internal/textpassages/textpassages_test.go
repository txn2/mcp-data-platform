package textpassages

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompareAnswersOnlyWhatDiffers(t *testing.T) {
	before := "# Sales\n\nA sale counts when ordered.\n\nThe same.\n\n## Returns\n\nOld rule.\n\nStays."
	after := "# Sales\n\nA sale counts when paid.\n\nThe same.\n\n## Returns\n\nStays.\n\nNew rule."
	assert.Equal(t, []Passage{
		{Heading: "Sales", Before: "A sale counts when ordered.", After: "A sale counts when paid."},
		{Heading: "Returns", Before: "Old rule."},
		{Heading: "Returns", After: "New rule."},
	}, Compare(before, after))
	assert.Empty(t, Compare(before, before))
	assert.Equal(t, []Passage{{After: "All new."}}, Compare("", "All new."))
	assert.Equal(t, []Passage{{Before: "All gone."}}, Compare("All gone.", ""))
}

// Whatever differs, the kept paragraphs with one side give that side back.
func TestEditsRebuildBothTexts(t *testing.T) {
	// The first byte is how many paragraphs a text has, the others are which.
	text := func(from []byte) []string {
		out := make([]string, from[0]%12)
		for i := range out {
			n := from[i+1] % 4
			out[i] = "abcd"[n : n+1]
		}
		return out
	}
	for i := range 2000 {
		sum := sha256.Sum256([]byte(strconv.Itoa(i)))
		a, b := text(sum[:16]), text(sum[16:])
		was, is := []string{}, []string{}
		for _, s := range edits(a, b) {
			if s.kind != added {
				was = append(was, s.text)
			}
			if s.kind != removed {
				is = append(is, s.text)
			}
		}
		require.Equal(t, a, was)
		require.Equal(t, b, is)
	}
}

func TestCompareOfTextsWithNothingInCommon(t *testing.T) {
	const paragraphs = 3000
	a, b := make([]string, 0, paragraphs), make([]string, 0, paragraphs)
	for i := range paragraphs {
		a, b = append(a, fmt.Sprint("a", i)), append(b, fmt.Sprint("b", i))
	}
	got := Compare(strings.Join(a, "\n\n"), strings.Join(b, "\n\n"))
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Before, "a2999")
	assert.Contains(t, got[0].After, "b2999")
}
