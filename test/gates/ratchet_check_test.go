package gates

// scripts/ratchet-check.py fails when a table under test/structure/testdata
// that may only shrink grew since the merge base (#3202, #3203): the structure
// tests hold each table equal to the tree, so editing the table with the
// change would otherwise admit the growth.

import "testing"

const (
	ratchetScript       = "scripts/ratchet-check.py"
	ratchetTables       = "test/structure/testdata/"
	ratchetCeilings     = ratchetTables + "import_ceilings.tsv"
	ratchetExceptions   = ratchetTables + "area_exceptions.tsv"
	ratchetSuppressions = ratchetTables + "suppression_counts.tsv"
	ratchetUI           = "ui/eslint-suppressions.json"
	ratchetPages        = "ui/e2e/screenshots/page-exceptions.json"
	ratchetImports      = ratchetTables + "allowed_internal_imports.txt"
)

func TestRatchetCheck(t *testing.T) {
	t.Parallel()
	const ok, fail = "OK ratchet-check", "FAIL ratchet-check"
	base := map[string]string{
		ratchetCeilings:     "# a comment\npkg/big\t20\n",
		ratchetExceptions:   "pkg/a\tpkg/b\tMove the type down.\n",
		ratchetSuppressions: "#nosec\t4\nerrcheck\t2\nrevive\t1\n",
		ratchetImports:      "pkg/big -> pkg/a\n",
		ratchetUI:           `{"src/a.tsx": {"local/no-one-off-control": {"count": 3}, "complexity": {"count": 1}}}`,
		ratchetPages:        `{"user-home": ["table", "smallText"]}`,
	}
	cases := []struct {
		name  string
		base  map[string]string
		files map[string]string
		env   []string
		expect
	}{
		{name: "nothing changed", pass: true, want: []string{ok}},
		{
			name: "a raised ceiling names the added import, the import list regenerated with it",
			files: map[string]string{
				ratchetCeilings: "pkg/big\t21\n",
				ratchetImports:  "pkg/big -> pkg/a\npkg/big -> pkg/new\npkg/bigger -> pkg/other\n",
			},
			want:    []string{fail, "pkg/big: 21 imports; it rose from 20. The branch adds: pkg/new.", "invert the dependency behind an interface"},
			mustNot: []string{"pkg/other", ok},
		},
		{
			name:  "a package listed for the first time",
			files: map[string]string{ratchetCeilings: "pkg/big\t20\npkg/next\t16\n"},
			want:  []string{"pkg/next: 16 imports; it was not listed, so its ceiling is 15"}, mustNot: []string{"pkg/big:"},
		},
		{
			name:  "a page allowed one thing more, and a page listed for the first time",
			files: map[string]string{ratchetPages: `{"user-home": ["table", "smallText", "smallTarget"], "user-new": ["axe:label"]}`},
			want:  []string{fail, ratchetPages + " only shrinks", "user-home: smallTarget.", "user-new: axe:label."}, mustNot: []string{ok, "user-home: table"},
		},
		{
			name:  "a page allowed less",
			files: map[string]string{ratchetPages: `{"user-home": ["table"]}`},
			pass:  true, want: []string{ok, "1 pages are still allowed 1 things"},
		},
		{
			name:  "every table lower",
			files: map[string]string{ratchetCeilings: "pkg/big\t19\n", ratchetExceptions: "# none\n", ratchetSuppressions: "#nosec\t4\nerrcheck\t1\n"},
			pass:  true, want: []string{ok},
		},
		{
			name:  "an added exception",
			files: map[string]string{ratchetExceptions: "pkg/a\tpkg/b\tAnother reason.\npkg/a\tpkg/c\tLater.\n"},
			want:  []string{"pkg/a -> pkg/c was added"}, mustNot: []string{"pkg/a -> pkg/b"},
		},
		{
			name:  "one more suppression, though another linter lost one",
			files: map[string]string{ratchetSuppressions: "#nosec\t5\nerrcheck\t3\nnilerr\t1\n"},
			want: []string{
				"errcheck: 3 suppressions, 2 at the merge base", "#nosec: 5 suppressions, 4 at", "nilerr: 1 suppressions, 0 at",
			},
		},
		{
			name:  "one more control drawn by hand in the portal",
			files: map[string]string{ratchetUI: `{"src/a.tsx": {"local/no-one-off-control": {"count": 2}}, "src/b.tsx": {"local/no-one-off-control": {"count": 2}}}`},
			want:  []string{fail, "local/no-one-off-control: 4 findings, 3 at the merge base (src/b.tsx)"}, mustNot: []string{"complexity"},
		},
		{
			name:  "fewer controls drawn by hand, in a file that moved, and a rule listed for the first time",
			files: map[string]string{ratchetUI: `{"src/b.tsx": {"local/no-one-off-control": {"count": 2}, "local/new-rule": {"count": 9}}}`},
			pass:  true, want: []string{ok, "2 controls and formats made in place are left in the portal"},
		},
		{
			name:  "a table the merge base does not have is its first version",
			base:  map[string]string{ratchetSuppressions: "errcheck\t2\n"},
			files: map[string]string{ratchetCeilings: "pkg/big\t20\n"},
			pass:  true, want: []string{ok},
		},
		{
			name: "no base branch",
			env:  []string{"BASE_BRANCH=no-such-branch"},
			want: []string{"FAIL ratchet-check: cannot resolve base branch 'no-such-branch'"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tree := base
			if tc.base != nil {
				tree = tc.base
			}
			root := newGitRepo(t, ratchetScript, tree)
			for rel, body := range tc.files {
				writeFile(t, root, rel, body)
			}
			out, passed := runScript(t, root, []string{ratchetScript}, tc.env)
			assertOutput(t, out, passed, tc.expect)
		})
	}
}
