package gates

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// scripts/mutation-diff.py mutates the lines a change touches in pkg/ and
// internal/ (#2732): a survivor fails in a security-critical package and is
// printed elsewhere.

const (
	mutationDiffScript    = "scripts/mutation-diff.py"
	mutationSecurityList  = "scripts/mutation-security-packages.txt"
	mutationFakeGremlinsS = `#!/bin/sh
# Records how it was run, then writes the report the test left for the package.
out=""; diff=""; prev=""
for a in "$@"; do
  [ "$prev" = "-o" ] && out="$a"
  [ "$prev" = "--diff" ] && diff="$a"
  prev="$a"
done
pkg=$(basename "$PWD")
printf '%s diff=%s relative=%s\n' "$pkg" "$diff" "$GIT_CONFIG_VALUE_0" >> "$FAKE/gremlins-calls.txt"
printf '%s\n' "$*" > "$FAKE/args-$pkg.txt"
printf '%s\n' "$GOFLAGS" > "$FAKE/goflags-$pkg.txt"
find . -name '*_test.go' | sort > "$FAKE/tests-$pkg.txt"
git diff --merge-base "$diff" > "$FAKE/diff-$pkg.txt"
(cd "$(git rev-parse --show-toplevel)" && find . -type f) > "$FAKE/files.txt"
if [ -f "$FAKE/report-$pkg.json" ]; then cp "$FAKE/report-$pkg.json" "$out"; else echo '{"files": []}' > "$out"; fi
`
)

// mutationRepo is a repository with the script, a security list naming
// internal/sig, and two packages committed on main.
func mutationRepo(t *testing.T) (root string, env []string) {
	t.Helper()
	root = newGitRepo(t, mutationDiffScript, map[string]string{
		mutationSecurityList:           "# security\ninternal/sig   # signatures\n",
		"internal/sig/sig.go":          "package sig\n\nfunc Ok(a, b int) bool { return a == b }\n",
		"internal/other/other.go":      "package other\n\nfunc Big(a int) bool { return a > 10 }\n",
		"internal/other/other_test.go": "package other\n",
	})
	writeFile(t, root, "fake/bin/gremlins", mutationFakeGremlinsS)
	require(t, os.Chmod(filepath.Join(root, "fake", "bin", "gremlins"), 0o700)) // #nosec G302 -- the fake must be executable
	fake := filepath.Join(root, "fake")
	env = []string{"FAKE=" + fake, "PATH=" + filepath.Join(fake, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
	return root, env
}

func lived(file string, line int, kind string) string {
	return `{"files": [{"file_name": "` + file + `", "mutations": [` +
		`{"type": "` + kind + `", "status": "LIVED", "line": ` + strconv.Itoa(line) + `, "column": 9},` +
		`{"type": "ARITHMETIC_BASE", "status": "KILLED", "line": 2, "column": 1}]}]}`
}

func TestMutationDiff_NoProductionGoChangedSkips(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/other/other_test.go", "package other\n\n// a test changed\n")
	writeFile(t, root, "README.md", "changed\n")
	out, ok := runScript(t, root, []string{mutationDiffScript}, env)
	if !ok || !strings.Contains(out, "no production Go under pkg/ or internal/ changed") {
		t.Fatalf("want a pass that says it skipped; ok=%t:\n%s", ok, out)
	}
	if _, err := os.Stat(filepath.Join(root, "fake", "gremlins-calls.txt")); err == nil {
		t.Error("gremlins ran with no production Go changed")
	}
}

func TestMutationDiff_ASurvivorOutsideTheSecurityListIsPrinted(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/other/other.go", "package other\n\nfunc Big(a int) bool { return a >= 10 }\n")
	writeFile(t, root, "fake/report-other.json", lived("other.go", 3, "CONDITIONALS_BOUNDARY"))
	out, ok := runScript(t, root, []string{mutationDiffScript}, env)
	if !ok {
		t.Fatalf("a survivor outside the security list failed the step:\n%s", out)
	}
	if !strings.Contains(out, "LIVED CONDITIONALS_BOUNDARY at internal/other/other.go:3:9") {
		t.Errorf("the survivor was not printed with its file, line and mutation:\n%s", out)
	}
	if !strings.Contains(out, "mutants on changed lines: 1 killed, 1 lived\n") {
		t.Errorf("how the mutants ended was not printed:\n%s", out)
	}
}

func TestMutationDiff_ASurvivorInASecurityPackageFails(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/sig/sig.go", "package sig\n\nfunc Ok(a, b int) bool { return a == b && a != 0 }\n")
	writeFile(t, root, "fake/report-sig.json", lived("sig.go", 3, "CONDITIONALS_NEGATION"))
	out, ok := runScript(t, root, []string{mutationDiffScript}, env)
	if ok {
		t.Fatalf("a survivor in a security-critical package passed:\n%s", out)
	}
	for _, w := range []string{"FAIL mutation-diff", "LIVED CONDITIONALS_NEGATION at internal/sig/sig.go:3:9"} {
		if !strings.Contains(out, w) {
			t.Errorf("the failure lacks %q:\n%s", w, out)
		}
	}
}

func TestMutationDiff_RunsEachChangedPackageAgainstTheBaseWithRelativePaths(t *testing.T) {
	root, env := mutationRepo(t)
	base := gitOut(t, root, "rev-parse", "HEAD")
	writeFile(t, root, "internal/sig/sig.go", "package sig\n\nfunc Ok(a, b int) bool { return a != b }\n")
	writeFile(t, root, "internal/added/added.go", "package added\n")
	out, ok := runScript(t, root, []string{mutationDiffScript}, append(env, "DELTA_BASE="+base))
	if !ok {
		t.Fatalf("killed or absent mutants failed the step:\n%s", out)
	}
	calls, err := os.ReadFile(filepath.Join(root, "fake", "gremlins-calls.txt")) // #nosec G304 -- under the test's temp root
	require(t, err)
	got := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(calls)))
	for sc.Scan() {
		got[sc.Text()] = true
	}
	for _, w := range []string{"sig diff=" + base + " relative=true", "added diff=" + base + " relative=true"} {
		if !got[w] {
			t.Errorf("gremlins was not run as %q; calls:\n%s", w, calls)
		}
	}
	if len(got) != 2 {
		t.Errorf("want two packages run (the unchanged one left alone); calls:\n%s", calls)
	}
}

