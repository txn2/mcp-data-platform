package gates

// scripts/patch-coverage.sh holds the lines a change touches to 80%
// coverage. A line that differs only by its nolint directive is not one of
// them (#3202): its code is what it was, tested or not.

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const patchCoverageScript = "scripts/patch-coverage.sh"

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
			root := newGitRepo(t, patchCoverageScript, map[string]string{file: src, "go.mod": "module example.com/m\n"})
			writeFile(t, root, file, strings.Replace(src, tc.from, tc.to, 1))
			writeFile(t, root, "coverage.out", profile)
			cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(root, patchCoverageScript)) //nolint:gosec // a fixed script under a temp root this test wrote
			cmd.Dir = root
			cmd.Env = scriptEnviron()
			out, err := cmd.CombinedOutput()
			assertOutput(t, string(out), err == nil, tc.expect)
		})
	}
}
