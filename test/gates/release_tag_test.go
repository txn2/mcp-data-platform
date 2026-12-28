package gates

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/release-tag.py holds a release to the release-candidate rules
// (#2012): a final tag sits on the commit its last candidate was built from,
// and a release measures from the last FINAL release, never a candidate.

const (
	releaseTagScript = "scripts/release-tag.py"
	nightlyScript    = "scripts/e2e_nightly.py"
	// scheduledReportScript is what the nightly's report goes through (#2730).
	scheduledReportScript = "scripts/scheduled_report.py"
)

// releaseRepo lays out a repository with the real scripts and this history:
// v1.138.2 on the first commit, v1.139.0-rc1 on the second, v1.139.0-rc2 on
// the third, and a fourth commit nothing is tagged on.
func releaseRepo(t *testing.T) (root string, commits []string) {
	t.Helper()
	root = newGitRepo(t, releaseTagScript, map[string]string{"README.md": "one\n"})
	evidence, err := os.ReadFile(filepath.Join("..", "..", scriptRelPath))
	require(t, err)
	writeFile(t, root, scriptRelPath, string(evidence))
	nightly, err := os.ReadFile(filepath.Join("..", "..", nightlyScript))
	require(t, err)
	writeFile(t, root, nightlyScript, string(nightly))
	shared, err := os.ReadFile(filepath.Join("..", "..", scheduledReportScript))
	require(t, err)
	writeFile(t, root, scheduledReportScript, string(shared))
	commit := func(msg string) string {
		writeFile(t, root, "README.md", msg+"\n")
		runIn(t, root, "git", "add", "-A")
		runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit", "-q", "-m", msg)
		return gitOut(t, root, "rev-parse", "HEAD")
	}
	commits = append(commits, gitOut(t, root, "rev-parse", "HEAD"))
	runIn(t, root, "git", "tag", "v1.138.2")
	commits = append(commits, commit("two"))
	runIn(t, root, "git", "tag", "v1.139.0-rc1")
	commits = append(commits, commit("three"))
	runIn(t, root, "git", "tag", "v1.139.0-rc2")
	commits = append(commits, commit("four"))
	return root, commits
}

