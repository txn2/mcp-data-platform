package axe

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSource_IsThePinnedRuleSet(t *testing.T) {
	assert.True(t, strings.HasPrefix(Source, "/*! axe v4.14.1"), "SOURCE.md names the version shipped")
}

func TestPlain_DropsControlCharactersAndBounds(t *testing.T) {
	assert.Equal(t, "abéc", Plain("a\x00b\n\u0085 é\x7fc", 100))
	assert.Equal(t, "abc...", Plain("abcdef", 3))
	assert.Equal(t, "...", Plain("é", 1), "a cut never splits a character")
}

func TestRead_SortsBoundsAndStripsValues(t *testing.T) {
	found, _ := json.Marshal([]any{
		[]any{"heading-order", "moderate", "Heading levels should only increase by one", 1, []string{"h4"}},
		[]any{"image-alt", "critical", "Images must have alternate text", 2, []string{"img.logo", "#x\x01y", `input[value="hunter2"]`, "img.d"}},
		[]any{"odd", "bogus", "x", -1, []string{}},
	})
	a := Read(string(found))
	assert.Empty(t, a.Error)
	assert.Equal(t, 3, a.Total)
	assert.Equal(t, map[string]int{"critical": 1, "serious": 0, "moderate": 1, "minor": 1}, a.ByImpact)
	assert.Equal(t, "image-alt", a.Problems[0].Rule)
	assert.Equal(t, []string{"img.logo", "#xy", "input"}, a.Problems[0].Selectors, "three selectors, plain, with no field value")
	assert.Equal(t, "minor", a.Problems[2].Impact)
	assert.Zero(t, a.Problems[2].Elements)
	assert.NotContains(t, string(must(json.Marshal(a))), "hunter2")
}

func must(b []byte, _ error) []byte { return b }

func TestReadViolations_Bounds(t *testing.T) {
	many := make([]any, 0, MaxProblems+12)
	for i := range MaxProblems + 12 {
		many = append(many, []any{fmt.Sprint("r", i), "serious", strings.Repeat("h", 2*maxHelpText), i, []string{strings.Repeat("s", 2*maxSelectorText)}})
	}
	raw, _ := json.Marshal(many)
	a := Read(string(raw))
	assert.Len(t, a.Problems, MaxProblems)
	assert.Equal(t, MaxProblems+12, a.Total)
	assert.Equal(t, MaxProblems+12, a.ByImpact["serious"])
	assert.LessOrEqual(t, len(a.Problems[0].Help), maxHelpText+3)
	assert.LessOrEqual(t, len(a.Problems[0].Selectors[0]), maxSelectorText+3)
	assert.Equal(t, MaxProblems+11, a.Problems[0].Elements, "most elements first within an impact")
	for _, bad := range []string{`[["a"]]`, `[["a","b","c","d","e"]]`, `[1]`} {
		assert.Equal(t, CheckFailed, Read(bad).Error, bad)
	}
}
