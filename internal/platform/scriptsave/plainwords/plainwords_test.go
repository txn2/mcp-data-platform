package plainwords

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestOfSource(t *testing.T) {
	for name, c := range map[string]struct{ source, why, text, hint string }{
		"nothing":     {" \n", NoCode, "", ""},
		"a colon":     {"def main()\n    pass\n", Mistakes, "A colon is missing.", "Write “:” at the end of the line."},
		"a quote":     {"x = \"abc\n", Mistakes, "A text is not closed.", "Write the same quote at the end of the text."},
		"a bracket":   {"def main():\n    x = (1, 2\n", Mistakes, "A bracket is not closed.", "Add the closing bracket."},
		"a name":      {"def main():\n    rows = 1\n    return rwos\n", Mistakes, "The name “rwos” is not defined.", "Did you mean “rows”?"},
		"too much":    {"# " + strings.Repeat("x", script.MaxSourceBytes), TooLong, "", ""},
		"indentation": {"def main():\n    x = 1\n      y = 2\n", Mistakes, "The spaces at the start of the line do not fit.", "Use the same number of spaces as the lines around it."},
	} {
		got := OfSource(c.source)
		require.Len(t, got, 1, name)
		assert.Equal(t, c.why, got[0].Why, name)
		assert.True(t, strings.HasPrefix(got[0].Title, "It cannot be saved: "), name)
		if c.text != "" {
			require.NotEmpty(t, got[0].Items, name)
			assert.Equal(t, c.text, got[0].Items[0].Text, name)
			assert.Equal(t, c.hint, got[0].Items[0].Hint, name)
			assert.Positive(t, got[0].Items[0].Line, name)
		}
	}
	assert.Nil(t, OfSource("def main():\n    \"\"\"Does it.\"\"\"\n    return 1\n"))
}

// Each reason the real gate gives has its own words.
func TestOf_TheGatesReasons(t *testing.T) {
	const head = "def main():\n    \"\"\"Adds.\"\"\"\n    return add(1, 2)\n\n\ndef add(a, b):\n    \"\"\"Adds two.\"\"\"\n    if a > 100:\n" +
		"        print(a)\n        print(b)\n        print(a + b)\n        print(a - b)\n        print(a * b)\n    return a + b\n"
	gate := &scriptsave.Gate{}
	check := func(source string) []Refusal {
		return Of(gate.Check(t.Context(), scriptsave.Request{Name: "x", Source: source}))
	}
	none := check(head)
	require.Len(t, none, 1)
	assert.Equal(t, NoTests, none[0].Why)

	little := check(head + "\n\ndef test_add():\n    \"\"\"Three.\"\"\"\n    assert.eq(add(1, 2), 3)\n")
	require.Len(t, little, 1)
	assert.Equal(t, TooLittle, little[0].Why)
	assert.Contains(t, little[0].Text, "At least 80% is needed")
	require.NotEmpty(t, little[0].Items)
	assert.Contains(t, little[0].Items, Item{Line: 8, ToLine: 12})

	wrong := check(head + "\n\ndef test_add():\n    \"\"\"Four.\"\"\"\n    assert.eq(add(1, 2), 4)\n")
	require.Len(t, wrong, 1)
	assert.Equal(t, "It cannot be saved: 1 of 1 test failed", wrong[0].Title)
	assert.Equal(t, "test_add", wrong[0].Items[0].Name)

	nothing := check(head + "\n\ndef test_add():\n    \"\"\"Nothing.\"\"\"\n    add(1, 2)\n")
	require.Len(t, nothing, 1)
	assert.Equal(t, "It cannot be saved: a test compares nothing", nothing[0].Title)

	lint := check("def main():\n    x = 1\n    return 2\n")
	require.NotEmpty(t, lint)
	assert.Equal(t, "It cannot be saved: 2 mistakes", lint[0].Title)
	texts := []string{lint[0].Items[0].Text, lint[0].Items[1].Text}
	assert.ElementsMatch(t, []string{"The function “main” has no description.", "“x” is set but never used."}, texts)

	long := Of(gate.Check(t.Context(), scriptsave.Request{Source: head, ChangeSummary: strings.Repeat("é", 501)}))
	require.Len(t, long, 1)
	assert.Contains(t, long[0].Text, "at most 500 characters")
}