// fakeGH puts a gh on PATH that answers the nightly's run list with runs, a
// run's failed log with log, and the issue list with issues, and records every
// other call it is given in calls.txt under root. An issue list over every
// state is answered from issues-all.json and an issue read from issue-<n>.json
// when a test wrote them (scripts/scheduled_report.py, #2731). A run list with no --branch
// is answered from runs-all.json when a test wrote one, and a commit read
// through the API from trees/<sha>. The env it returns is what the script runs
// under.
func fakeGH(t *testing.T, root, runs, log, issues string) []string {
	t.Helper()
	writeFile(t, root, "fake/runs.json", runs)
	writeFile(t, root, "fake/log.txt", log)
	writeFile(t, root, "fake/issues.json", issues)
	writeFile(t, root, "fake/bin/gh", `#!/bin/sh
case "$1 $2" in
  "run list")
    case "$*" in
      *--branch*) cat "$FAKE/runs.json" ;;
      *) if [ -f "$FAKE/runs-all.json" ]; then cat "$FAKE/runs-all.json"; else cat "$FAKE/runs.json"; fi ;;
    esac ;;
  "api repos/{owner}/{repo}/git/commits/"*)
    sha="${2##*/}"
    if [ -f "$FAKE/trees/$sha" ]; then cat "$FAKE/trees/$sha"; else exit 1; fi ;;
  "run view") cat "$FAKE/log.txt" ;;
  "issue list")
    case "$*" in
      *"--state all"*) if [ -f "$FAKE/issues-all.json" ]; then cat "$FAKE/issues-all.json"; else echo '[]'; fi ;;
      *) cat "$FAKE/issues.json" ;;
    esac ;;
  "issue view") if [ -f "$FAKE/issue-$3.json" ]; then cat "$FAKE/issue-$3.json"; else echo '{}'; fi ;;
  "api graphql") cat "$FAKE/graphql.json" ;;
  *) printf '%s\n' "$*" >> "$FAKE/calls.txt" ;;
esac
`)
	require(t, os.Chmod(filepath.Join(root, "fake", "bin", "gh"), 0o700)) // #nosec G302 -- the fake must be executable
	fake := filepath.Join(root, "fake")
	return []string{"FAKE=" + fake, "PATH=" + filepath.Join(fake, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
}

const (
	nightlyPassed = `[{"databaseId": 11, "conclusion": "success", "url": "https://example.com/runs/11", "createdAt": "2026-10-08T07:00:00Z"}]`
	// ghCanceled is the conclusion as GitHub spells it.
	ghCanceled    = "cancelled" //nolint:misspell // GitHub's value, not prose
	nightlyFailed = `[{"databaseId": 12, "conclusion": "` + ghCanceled + `", "url": "https://example.com/runs/12", "createdAt": "2026-10-08T07:00:00Z"},
	                  {"databaseId": 13, "conclusion": "failure", "url": "https://example.com/runs/13", "createdAt": "2026-10-07T07:00:00Z"}]`
	failedLog = "e2e\tRun E2E tests\t2026-10-07T07:10:00Z --- FAIL: TestAdminAPI_BootstrapDB (8.39s)\n" +
		"e2e\tRun E2E tests\t2026-10-07T07:10:00Z     --- FAIL: TestAdminAPI_BootstrapDB/auth_key_create (0.00s)\n" +
		"e2e\tRun E2E tests\t2026-10-07T07:10:00Z --- FAIL: TestAdminAPI_BootstrapDB (8.39s)\n"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed git invocations in a temp repo
	cmd.Dir = dir
	out, err := cmd.Output()
	require(t, err)
	return strings.TrimSpace(string(out))
}

func TestReleaseTag_AFinalTagSitsOnItsLastCandidate(t *testing.T) {
	root, commits := releaseRepo(t)

	env := fakeGH(t, root, nightlyPassed, "", "[]")
	runIn(t, root, "git", "tag", "v1.139.0", commits[2])
	out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.139.0"}, env)
	if !ok {
		t.Fatalf("a final tag on its last candidate's commit was refused: %s", out)
	}

	runIn(t, root, "git", "tag", "-d", "v1.139.0")
	runIn(t, root, "git", "tag", "v1.139.0", commits[3])
	out, ok = runScript(t, root, []string{releaseTagScript, "check", "v1.139.0"}, env)
	if ok || !strings.Contains(out, "v1.139.0-rc2") {
		t.Fatalf("a final tag on a commit after its last candidate was accepted: %s", out)
	}
}

// A final tag with no candidate is a release cut straight from main and
// passes, plain or annotated: v1.140.0 was refused for having none, though no
// candidate had ever been cut.
func TestReleaseTag_AFinalTagWithNoCandidate(t *testing.T) {
	root, commits := releaseRepo(t)
	env := fakeGH(t, root, nightlyPassed, "", "[]")
	runIn(t, root, "git", "tag", "v1.140.0", commits[3])
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env); !ok {
		t.Fatalf("a final tag with no candidate was refused: %s", out)
	}
	// An annotated tag records a tagger; a CI runner has no git identity.
	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com",
		"tag", "-a", "v1.140.1", "-m", "release-without-rc: emergency fix", commits[3])
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.1"}, env); !ok {
		t.Fatalf("an annotated release with no candidate was refused: %s", out)
	}
}

func TestReleaseTag_CandidatesAndMalformedTags(t *testing.T) {
	root, _ := releaseRepo(t)
	// A candidate reads the open security issues (#2550); here there are none.
	env := fakeGH(t, root, nightlyPassed, "", "[]")
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.139.0-rc2"}, env); !ok {
		t.Fatalf("a candidate was refused: %s", out)
	}
	for _, tag := range []string{"v1.139", "release-1", "v1.139.0-rc0", "v1.139.0-beta1"} {
		if out, ok := runScript(t, root, []string{releaseTagScript, "check", tag}, nil); ok {
			t.Errorf("%s was accepted: %s", tag, out)
		}
	}
}

