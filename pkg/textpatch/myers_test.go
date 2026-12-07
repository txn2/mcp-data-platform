package textpatch

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sides is what an edit script says each text holds.
func sides(script []diffLine) (a, b []string, changes int) {
	a, b = []string{}, []string{}
	for _, l := range script {
		if l.tag != tagInsert {
			a = append(a, l.text)
		}
		if l.tag != tagDelete {
			b = append(b, l.text)
		}
		if l.tag != tagEqual {
			changes++
		}
	}
	return a, b, changes
}

// The script reproduces both texts and is as short as the LCS's.
func TestDiffByEdits_MatchesTheTable(t *testing.T) {
	r := rand.New(rand.NewSource(1)) //nolint:gosec // a repeatable sequence
	text := func() []string {
		out := make([]string, r.Intn(12))
		for i := range out {
			out[i] = string("abc"[r.Intn(3)])
		}
		return out
	}
	for range 3000 {
		a, b := text(), text()
		got, ok := diffByEdits(a, b)
		require.True(t, ok)
		gotA, gotB, changes := sides(got)
		require.Equal(t, a, gotA)
		require.Equal(t, b, gotB)
		_, _, want := sides(backtrack(lcsTable(a, b), a, b))
		require.Equal(t, want, changes, "%v %v", a, b)
	}
}

func TestUnifiedDiff_EditsFarApartAreSmallHunks(t *testing.T) {
	for name, line := range map[string]func(int) string{
		"distinct lines": func(i int) string { return fmt.Sprintf("line %d", i) },
		"repeated lines": func(int) string { return "<li>item</li>" },
	} {
		t.Run(name, func(t *testing.T) {
			lines := make([]string, 3200)
			for i := range lines {
				lines[i] = line(i)
			}
			before := strings.Join(lines, "\n")
			lines[50], lines[3050] = "first", "second"
			diff := UnifiedDiff(before, strings.Join(lines, "\n"), 0)
			assert.Equal(t, 2, strings.Count(diff, "@@ -"))
			assert.Less(t, len(diff), 1000)
			assert.Contains(t, diff, "+first")
			assert.Contains(t, diff, "+second")
		})
	}
}

// Texts that differ throughout are one block, not an unbounded search.
func TestUnifiedDiff_TextsThatDifferThroughoutAreOneBlock(t *testing.T) {
	a, b := make([]string, 3000), make([]string, 3000)
	for i := range a {
		a[i], b[i] = fmt.Sprint("a", i), fmt.Sprint("b", i)
	}
	diff := UnifiedDiff(strings.Join(a, "\n"), strings.Join(b, "\n"), 0)
	assert.True(t, strings.HasPrefix(diff, "@@ -1,3000 +1,3000 @@\n-a0\n-a1\n"))
}

func TestPatchFields_ShortensLongLinesUnlessVerbose(t *testing.T) {
	body := strings.Repeat("word ", 4000)
	res, err := Apply("start "+body, []Edit{{Find: "start", Replace: "begin"}}, Options{})
	require.NoError(t, err)
	short, _ := PatchFields(res, false)[FieldDiff].(string)
	assert.Less(t, len(short), 1000)
	assert.Contains(t, short, "begin")
	full, _ := PatchFields(res, true)[FieldDiff].(string)
	assert.Equal(t, res.Diff, full)
	assert.Greater(t, len(full), 2*len(body))
}