// The copies share their build results, but for a package whose tests look for
// files beside their own source.
func TestMutationDiff_BuildsWithoutTheDirectory(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/sig/sig.go", "package sig\n\nfunc Ok(a, b int) bool { return a != b }\n")
	writeFile(t, root, "internal/docs/docs.go", "package docs\n")
	writeFile(t, root, "internal/docs/docs_test.go", "package docs\n\nimport \"runtime\"\n\nvar _, here, _, _ = runtime.Caller(0)\n")
	if out, ok := runScript(t, root, []string{mutationDiffScript}, append(env, "GOFLAGS=-p=2")); !ok {
		t.Fatalf("the step failed:\n%s", out)
	}
	for pkg, want := range map[string]string{"sig": "-p=2 -vet=off -count=1 -trimpath\n", "docs": "-p=2 -vet=off -count=1\n"} {
		got, err := os.ReadFile(filepath.Join(root, "fake", "goflags-"+pkg+".txt")) // #nosec G304 -- under the test's temp root
		require(t, err)
		if string(got) != want {
			t.Errorf("GOFLAGS of %s = %q; want %q", pkg, got, want)
		}
	}
}

// A package is run without the tests of the packages below it, which are there
// again for the packages after it.
func TestMutationDiff_RunsAPackageWithoutTheTestsBelowIt(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/other/other.go", "package other\n\nfunc Big(a int) bool { return a >= 10 }\n// more\n")
	writeFile(t, root, "internal/other/below/below.go", "package below\n")
	writeFile(t, root, "internal/other/below/below_test.go", "package below\n")
	if out, ok := runScript(t, root, []string{mutationDiffScript}, env); !ok {
		t.Fatalf("the step failed:\n%s", out)
	}
	if got := mutationCalls(t, root); !slices.Equal(got, []string{"other", "below"}) {
		t.Fatalf("ran %q; want the package above first, so that this shows the tests put back", got)
	}
	for pkg, want := range map[string]string{"other": "./other_test.go\n", "below": "./below_test.go\n"} {
		got, err := os.ReadFile(filepath.Join(root, "fake", "tests-"+pkg+".txt")) // #nosec G304 -- under the test's temp root
		require(t, err)
		if string(got) != want {
			t.Errorf("%s saw the tests %q; want %q", pkg, got, want)
		}
	}
}

// mutationCalls are the packages the fake ran on, in order.
func mutationCalls(t *testing.T, root string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "fake", "gremlins-calls.txt")) // #nosec G304 -- under the test's temp root
	require(t, err)
	var out []string
	for line := range strings.Lines(string(raw)) {
		name, _, _ := strings.Cut(line, " ")
		out = append(out, name)
	}
	return out
}

func readFake(t *testing.T, root, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "fake", name)) // #nosec G304 -- under the test's temp root
	require(t, err)
	return string(raw)
}