// TestReleaseTag_PreviousIsTheLastFinalRelease is what the changelog measures
// from: the final release before the tag, for a candidate and a final alike.
func TestReleaseTag_PreviousIsTheLastFinalRelease(t *testing.T) {
	root, commits := releaseRepo(t)
	runIn(t, root, "git", "tag", "v1.139.0", commits[2])
	for _, tag := range []string{"v1.139.0", "v1.139.0-rc2", "v1.139.0-rc1"} {
		out, ok := runScript(t, root, []string{releaseTagScript, "previous", tag}, nil)
		if !ok || strings.TrimSpace(out) != "v1.138.2" {
			t.Errorf("previous %s = %q, want v1.138.2", tag, out)
		}
	}
	if out, _ := runScript(t, root, []string{releaseTagScript, "previous", "v1.138.2"}, nil); strings.TrimSpace(out) != "" {
		t.Errorf("the first release has no previous one, got %q", out)
	}
	if _, ok := runScript(t, root, []string{releaseTagScript, "previous", "nope"}, nil); ok {
		t.Error("a malformed tag has a previous release")
	}
}

// TestReleaseTag_LastIsTheReleaseThisTreeComesAfter: an upgrade to a tree
// starts from the last final release it contains (#2715). On that release's
// own commit it is the one before, unless the tree has changes on top.
func TestReleaseTag_LastIsTheReleaseThisTreeComesAfter(t *testing.T) {
	root, _ := releaseRepo(t)
	wantLast := func(when, want string) {
		t.Helper()
		out, ok := runScript(t, root, []string{releaseTagScript, "last"}, nil)
		if !ok || strings.TrimSpace(out) != want {
			t.Errorf("%s, last = %q, want %s", when, out, want)
		}
	}
	require(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("released\n"), 0o600))
	runIn(t, root, "git", "add", "tracked.txt")
	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit", "-q", "-m", "tracked")
	wantLast("after the candidates", "v1.138.2")
	runIn(t, root, "git", "tag", "v1.139.0")
	wantLast("on the commit of v1.139.0", "v1.138.2")
	require(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed on top\n"), 0o600))
	wantLast("with changes on top of v1.139.0", "v1.139.0")
}

// TestReleaseTag_LastPublishedHasAnImage: the upgrade test starts from a
// release whose image can be pulled. The v1.200.0 tag had none after its build
// failed, and the test failed on every pull request.
func TestReleaseTag_LastPublishedHasAnImage(t *testing.T) {
	root, _ := releaseRepo(t)
	runIn(t, root, "git", "tag", "v1.139.0", "v1.139.0-rc2^{}")
	require(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("on top\n"), 0o600))
	runIn(t, root, "git", "add", "tracked.txt")
	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit", "-q", "-m", "tracked")
	bin := t.TempDir()
	docker := func(missing string) []string {
		script := "#!/bin/sh\ncase \"$3\" in *:v1.139.0) echo '" + missing + "' >&2; exit 1;; esac\n"
		require(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755)) // #nosec G306 -- a stand-in the test runs
		return []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	}
	args := []string{releaseTagScript, "last", "--published"}
	out, ok := runScript(t, root, args, docker("manifest unknown"))
	if !ok || !strings.HasSuffix(strings.TrimSpace(out), "v1.138.2") {
		t.Errorf("without an image of v1.139.0, last --published = %q, want v1.138.2", out)
	}
	if out, ok := runScript(t, root, args, docker("unauthorized")); ok {
		t.Errorf("a registry that refuses is read as an answer: %q", out)
	}
}

// TestUpgradeRunsBeforeEveryRelease: the release job waits on the upgrade
// from the last release (#2715).
func TestUpgradeRunsBeforeEveryRelease(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	require(t, err)
	raw, err := os.ReadFile(filepath.Join(repo, ".github", "workflows", "release.yml")) // #nosec G304 -- the repository's own workflow
	require(t, err)
	for _, want := range []string{"    needs: [upgrade]\n", "make surface-check", "make upgrade-test"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("release.yml lacks %q", want)
		}
	}
}

