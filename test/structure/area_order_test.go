// This file sets which product area may import which (#3203). depguard fixes
// the direction between layers; nothing fixed one between the areas, so nine
// pairs of areas import each other both ways. The areas have an order, an area
// imports only the ones before it, and the imports that already go against it
// are listed with the change that would remove each.
//
// The lists are compared with the tree here. That they only shrink is
// `make ratchet-check`, which compares them with the merge base.
//
// Run: go test -run TestAreaOrder ./test/structure/
package structure_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	areaMapFile        = "area_map.tsv"
	areaExceptionsFile = "area_exceptions.tsv"
	areaComposition    = "composition"
)

// areaOrder is the product areas, each of which may import the ones before it.
// CONTRIBUTING.md says what each holds.
var areaOrder = []string{
	"resources", "projects", "notifications", "assets", "webhooks",
	"scripts", "endpoints", "applications", "sites",
}

// unorderedAreas classify the packages outside the product areas. Their
// imports of the areas are not checked.
var unorderedAreas = []string{areaComposition, "platform", "connections", "tools", "shared"}

// areaEntry is one line of area_map.tsv. tree reports a path written with a
// trailing "/...", which covers everything below it.
type areaEntry struct {
	path, area, reason string
	tree               bool
}

func (e areaEntry) covers(pkg string) bool {
	return pkg == e.path || (e.tree && strings.HasPrefix(pkg, e.path+"/"))
}

func (e areaEntry) String() string {
	if e.tree {
		return e.path + "/..."
	}
	return e.path
}

// tableRows returns the tab-separated rows of a testdata table, its comments
// and blank lines left out. A comment is a # and a space, or a # alone: the
// suppression table has a row named #nosec.
func tableRows(raw string) [][]string {
	var rows [][]string
	for line := range strings.SplitSeq(raw, "\n") {
		if strings.TrimSpace(line) == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		rows = append(rows, strings.Split(line, "\t"))
	}
	return rows
}

func readTable(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // a table in this suite's testdata
	require.NoError(t, err)
	return string(raw)
}

// parseAreaMap reads area_map.tsv and reports each line that is not an entry:
// an unknown area, a path given twice, or a composition entry with no reason.
func parseAreaMap(raw string) (entries []areaEntry, problems []string) {
	known := slices.Concat(areaOrder, unorderedAreas)
	seen := map[string]bool{}
	for _, row := range tableRows(raw) {
		if len(row) < 2 || !slices.Contains(known, row[1]) {
			problems = append(problems, fmt.Sprintf("%q: want a path, a tab and one of %s", strings.Join(row, "\t"), strings.Join(known, ", ")))
			continue
		}
		e := areaEntry{area: row[1]}
		e.path, e.tree = strings.CutSuffix(row[0], "/...")
		if len(row) > 2 {
			e.reason = strings.TrimSpace(row[2])
		}
		if seen[e.path] {
			problems = append(problems, e.path+": listed twice")
		}
		seen[e.path] = true
		if e.area == areaComposition && e.reason == "" {
			problems = append(problems, e.String()+": a composition entry needs the reason it is one, in a third column")
		}
		entries = append(entries, e)
	}
	return entries, problems
}

// entryFor is the entry covering pkg with the longest path.
func entryFor(entries []areaEntry, pkg string) (areaEntry, bool) {
	var best areaEntry
	found := false
	for _, e := range entries {
		if e.covers(pkg) && (!found || len(e.path) > len(best.path)) {
			best, found = e, true
		}
	}
	return best, found
}

// classify gives each package its area, and reports the packages no entry
// covers and the entries that decide no package's area.
func classify(entries []areaEntry, pkgs []string) (areas map[string]string, unmapped, unused []string) {
	areas = map[string]string{}
	used := map[string]bool{}
	for _, pkg := range pkgs {
		e, ok := entryFor(entries, pkg)
		if !ok {
			unmapped = append(unmapped, pkg)
			continue
		}
		areas[pkg] = e.area
		used[e.String()] = true
	}
	for _, e := range entries {
		if !used[e.String()] {
			unused = append(unused, e.String())
		}
	}
	return areas, unmapped, unused
}

