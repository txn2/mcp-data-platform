// This file caps how many first-party packages an ordinary package imports
// (#3202). TestPackageImportRatchet records a new import and never refuses
// one, and the packages importing more than fifteen others grew to 54.
//
// Run: go test -run TestImportCeilings ./test/structure/
package structure_test

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	importCeilingsFile = "import_ceilings.tsv"

	// maxPackageImports is how many first-party packages an ordinary package
	// may import. The median package imports three.
	maxPackageImports = 15
)

// parseCounts reads a table of names and counts.
func parseCounts(raw string) (counts map[string]int, problems []string) {
	counts = map[string]int{}
	for _, row := range tableRows(raw) {
		if len(row) != 2 {
			problems = append(problems, fmt.Sprintf("%q: want a name, a tab and a count", strings.Join(row, "\t")))
			continue
		}
		n, err := strconv.Atoi(row[1])
		_, twice := counts[row[0]]
		if err != nil || twice {
			problems = append(problems, fmt.Sprintf("%q: the count is not a number, or the name is listed twice", strings.Join(row, "\t")))
			continue
		}
		counts[row[0]] = n
	}
	return counts, problems
}

// importsOf groups the graph's edges by importer.
func importsOf(edges []string) map[string][]string {
	imports := map[string][]string{}
	for _, edge := range edges {
		from, to, _ := strings.Cut(edge, " -> ")
		imports[from] = append(imports[from], to)
	}
	return imports
}

// checkCeilings compares each ordinary package's imports with its ceiling:
// maxPackageImports, or the count listed for a package above it. recorded is
// the ratchet's golden file, so an import not in it yet is named as the added one.
func checkCeilings(edges []string, areas map[string]string, ceilings map[string]int, recorded map[string]bool) []string {
	var problems []string
	imports := importsOf(edges)
	for _, pkg := range slices.Sorted(maps.Keys(imports)) {
		if areas[pkg] == areaComposition {
			continue
		}
		n := len(imports[pkg])
		listed, isListed := ceilings[pkg]
		ceiling := max(listed, maxPackageImports)
		switch {
		case n > ceiling:
			var added []string
			for _, to := range imports[pkg] {
				if !recorded[pkg+" -> "+to] {
					added = append(added, to)
				}
			}
			named := ""
			if len(added) > 0 {
				named = ", adding " + strings.Join(added, ", ")
			}
			problems = append(problems, fmt.Sprintf("%s imports %d first-party packages%s; its ceiling is %d. "+
				"Move the code that needs the import to another package, or invert the dependency behind an interface.", pkg, n, named, ceiling))
		case isListed && n <= maxPackageImports:
			problems = append(problems, fmt.Sprintf("%s imports %d, within the %d every package has; remove its entry", pkg, n, maxPackageImports))
		case isListed && n < listed:
			problems = append(problems, fmt.Sprintf("%s imports %d; lower its ceiling from %d", pkg, n, listed))
		}
	}
	for _, pkg := range slices.Sorted(maps.Keys(ceilings)) {
		if _, ok := imports[pkg]; !ok || areas[pkg] == areaComposition {
			problems = append(problems, pkg+" is composition or is gone; remove its entry")
		}
	}
	return problems
}

// TestImportCeilings fails when an ordinary package imports more first-party
// packages than its ceiling, and when a ceiling is above what the package
// imports. Composition packages have no ceiling; -v logs their counts.
func TestImportCeilings(t *testing.T) {
	edges := firstPartyEdges(firstPartyPackages(t))
	areas, _, _ := treeAreas(t, edges)
	ceilings, problems := parseCounts(readTable(t, importCeilingsFile))
	require.Empty(t, problems, "test/structure/testdata/%s", importCeilingsFile)
	golden, err := os.ReadFile(allowedImportsPath(t))
	require.NoError(t, err)

	problems = checkCeilings(edges, areas, ceilings, parseEdgeSet(string(golden)))
	assert.Empty(t, problems, "import ceilings (CONTRIBUTING.md, gate 9; test/structure/testdata/%s):\n  %s",
		importCeilingsFile, strings.Join(problems, "\n  "))

	imports := importsOf(edges)
	for _, pkg := range slices.Sorted(maps.Keys(imports)) {
		if areas[pkg] == areaComposition {
			t.Logf("composition: %s imports %d", pkg, len(imports[pkg]))
		}
	}
}

// fanOut is n edges from pkg.
func fanOut(pkg string, n int) []string {
	edges := make([]string, 0, n)
	for i := range n {
		edges = append(edges, fmt.Sprintf("%s -> dep/%02d", pkg, i))
	}
	return edges
}

// TestImportCeilingsFire shows each failure on a fixture graph.
func TestImportCeilingsFire(t *testing.T) {
	areas := map[string]string{"cmd/app": areaComposition}
	cases := []struct {
		name     string
		edges    []string
		ceilings map[string]int
		want     []string
	}{
		{name: "fifteen is allowed", edges: fanOut("pkg/a", 15)},
		{
			name: "sixteen names the package and the added import", edges: fanOut("pkg/a", 16),
			want: []string{"pkg/a imports 16 first-party packages, adding dep/15; its ceiling is 15", "invert the dependency behind an interface"},
		},
		{name: "at its ceiling", edges: fanOut("pkg/a", 20), ceilings: map[string]int{"pkg/a": 20}},
		{
			name: "over its ceiling", edges: fanOut("pkg/a", 21), ceilings: map[string]int{"pkg/a": 20},
			want: []string{"its ceiling is 20"},
		},
		{
			name: "a removed import lowers the ceiling", edges: fanOut("pkg/a", 19), ceilings: map[string]int{"pkg/a": 20},
			want: []string{"lower its ceiling from 20"},
		},
		{
			name: "an entry goes at fifteen", edges: fanOut("pkg/a", 15), ceilings: map[string]int{"pkg/a": 16},
			want: []string{"remove its entry"},
		},
		{name: "a package that is gone", ceilings: map[string]int{"pkg/a": 16}, want: []string{"is gone; remove its entry"}},
		{name: "composition has no ceiling", edges: fanOut("cmd/app", 40)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorded := map[string]bool{}
			for _, edge := range tc.edges[:max(0, len(tc.edges)-1)] {
				recorded[edge] = true
			}
			problems := strings.Join(checkCeilings(tc.edges, areas, tc.ceilings, recorded), "\n")
			if len(tc.want) == 0 {
				assert.Empty(t, problems)
			}
			for _, want := range tc.want {
				assert.Contains(t, problems, want)
			}
		})
	}
	_, problems := parseCounts("pkg/a\tmany\npkg/b\t1\npkg/b\t2\npkg/c\n")
	assert.Len(t, problems, 3)
}