// TestReleaseBuildsTheTagItWasStartedFor: a final tag shares its commit with
// its last candidate, and GoReleaser built v1.200.0 as v1.200.0-rc4. Both jobs
// check out the tag of the run, and the rules and GoReleaser are given it.
func TestReleaseBuildsTheTagItWasStartedFor(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	require(t, err)
	raw, err := os.ReadFile(filepath.Join(repo, ".github", "workflows", "release.yml")) // #nosec G304 -- the repository's own workflow
	require(t, err)
	const tag = "${{ inputs.tag || github.ref_name }}\n"
	for want, times := range map[string]int{
		" ref: refs/tags/" + tag:          2,
		" TAG: " + tag:                    1,
		" GORELEASER_CURRENT_TAG: " + tag: 1,
	} {
		if got := strings.Count(string(raw), want); got != times {
			t.Errorf("release.yml has %q %d times, want %d", want, got, times)
		}
	}
}

// TestAcceptanceReleaseGate_MeasuresFromTheLastFinalRelease is #2012's gate
// acceptance: with v1.138.2, v1.139.0-rc1 and v1.139.0-rc2 in the history, the
// release gate measures from v1.138.2, so an acceptance file changed before the
// candidates is still checked.
func TestAcceptanceReleaseGate_MeasuresFromTheLastFinalRelease(t *testing.T) {
	root, _ := releaseRepo(t)
	require(t, os.MkdirAll(filepath.Join(root, "test", "acceptance"), 0o750))
	writeCriteria(t, root, "4242", "TestIssue4242_Criterion")
	runIn(t, root, "git", "add", "-A")
	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit", "-q", "-m", "acceptance")
	runIn(t, root, "git", "tag", "v1.139.0-rc3")

	out, ok := gate(t, root, "release")
	if ok || !strings.Contains(out, "4242") {
		t.Fatalf("the gate did not measure from v1.138.2 past the candidates: %s", out)
	}
}

// TestReleaseTag_ARedNightlyRefusesAFinalTag is #2036's first criterion: a
// final tag is refused while the most recent nightly on main that passed or
// failed (a canceled one says nothing) failed, naming the run and its failing
// tests; release-without-nightly in the annotation releases over it, and a
// candidate is not held to the rule.
func TestReleaseTag_ARedNightlyRefusesAFinalTag(t *testing.T) {
	root, commits := releaseRepo(t)
	env := fakeGH(t, root, nightlyFailed, failedLog, "[]")

	runIn(t, root, "git", "tag", "v1.140.0", commits[3])
	out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env)
	assertOutput(t, out, ok, expect{
		want:    []string{"https://example.com/runs/13", "TestAdminAPI_BootstrapDB, TestAdminAPI_BootstrapDB/auth_key_create.", "release-without-nightly"},
		mustNot: []string{"runs/12"},
	})

	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com",
		"tag", "-a", "v1.140.1", "-m", "release-without-nightly: the fix is in this release", commits[3])
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.1"}, env); !ok {
		t.Fatalf("release-without-nightly did not release over a red nightly: %s", out)
	}
	// The override is a line of its own with a reason, not a mention.
	runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com",
		"tag", "-a", "v1.140.2", "-m", "notes: no release-without-nightly: here\n\nrelease-without-nightly:", commits[3])
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.2"}, env); ok {
		t.Fatalf("an override with no reason released over a red nightly: %s", out)
	}

	runIn(t, root, "git", "tag", "v1.141.0-rc1", commits[3])
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.141.0-rc1"}, env); !ok {
		t.Fatalf("a candidate was refused over a red nightly: %s", out)
	}
}

// A nightly result that cannot be read refuses the tag rather than passing it:
// a gate that cannot see is not a gate that saw green.
func TestReleaseTag_AnUnreadableNightlyRefuses(t *testing.T) {
	root, commits := releaseRepo(t)
	env := fakeGH(t, root, "[]", "", "[]")
	runIn(t, root, "git", "tag", "v1.140.0", commits[3])
	out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env)
	assertOutput(t, out, ok, expect{want: []string{"no E2E Nightly on main has finished"}})

	require(t, os.Remove(filepath.Join(root, "fake", "runs.json")))
	out, ok = runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env)
	assertOutput(t, out, ok, expect{want: []string{"could not be read"}})
}