// againstOrder returns the edges the order refuses, each with the message a
// person reads: an area importing a later one, or an area importing composition.
func againstOrder(edges []string, areas map[string]string) map[string]string {
	refused := map[string]string{}
	for _, edge := range edges {
		from, to, _ := strings.Cut(edge, " -> ")
		a, b := areas[from], areas[to]
		rank, target := slices.Index(areaOrder, a), slices.Index(areaOrder, b)
		if rank < 0 || a == b {
			continue
		}
		switch {
		case b == areaComposition:
			refused[edge] = fmt.Sprintf("%s: %s (%s) imports %s, which is composition. Composition imports the areas, never the reverse: "+
				"define an interface in %s and implement it in the composition package.", edge, from, a, to, from)
		case target > rank:
			refused[edge] = fmt.Sprintf("%s: %s (%s) imports %s (%s), and %s comes before %s. Either define an interface in the %s area "+
				"and implement it in %s, or move the shared type down to %s or shared.", edge, from, a, to, b, a, b, a, b, a)
		}
	}
	return refused
}

// checkExceptions compares the refused edges with the listed ones: each edge
// the list lacks, with its message, and each entry that is malformed or whose
// import no longer goes against the order.
func checkExceptions(refused map[string]string, raw string) (violations, stale []string) {
	listed := map[string]bool{}
	for _, row := range tableRows(raw) {
		if len(row) != 3 || strings.TrimSpace(row[2]) == "" {
			stale = append(stale, fmt.Sprintf("%q: want the importer, the imported package and the change that would remove the import", strings.Join(row, "\t")))
			continue
		}
		edge := row[0] + " -> " + row[1]
		listed[edge] = true
		if _, ok := refused[edge]; !ok {
			stale = append(stale, edge+": no such import goes against the order any longer; remove the entry")
		}
	}
	for edge, message := range refused {
		if !listed[edge] {
			violations = append(violations, message)
		}
	}
	slices.Sort(violations)
	return violations, stale
}

// productTrees hold the packages the gates are about. The load also finds test
// helpers and whatever Go a developer keeps under the ignored build/.
var productTrees = []string{"cmd/", "internal/", "pkg/"}

// graphPackages is every package of the product trees, and the ones those only
// import (apps holds embedded files and is in none of the trees).
func graphPackages(t *testing.T, edges []string) []string {
	t.Helper()
	var pkgs []string
	for _, p := range firstPartyPackages(t) {
		rel := relPath(p.PkgPath)
		if slices.ContainsFunc(productTrees, func(tree string) bool { return strings.HasPrefix(rel, tree) }) {
			pkgs = append(pkgs, rel)
		}
	}
	for _, edge := range edges {
		_, to, _ := strings.Cut(edge, " -> ")
		pkgs = append(pkgs, to)
	}
	slices.Sort(pkgs)
	return slices.Compact(pkgs)
}

// treeAreas is the area of every package in the tree, read from area_map.tsv.
func treeAreas(t *testing.T, edges []string) (areas map[string]string, unmapped, unused []string) {
	t.Helper()
	entries, problems := parseAreaMap(readTable(t, areaMapFile))
	require.Empty(t, problems, "test/structure/testdata/%s:\n  %s", areaMapFile, strings.Join(problems, "\n  "))
	return classify(entries, graphPackages(t, edges))
}

