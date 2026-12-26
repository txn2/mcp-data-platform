package gates

// scripts/patch-coverage.sh holds the lines a change touches to 80%
// coverage. A line that differs only by its nolint directive is not one of
// them (#3202): its code is what it was, tested or not.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	patchCoverageScript = "scripts/patch-coverage.sh"
	coverageMerge       = "scripts/coverage-merge.py"
)

// patchCoverage runs the gate in root.
func patchCoverage(t *testing.T, root string) (string, bool) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, patchCoverageScript)) //nolint:gosec // a fixed script under a temp root this test wrote
	cmd.Dir = root
	cmd.Env = scriptEnviron()
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func TestPatchCoverageCountsChangedCode(t *testing.T) {
	t.Parallel()
	const file = "pkg/a/a.go"
	src := strings.Join([]string{
		"package a", "", "func f() error {",
		"\tif err := g(); err != nil {",
		"\t\treturn err //nolint:wrapcheck // the store says what failed",
		"\t}",
		"\treturn h(\"http://one\") // the address",
		"}", "",
	}, "\n")
	// Line 5 is uncovered, and so is line 7.
	profile := "mode: set\nexample.com/m/pkg/a/a.go:4.30,6.3 1 0\nexample.com/m/pkg/a/a.go:7.2,7.22 1 0\n"
	directive := " //nolint:wrapcheck // the store says what failed"
	cases := []struct {
		name     string
		from, to string
		expect
	}{
		{name: "a removed directive", from: directive, pass: true, want: []string{"SKIP: No Go source file changes"}},
		{name: "a reworded directive", from: directive, to: " //nolint:wrapcheck,nilerr // why", pass: true, want: []string{"SKIP: No Go source file changes"}},
		{name: "code changed beside the directive", from: "return err" + directive, to: "return wrap(err)", want: []string{"uncovered lines: 5", "FAIL: Patch coverage 0.0%"}},
		{name: "code changed after a // in a string", from: "http://one", to: "http://two", want: []string{"uncovered lines: 7"}},
		{name: "a line added beside a removed directive", from: directive + "\n", to: "\n\t\tpanic(err)\n", want: []string{"uncovered lines: 5 6"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, patchCoverageScript, map[string]string{file: src, "go.mod": "module example.com/m\n", coverageMerge: readRepoFile(t, coverageMerge)})
			writeFile(t, root, file, strings.Replace(src, tc.from, tc.to, 1))
			writeFile(t, root, "coverage.out", profile)
			out, ok := patchCoverage(t, root)
			assertOutput(t, out, ok, tc.expect)
		})
	}
}

// A changed line is covered when the unit tests or the RealDB tests run it. A
// profile that is not there, or is older than the file, covers nothing.
func TestPatchCoverageReadsBothProfiles(t *testing.T) {
	t.Parallel()
	const (
		file   = "pkg/a/a.go"
		unit   = "mode: atomic\nexample.com/m/pkg/a/a.go:3.10,5.2 1 0\n"
		other  = "mode: atomic\nexample.com/m/pkg/a/a.go:3.10,5.2 1 4\n"
		failed = "FAIL: Patch coverage 0.0%"
	)
	cases := []struct {
		name   string
		realdb string
		older  bool
		expect
	}{
		{name: "only a RealDB test runs it", realdb: other, pass: true, want: []string{"= 100.0%"}, mustNot: []string{"coverage-realdb.out"}},
		{name: "neither runs it", realdb: unit, want: []string{"uncovered lines: 4", failed}},
		{name: "no package had a RealDB test to run", realdb: "mode: atomic\n", want: []string{failed}, mustNot: []string{"coverage-realdb.out"}},
		{name: "no second profile", want: []string{"coverage: no coverage-realdb.out: only the unit tests count", failed}},
		{name: "the file changed since", realdb: other, older: true, want: []string{"1 file(s) changed after coverage-realdb.out was written", "pkg/a/a.go", failed}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, patchCoverageScript, map[string]string{
				file: "package a\n\nfunc f() int {\n\treturn 1\n}\n", "go.mod": "module example.com/m\n", coverageMerge: readRepoFile(t, coverageMerge),
			})
			writeFile(t, root, file, "package a\n\nfunc f() int {\n\treturn 2\n}\n")
			writeFile(t, root, "coverage.out", unit)
			if tc.realdb != "" {
				writeFile(t, root, "coverage-realdb.out", tc.realdb)
			}
			if tc.older {
				hourAgo := time.Now().Add(-time.Hour)
				require(t, os.Chtimes(filepath.Join(root, "coverage-realdb.out"), hourAgo, hourAgo))
			}
			out, ok := patchCoverage(t, root)
			assertOutput(t, out, ok, tc.expect)
		})
	}
}

// The total is of both suites with each block counted once: two of the three
// statements here run, one in each suite and one of them in both.
func TestCoverageTotalCountsABlockOnce(t *testing.T) {
	t.Parallel()
	root := newGitRepo(t, coverageMerge, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n",
		"a.go":   "package m\n\nfunc a() int {\n\treturn 1\n}\n\nfunc b() int {\n\treturn 1\n}\n\nfunc c() int {\n\treturn 1\n}\n",
	})
	const a, b, c = "example.com/m/a.go:3.14,5.2 1 ", "example.com/m/a.go:7.14,9.2 1 ", "example.com/m/a.go:11.14,13.2 1 "
	writeFile(t, root, "coverage.out", "mode: atomic\n"+a+"2\n"+b+"0\n"+c+"0\n")
	writeFile(t, root, "coverage-realdb.out", "mode: atomic\n"+a+"3\n"+b+"1\n"+c+"0\n")
	merged, ok := runScript(t, root, []string{coverageMerge, "coverage.out", "coverage-realdb.out"}, nil)
	if want := "mode: atomic\n" + c + "0\n" + a + "5\n" + b + "1\n"; !ok || merged != want {
		t.Fatalf("merged:\n%s\nwant:\n%s", merged, want)
	}
	writeFile(t, root, "coverage-merged.out", merged)
	cmd := exec.CommandContext(t.Context(), "go", "tool", "cover", "-func=coverage-merged.out")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "66.7%") {
		t.Errorf("total: %v\n%s", err, out)
	}
}