// TestNightlyReport_OneTrackingIssue is #2036's second criterion: a failed
// night opens the tracking issue naming its failing tests, a later failed night
// comments on the open one, and a passing night closes it.
func TestNightlyReport_OneTrackingIssue(t *testing.T) {
	root, _ := releaseRepo(t)
	writeFile(t, root, "test-output.txt", "=== RUN TestA\n--- FAIL: TestAdminAPI_BootstrapDB (8.39s)\nFAIL\n")
	report := func(env []string, conclusion string) string {
		t.Helper()
		env = append(env, "GITHUB_REPOSITORY=txn2/example", "GITHUB_RUN_ID=99", "GITHUB_SERVER_URL=https://github.com")
		out, ok := runScript(t, root, []string{nightlyScript, "report", conclusion, "test-output.txt"}, env)
		if !ok {
			t.Fatalf("report %s failed: %s", conclusion, out)
		}
		calls, _ := os.ReadFile(filepath.Join(root, "fake", "calls.txt")) // #nosec G304 -- under the test's temp root
		require(t, os.RemoveAll(filepath.Join(root, "fake", "calls.txt")))
		return string(calls)
	}

	calls := report(fakeGH(t, root, "[]", "", "[]"), "failure")
	for _, w := range []string{"issue create --title E2E Nightly is failing", "https://github.com/txn2/example/actions/runs/99", "`TestAdminAPI_BootstrapDB`"} {
		if !strings.Contains(calls, w) {
			t.Errorf("a first red night did not open the issue (%q):\n%s", w, calls)
		}
	}

	open := `[{"number": 7, "title": "E2E Nightly is failing"}, {"number": 8, "title": "E2E Nightly is failing again?"}]`
	calls = report(fakeGH(t, root, "[]", "", open), "failure")
	if !strings.HasPrefix(calls, "issue comment 7 ") || strings.Contains(calls, "issue create") {
		t.Errorf("a second red night did not comment on the open issue:\n%s", calls)
	}

	calls = report(fakeGH(t, root, "[]", "", open), "success")
	if !strings.Contains(calls, "issue comment 7 --body The E2E Nightly passed") || !strings.Contains(calls, "issue close 7") {
		t.Errorf("a green night did not close the issue:\n%s", calls)
	}
	if calls = report(fakeGH(t, root, "[]", "", "[]"), "success"); calls != "" {
		t.Errorf("a green night with no issue open wrote to GitHub:\n%s", calls)
	}
}

// redOnOlderCommit is a red nightly on sha, and pending is a run queued or
// running on another commit, as gh run list reports them.
func redOnOlderCommit(sha, pending string) string {
	runs := `{"databaseId": 13, "status": "completed", "conclusion": "failure", "url": "https://example.com/runs/13", "createdAt": "2026-10-07T07:00:00Z", "headSha": "` + sha + `"}`
	if pending != "" {
		runs = `{"databaseId": 14, "status": "in_progress", "conclusion": "", "url": "https://example.com/runs/14", "createdAt": "2026-10-08T09:00:00Z", "headSha": "` + pending + `"}, ` + runs
	}
	return "[" + runs + "]"
}

// TestReleaseTag_ARedNightlyOlderThanTheTag is #2310's second criterion: a
// final tag refused over a red nightly that ran on an older commit says so, and
// names the run on a newer commit that is queued or running, or that none is.
func TestReleaseTag_ARedNightlyOlderThanTheTag(t *testing.T) {
	root, commits := releaseRepo(t)
	runIn(t, root, "git", "tag", "v1.140.0", commits[3])
	tagCommit, redCommit := commits[3][:12], commits[2][:12]

	cases := []struct {
		name   string
		runs   string
		expect expect
	}{
		{
			name: "a run on a newer commit is running",
			runs: redOnOlderCommit(commits[2], commits[3]),
			expect: expect{want: []string{
				"https://example.com/runs/13", "It ran on " + redCommit + ", older than v1.140.0's commit " + tagCommit,
				"a nightly on " + tagCommit + " is running (https://example.com/runs/14)", "release-without-nightly",
			}},
		},
		{
			name: "no run on a newer commit is queued or running",
			runs: redOnOlderCommit(commits[2], ""),
			expect: expect{want: []string{
				"older than v1.140.0's commit " + tagCommit, "no nightly on a newer commit is queued or running",
				"gh workflow run e2e-nightly.yml --ref main",
			}},
		},
		{
			name:   "a red run on the tag's own commit is not older",
			runs:   redOnOlderCommit(commits[3], ""),
			expect: expect{want: []string{"Fix it and dispatch the nightly again"}, mustNot: []string{"older than"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := fakeGH(t, root, tc.runs, failedLog, "[]")
			out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env)
			assertOutput(t, out, ok, tc.expect)
		})
	}
}