// gremlins copies everything under the module's root for each worker, and reads
// one range from each hunk of the diff.
func TestMutationDiff_GivesGremlinsASlimCopyAndEachChangeItsOwnHunk(t *testing.T) {
	root, env := mutationRepo(t)
	writeFile(t, root, "internal/other/other.go", "package other\n\n// Big is so.\nfunc Big(a int) bool { return a > 10 }\n\nfunc Small(a int) bool { return a < 3 }\n")
	writeFile(t, root, "bench/results/run.json", "{}\n")
	writeFile(t, root, "docs/page.md", "kept\n")
	if out, ok := runScript(t, root, []string{mutationDiffScript}, env); !ok {
		t.Fatal(out)
	}
	files := readFake(t, root, "files.txt")
	if strings.Contains(files, "bench/results") || strings.Contains(files, "./.git/") {
		t.Errorf("the copy has what no test reads:\n%s", files)
	}
	for _, want := range []string{"./docs/page.md", "./internal/other/other_test.go", "./.git"} {
		if !strings.Contains(files, want+"\n") {
			t.Errorf("the copy lacks %s:\n%s", want, files)
		}
	}
	diff := readFake(t, root, "diff-other.txt")
	if !strings.Contains(diff, "+++ b/other.go") || strings.Count(diff, "\n@@ ") != 2 {
		t.Errorf("want two hunks of other.go:\n%s", diff)
	}
	if args := readFake(t, root, "args-other.txt"); !strings.Contains(args, "--exclude-files / ") {
		t.Errorf("the packages below are mutated twice: %s", args)
	}
}

// A change too large for one job is split, and the parts together check what
// one run does.
func TestMutationDiff_ThePartsAreTheWhole(t *testing.T) {
	root, env := mutationRepo(t)
	plan := func() (parts []string) {
		t.Helper()
		out, ok := runScript(t, root, []string{mutationDiffScript, "--plan"}, env)
		if !ok || json.Unmarshal([]byte(out), &parts) != nil {
			t.Fatalf("plan: ok=%t %s", ok, out)
		}
		return parts
	}
	if got := plan(); !slices.Equal(got, []string{"1/1"}) {
		t.Errorf("with nothing changed the plan is %q; want one part", got)
	}
	writeFile(t, root, "internal/sig/sig.go", "package sig\n\nfunc Ok(a, b int) bool { return a != b }\n")
	if got := plan(); !slices.Equal(got, []string{"1/1"}) {
		t.Errorf("a small change is planned as %q; want one part", got)
	}

	want := []string{"sig"}
	for i := range 9 {
		name := "big" + strconv.Itoa(i)
		want = append(want, name)
		writeFile(t, root, "internal/"+name+"/a.go", "package "+name+"\n"+strings.Repeat("// line\n", 3000))
	}
	parts := plan()
	if len(parts) < 2 {
		t.Fatalf("a change of 27000 lines is planned as %q", parts)
	}
	writeFile(t, root, "fake/report-sig.json", lived("sig.go", 3, "CONDITIONALS_NEGATION"))
	failed := 0
	for i, part := range parts {
		require(t, os.RemoveAll(filepath.Join(root, "fake", "gremlins-calls.txt")))
		out, ok := runScript(t, root, []string{mutationDiffScript, "--part", part}, env)
		if !ok {
			failed++
			if first := mutationCalls(t, root)[0]; first != "sig" {
				t.Errorf("part %s began with %s; want the security package first", part, first)
			}
		}
		if part != strconv.Itoa(i+1)+"/"+strconv.Itoa(len(parts)) {
			t.Errorf("part %d is named %q", i+1, part)
		}
		for _, pkg := range mutationCalls(t, root) {
			at := slices.Index(want, pkg)
			if at < 0 {
				t.Fatalf("part %s ran %s, which another part ran too, or nobody asked for:\n%s", part, pkg, out)
			}
			want = slices.Delete(want, at, at+1)
		}
	}
	if len(want) != 0 {
		t.Errorf("no part ran %q", want)
	}
	if failed != 1 {
		t.Errorf("%d parts failed for one survivor; want the one with the security package", failed)
	}
	for _, part := range []string{"0/2", "3/2", "2", "x/y"} {
		if out, ok := runScript(t, root, []string{mutationDiffScript, "--part", part}, env); ok || !strings.Contains(out, "is not N/OF") {
			t.Errorf("part %q was taken: %s", part, out)
		}
	}
}

// The check that a pull request shows is the sum of the parts: a part that
// failed, was canceled or never started does not let it pass.
func TestMutationWorkflow_TheResultNeedsEveryPart(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	for _, want := range []string{
		"name: Mutation (changed lines)\n    needs: [mutation-plan, mutation-part]\n    if: ${{ always() && github.event_name == 'pull_request' }}",
		`[ "$PLAN" = success ] && [ "$PARTS" = success ]`,
		"part: ${{ fromJSON(needs.mutation-plan.outputs.parts) }}",
		`run: make mutate-diff MUTATE_PART="$MUTATE_PART"`,
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml does not contain %q", want)
		}
	}
}

// TestMutationSecurityPackagesExist fails when the security list names a
// directory the repository does not have: a renamed package would otherwise
// leave its mutants unchecked without a word.
func TestMutationSecurityPackagesExist(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", mutationSecurityList))
	require(t, err)
	n := 0
	for line := range strings.SplitSeq(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		n++
		if st, err := os.Stat(filepath.Join("..", "..", line)); err != nil || !st.IsDir() {
			t.Errorf("%s names %s, which is not a directory", mutationSecurityList, line)
		}
	}
	if n == 0 {
		t.Fatalf("%s names no package", mutationSecurityList)
	}
}