// TestAreaOrder fails when a product area imports one that comes after it, or
// composition, and the import is not a listed exception; when a package has no
// area; and when the map or the list names something that is gone.
func TestAreaOrder(t *testing.T) {
	edges := firstPartyEdges(firstPartyPackages(t))
	areas, unmapped, unused := treeAreas(t, edges)
	assert.Empty(t, unmapped, "no entry of test/structure/testdata/%s covers these packages. Add each with the area of what it holds:\n  %s",
		areaMapFile, strings.Join(unmapped, "\n  "))
	assert.Empty(t, unused, "these entries of test/structure/testdata/%s decide no package's area; remove them:\n  %s",
		areaMapFile, strings.Join(unused, "\n  "))

	violations, stale := checkExceptions(againstOrder(edges, areas), readTable(t, areaExceptionsFile))
	assert.Empty(t, violations, "imports against the area order (CONTRIBUTING.md, gate 8). The exceptions list takes no new entry:\n  %s",
		strings.Join(violations, "\n  "))
	assert.Empty(t, stale, "test/structure/testdata/%s:\n  %s", areaExceptionsFile, strings.Join(stale, "\n  "))
}

const fixtureAreas = `# a comment
pkg/resource	resources
internal/script/...	scripts
internal/script/wire	composition	Assembles scripts.
internal/app/...	applications
internal/site/...	sites
internal/know	shared
`

// TestAreaOrderFires shows each refusal on a fixture map.
func TestAreaOrderFires(t *testing.T) {
	entries, problems := parseAreaMap(fixtureAreas)
	require.Empty(t, problems)
	pkgs := []string{"pkg/resource", "internal/script", "internal/script/lint", "internal/script/wire", "internal/app/svc", "internal/site/store", "internal/know"}
	areas, unmapped, unused := classify(entries, pkgs)
	require.Empty(t, unmapped)
	require.Empty(t, unused)
	assert.Equal(t, "scripts", areas["internal/script/lint"], "a tree entry covers what is below it")
	assert.Equal(t, areaComposition, areas["internal/script/wire"], "the longest path wins")

	refused := againstOrder([]string{
		"pkg/resource -> internal/site/store",
		"internal/script -> internal/script/wire",
		"internal/app/svc -> internal/script",
		"internal/script/wire -> internal/site/store",
		"internal/know -> internal/site/store",
		"internal/script -> internal/script/lint",
		"internal/script -> internal/know",
	}, areas)
	require.Len(t, refused, 2, "down the order, from composition, from shared, to shared and within an area all pass")

	violations, stale := checkExceptions(refused, "internal/script\tinternal/script/wire\tMove it.\n")
	assert.Empty(t, stale)
	require.Len(t, violations, 1)
	for _, want := range []string{
		"pkg/resource (resources) imports internal/site/store (sites)",
		"define an interface in the resources area and implement it in sites", "move the shared type down",
	} {
		assert.Contains(t, violations[0], want)
	}
	assert.Contains(t, refused["internal/script -> internal/script/wire"], "which is composition")
}

// TestAreaListsFire shows the failures of the two lists themselves.
func TestAreaListsFire(t *testing.T) {
	entries, _ := parseAreaMap(fixtureAreas)
	_, unmapped, unused := classify(entries, []string{"pkg/resource/new", "pkg/resource"})
	assert.Equal(t, []string{"pkg/resource/new"}, unmapped, "an entry without /... covers its package alone")
	assert.Contains(t, unused, "internal/site/...")

	_, problems := parseAreaMap("pkg/a\tcomposition\npkg/b\tbogus\npkg/c\tshared\npkg/c/...\tsites\n")
	require.Len(t, problems, 3)
	assert.Contains(t, problems[0], "needs the reason it is one")
	assert.Contains(t, problems[1], "want a path")
	assert.Contains(t, problems[2], "listed twice")

	_, stale := checkExceptions(map[string]string{"a -> b": "m"}, "a\tb\tMove it.\na\tgone\tMove it.\na\tb\n")
	require.Len(t, stale, 2)
	assert.Contains(t, stale[0], "a -> gone")
	assert.Contains(t, stale[1], "the change that would remove the import")
}
