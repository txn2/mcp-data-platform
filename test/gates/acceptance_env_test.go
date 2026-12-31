package gates

// scripts/acceptance-env.py reads test/acceptance/environments.txt, the
// criteria that need a stack `make dev` does not make (#2219). The whole suite
// leaves those criteria out, and the E2E Nightly runs each environment in a
// job of its own, so an environment the nightly does not run, or a pattern
// that names no criterion, is a criterion that runs nowhere: the failure #2219
// was filed for.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	envScript   = "scripts/acceptance-env.py"
	envManifest = "test/acceptance/environments.txt"
)

// envRun runs the environment script in root and returns its stdout, stderr
// and whether it passed.
func envRun(t *testing.T, root string, args ...string) (stdout, stderr string, ok bool) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "python3", //nolint:gosec // a fixed script under a root this test chose
		append([]string{filepath.Join(root, envScript)}, args...)...)
	cmd.Dir = root
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	return out.String(), errOut.String(), err == nil
}

// envRepo lays out a tree holding the real script and the given manifest.
func envRepo(t *testing.T, manifest string) string {
	t.Helper()
	root := t.TempDir()
	require(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o750))
	require(t, os.MkdirAll(filepath.Join(root, "test", "acceptance"), 0o750))
	script, err := os.ReadFile(filepath.Join("..", "..", envScript))
	require(t, err)
	// #nosec G703 -- root is t.TempDir() and the joins are constant paths.
	require(t, os.WriteFile(filepath.Join(root, envScript), script, 0o600))
	// #nosec G703 -- root is t.TempDir() and the joins are constant paths.
	require(t, os.WriteFile(filepath.Join(root, envManifest), []byte(manifest), 0o600))
	return root
}

// TestEveryEnvironmentNamesACriterion: a pattern that matches no criterion
// leaves out nothing and runs nothing, so a renamed criterion would drop out
// of its environment and fail the plain stack's run instead.
func TestEveryEnvironmentNamesACriterion(t *testing.T) {
	repo := filepath.Join("..", "..")
	manifest, err := os.ReadFile(filepath.Join(repo, envManifest)) // #nosec G304 -- the repository's own manifest
	require(t, err)
	files, err := filepath.Glob(filepath.Join(repo, "test", "acceptance", "*_test.go"))
	require(t, err)
	var criteria []string
	decl := regexp.MustCompile(`(?m)^func (TestIssue\w+)\(`)
	for _, f := range files {
		body, err := os.ReadFile(f) // #nosec G304 -- a glob of the repository's own test files
		require(t, err)
		for _, m := range decl.FindAllSubmatch(body, -1) {
			criteria = append(criteria, string(m[1]))
		}
	}
	for line := range strings.SplitSeq(string(manifest), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		pattern := regexp.MustCompile(fields[1])
		if !slices.ContainsFunc(criteria, pattern.MatchString) {
			t.Errorf("environment %s: %s matches no criterion in test/acceptance", fields[0], fields[1])
		}
	}
}

// TestAcceptanceEnvFlags: the whole suite skips every environment's criteria
// and says where each runs; an environment runs only its own; an unknown one
// is refused, naming the known ones; and a manifest line that is not an
// environment is refused rather than read as one.
func TestAcceptanceEnvFlags(t *testing.T) {
	root := envRepo(t, "# comment\n\nalpha  ^TestIssue1_  A=1 B=2  +svc\nbeta  ^TestIssue2_X$  manual\n")

	out, stderr, ok := envRun(t, root, "flags")
	if !ok || strings.TrimSpace(out) != "-skip '^TestIssue1_|^TestIssue2_X$'" {
		t.Errorf("flags for the plain stack = %q (ok %v)", out, ok)
	}
	for _, want := range []string{"ACCEPTANCE_ENV=alpha; the E2E Nightly runs them", "ACCEPTANCE_ENV=beta; they run by hand"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the plain stack's run does not say %q: %s", want, stderr)
		}
	}
	if out, _, _ := envRun(t, root, "flags", "dev"); strings.TrimSpace(out) != "-skip '^TestIssue1_|^TestIssue2_X$'" {
		t.Errorf("flags dev = %q", out)
	}
	if out, _, _ := envRun(t, root, "flags", "alpha"); strings.TrimSpace(out) != "-run '^TestIssue1_'" {
		t.Errorf("flags alpha = %q", out)
	}
	if out, _, _ := envRun(t, root, "vars", "alpha"); strings.Fields(out)[0] != "A=1" || strings.Fields(out)[1] != "B=2" {
		t.Errorf("vars alpha = %q", out)
	}
	if out, _, _ := envRun(t, root, "services", "alpha"); strings.TrimSpace(out) != "svc" {
		t.Errorf("services alpha = %q", out)
	}
	if out, _, _ := envRun(t, root, "vars", "dev"); strings.TrimSpace(out) != "" {
		t.Errorf("the plain stack has variables: %q", out)
	}
	if out, _, _ := envRun(t, root, "nightly"); strings.Fields(out)[0] != "dev" || strings.Contains(out, "beta") {
		t.Errorf("nightly = %q; want dev and alpha, never the manual beta", out)
	}
	if _, stderr, ok := envRun(t, root, "flags", "gamma"); ok || !strings.Contains(stderr, "dev, alpha, beta") {
		t.Errorf("an unknown environment = ok %v %q", ok, stderr)
	}

	for name, manifest := range map[string]string{
		"a bare token": "alpha ^TestIssue1_ stray\n",
		"no pattern":   "alpha\n",
		"named twice":  "alpha ^A\nalpha ^B\n",
		"reserved":     "dev ^A\n",
	} {
		if _, stderr, ok := envRun(t, envRepo(t, manifest), "flags"); ok {
			t.Errorf("%s was read as an environment: %s", name, stderr)
		}
	}
	empty := envRepo(t, "# nothing\n")
	if out, _, ok := envRun(t, empty, "flags"); !ok || strings.TrimSpace(out) != "" {
		t.Errorf("a manifest with no environment skips %q", out)
	}
}
