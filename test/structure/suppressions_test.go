// This file counts the lint suppressions in production code (#3202). Every
// directive carries a reason, and nothing counted them: they grew from 510
// lines at v1.126.0 to 2,410 at v1.191.0.
//
// Run: go test -run TestSuppressionCounts ./test/structure/
package structure_test

import (
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	suppressionsFile = "suppression_counts.tsv"
	// gosecRow counts the directives standalone gosec reads.
	gosecRow = "#nosec"
	// everyLinterRow counts a nolint directive naming no linter.
	everyLinterRow = "(every linter)"
)

var updateSuppressions = flag.Bool("update-suppressions", false,
	"rewrite test/structure/testdata/suppression_counts.tsv from the tree")

// directiveRe is the directive as golangci-lint reads it: a comment opening with
// the word nolint, then the linters up to a space or the explanation.
var directiveRe = regexp.MustCompile(`^//\s*nolint(?::([^/]*))?(?:\s|//|$)`)

// countSuppressions adds the directives in one Go source to counts: one for
// each linter a nolint directive names, and one for each gosec directive.
func countSuppressions(src []byte, counts map[string]int) {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile("", fset.Base(), len(src)), src, nil, scanner.ScanComments)
	for {
		_, tok, text := s.Scan()
		if tok == token.EOF {
			return
		}
		if tok != token.COMMENT {
			continue
		}
		if strings.Contains(text, "#nosec") || strings.HasPrefix(text, "//gosec:disable") {
			counts[gosecRow]++
		}
		m := directiveRe.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		if strings.TrimSpace(m[1]) == "" {
			counts[everyLinterRow]++
			continue
		}
		for linter := range strings.SplitSeq(m[1], ",") {
			counts[strings.ToLower(strings.TrimSpace(linter))]++
		}
	}
}

// treeSuppressions counts the directives in every production file under cmd,
// internal and pkg, whatever its build tags.
func treeSuppressions(t *testing.T) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, dir := range []string{"cmd", "internal", "pkg"} {
		err := filepath.WalkDir(rootPath(t, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path) //nolint:gosec // a source file of this module
			if err != nil {
				return fmt.Errorf("reading %s: %w", path, err)
			}
			countSuppressions(src, counts)
			return nil
		})
		require.NoError(t, err)
	}
	return counts
}

// checkSuppressions compares the tree's counts with the table's.
func checkSuppressions(tree, table map[string]int) []string {
	names := maps.Clone(tree)
	maps.Copy(names, table)
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		switch n, listed := tree[name], table[name]; {
		case n > listed:
			problems = append(problems, fmt.Sprintf("%s: %d suppressions, and the table allows %d. Fix what the linter reports, or remove another suppression of it; "+
				"the table's counts only fall", name, n, listed))
		case n < listed:
			problems = append(problems, fmt.Sprintf("%s: %d suppressions, and the table says %d; lower it with -args -update-suppressions", name, n, listed))
		}
	}
	return problems
}

// TestSuppressionCounts fails when the production lint suppressions and the
// checked-in table differ. That no count rises is `make ratchet-check`, which
// compares the table with the merge base.
func TestSuppressionCounts(t *testing.T) {
	tree := treeSuppressions(t)
	require.NotEmpty(t, tree, "no suppression found: the scan reads nothing")
	path := filepath.Join("testdata", suppressionsFile)
	if *updateSuppressions {
		var b strings.Builder
		for line := range strings.SplitAfterSeq(readTable(t, suppressionsFile), "\n") {
			if strings.HasPrefix(line, "# ") {
				_, _ = b.WriteString(line)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(tree)) {
			_, _ = fmt.Fprintf(&b, "%s\t%d\n", name, tree[name])
		}
		require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
		return
	}
	table, problems := parseCounts(readTable(t, suppressionsFile))
	require.Empty(t, problems, path)
	problems = checkSuppressions(tree, table)
	assert.Empty(t, problems, "test/structure/testdata/%s (CONTRIBUTING.md, gate 10):\n  %s", suppressionsFile, strings.Join(problems, "\n  "))
}

// TestSuppressionCountsFire shows what is counted and each failure.
func TestSuppressionCountsFire(t *testing.T) {
	src := `package a

// A sentence that mentions nolint:errcheck is not a directive.
const s = "//nolint:errcheck"

func f() {
	g() //nolint:errcheck // best effort
	g() //nolint:errcheck,gosec // two linters
	g() // nolint: revive
	g() //nolint
	g() // #nosec G104 -- best effort
	g() //gosec:disable G104 -- the newer spelling
}
`
	counts := map[string]int{}
	countSuppressions([]byte(src), counts)
	assert.Equal(t, map[string]int{"errcheck": 2, "gosec": 1, "revive": 1, everyLinterRow: 1, gosecRow: 2}, counts)

	assert.Empty(t, checkSuppressions(counts, counts))
	problems := checkSuppressions(map[string]int{"errcheck": 3, "revive": 1}, map[string]int{"errcheck": 2, "revive": 2})
	require.Len(t, problems, 2)
	assert.Contains(t, problems[0], "errcheck: 3 suppressions, and the table allows 2")
	assert.Contains(t, problems[1], "lower it")
}