// closingPRs is the GraphQL answer for the pull requests a commit was merged
// from: one pull request, merged or not, closing issues with these titles.
func closingPRs(merged bool, titles ...string) string {
	issues := make([]string, 0, len(titles))
	for i, title := range titles {
		issues = append(issues, fmt.Sprintf(`{"number": %d, "title": %q}`, 7+i, title))
	}
	return fmt.Sprintf(`{"data": {"repository": {"object": {"associatedPullRequests": {"nodes": [`+
		`{"number": 2309, "merged": %t, "closingIssuesReferences": {"nodes": [%s]}}]}}}}}`, merged, strings.Join(issues, ", "))
}

// TestNightlyRerunOnFix is #2310's first criterion: a push to main whose pull
// request closes the tracking issue dispatches the nightly on main, and any
// other push dispatches nothing.
func TestNightlyRerunOnFix(t *testing.T) {
	root, _ := releaseRepo(t)
	cases := []struct {
		name     string
		graphql  string
		dispatch bool
	}{
		{"a merge closing the tracking issue dispatches", closingPRs(true, "fix: something else", "E2E Nightly is failing"), true},
		{"a merge closing other issues does not", closingPRs(true, "fix: something else", "E2E Nightly is failing again?"), false},
		{"an unmerged pull request does not", closingPRs(false, "E2E Nightly is failing"), false},
		{"a commit pushed with no pull request does not", `{"data": {"repository": {"object": {"associatedPullRequests": {"nodes": []}}}}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := fakeGH(t, root, "[]", "", "[]")
			writeFile(t, root, "fake/graphql.json", tc.graphql)
			env = append(env, "GITHUB_REPOSITORY=txn2/example")
			out, ok := runScript(t, root, []string{nightlyScript, "rerun-on-fix", "9a20e05a953dc21ce32df7e94d04b97d679b09cf"}, env)
			if !ok {
				t.Fatalf("rerun-on-fix failed: %s", out)
			}
			calls, _ := os.ReadFile(filepath.Join(root, "fake", "calls.txt")) // #nosec G304 -- under the test's temp root
			require(t, os.RemoveAll(filepath.Join(root, "fake", "calls.txt")))
			if got := strings.Contains(string(calls), "workflow run e2e-nightly.yml --ref main"); got != tc.dispatch {
				t.Errorf("dispatched = %t, want %t; gh calls:\n%s\noutput: %s", got, tc.dispatch, calls, out)
			}
		})
	}
}

// TestNightlyRerunOnFixRunsOnEveryPushToMain pins the workflow that asks: every
// push to main, the pushed commit, and the token scope a dispatch needs.
func TestNightlyRerunOnFixRunsOnEveryPushToMain(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "e2e-nightly-on-fix.yml"))
	require(t, err)
	workflow := string(raw)
	for _, want := range []string{"push:\n    branches: [main]", "actions: write", `scripts/e2e_nightly.py rerun-on-fix "$GITHUB_SHA"`} {
		if !strings.Contains(workflow, want) {
			t.Errorf("e2e-nightly-on-fix.yml does not contain %q", want)
		}
	}
}

// nightlyRun is one completed nightly as gh run list reports it.
func nightlyRun(id int, conclusion, created, sha string) string {
	return fmt.Sprintf(`{"databaseId": %d, "status": "completed", "conclusion": %q, "url": "https://example.com/runs/%d", "createdAt": %q, "headSha": %q}`,
		id, conclusion, id, created, sha)
}

// TestReleaseTag_AGreenNightlyOnTheTaggedTree is #2487: a final tag whose
// commit has the tree a passing nightly ran on, on any branch, passes and names
// that run; a passing branch run on another tree is not counted; and a failed
// run on main that finished after the matching run still refuses.
func TestReleaseTag_AGreenNightlyOnTheTaggedTree(t *testing.T) {
	root, commits := releaseRepo(t)
	runIn(t, root, "git", "tag", "v1.140.0", commits[3])
	tree := gitOut(t, root, "rev-parse", commits[3]+"^{tree}")
	// The branch commit the pull request was tested on: the tagged commit's
	// tree under another parent, as a merge of an up-to-date branch makes.
	branchSHA := gitOut(t, root, "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit-tree", tree, "-p", commits[2], "-m", "fix on a branch")
	const absentSHA = "0123456789abcdef0123456789abcdef01234567"

	cases := []struct {
		name   string
		main   string
		all    string
		trees  map[string]string
		expect expect
	}{
		{
			name:   "a green branch run on the tagged tree after a red run on main",
			main:   "[" + nightlyRun(13, "failure", "2026-11-04T07:00:00Z", commits[2]) + "]",
			all:    "[" + nightlyRun(20, "success", "2026-11-04T18:00:00Z", branchSHA) + ", " + nightlyRun(13, "failure", "2026-11-04T07:00:00Z", commits[2]) + "]",
			expect: expect{pass: true, want: []string{"passed on v1.140.0's tree (https://example.com/runs/20", "commit " + branchSHA[:12]}},
		},
		{
			name:   "a green run on a commit this clone lacks, its tree read from GitHub",
			main:   "[" + nightlyRun(13, "failure", "2026-11-04T07:00:00Z", commits[2]) + "]",
			all:    "[" + nightlyRun(21, "success", "2026-11-04T18:00:00Z", absentSHA) + "]",
			trees:  map[string]string{absentSHA: tree},
			expect: expect{pass: true, want: []string{"https://example.com/runs/21"}},
		},
		{
			name:   "a green branch run on another tree is not counted",
			main:   "[" + nightlyRun(13, "failure", "2026-11-04T07:00:00Z", commits[2]) + "]",
			all:    "[" + nightlyRun(22, "success", "2026-11-04T18:00:00Z", commits[1]) + ", " + nightlyRun(13, "failure", "2026-11-04T07:00:00Z", commits[2]) + "]",
			expect: expect{want: []string{"the most recent E2E Nightly on main failure (https://example.com/runs/13"}, mustNot: []string{"runs/22"}},
		},
		{
			name:   "a red run on main newer than the matching green run refuses",
			main:   "[" + nightlyRun(14, "failure", "2026-11-05T07:00:00Z", commits[1]) + "]",
			all:    "[" + nightlyRun(14, "failure", "2026-11-05T07:00:00Z", commits[1]) + ", " + nightlyRun(20, "success", "2026-11-04T18:00:00Z", branchSHA) + "]",
			expect: expect{want: []string{"https://example.com/runs/14"}, mustNot: []string{"passed on v1.140.0's tree"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := fakeGH(t, root, tc.main, failedLog, "[]")
			writeFile(t, root, "fake/runs-all.json", tc.all)
			for sha, tr := range tc.trees {
				writeFile(t, root, "fake/trees/"+sha, tr+"\n")
			}
			out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.140.0"}, env)
			assertOutput(t, out, ok, tc.expect)
		})
	}
}

// An open issue carrying the security label holds every tag, a candidate
// and a final one alike, and the refusal names it (#2550). Once it is
// closed the tag passes.
func TestReleaseTag_AnOpenSecurityIssueHoldsEveryTag(t *testing.T) {
	root, commits := releaseRepo(t)
	open := `[{"number": 4242, "title": "A secret reaches the audit row", "url": "https://example.com/issues/4242"}]`
	env := fakeGH(t, root, nightlyPassed, "", open)
	runIn(t, root, "git", "tag", "v1.139.0", commits[2])
	runIn(t, root, "git", "tag", "v1.140.0-rc1", commits[3])
	for _, tag := range []string{"v1.139.0", "v1.140.0-rc1"} {
		out, ok := runScript(t, root, []string{releaseTagScript, "check", tag}, env)
		if ok || !strings.Contains(out, "#4242") || !strings.Contains(out, "security") {
			t.Errorf("%s was not held by an open security issue: %s", tag, out)
		}
	}

	env = fakeGH(t, root, nightlyPassed, "", "[]")
	if out, ok := runScript(t, root, []string{releaseTagScript, "check", "v1.139.0"}, env); !ok {
		t.Errorf("with no open security issue the tag was refused: %s", out)
	}
}
