package gates

// scripts/acceptance-plan.py chooses what one run of the E2E Nightly runs, and
// says whether everything has passed (#3726). A criterion it leaves out runs
// nowhere, and one it counts as passed without a run is a hole in every
// release, so its choices are held here on trees made for each case and on the
// repository itself.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	planScript  = "scripts/acceptance-plan.py"
	deltaScript = "scripts/ci-delta.py"
)

type planGroup struct {
	Group       string   `json:"group"`
	Environment string   `json:"environment"`
	Criteria    []string `json:"criteria"`
	Count       int      `json:"count"`
	Viewer      bool     `json:"viewer"`
}

type acceptancePlan struct {
	Mode    string            `json:"mode"`
	Reason  string            `json:"reason"`
	Groups  []planGroup       `json:"groups"`
	Carried map[string]string `json:"carried"`
	Suites  map[string]string `json:"suites"`
}

// chosen is every criterion the plan runs, sorted, with repeats kept.
func (p acceptancePlan) chosen() []string {
	var out []string
	for _, g := range p.Groups {
		out = append(out, g.Criteria...)
	}
	slices.Sort(out)
	return out
}

type ledgerFile struct {
	Head   string            `json:"head"`
	Main   string            `json:"main"`
	Tree   string            `json:"tree"`
	Passed map[string]string `json:"passed"`
	Suites map[string]string `json:"suites"`
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- a file this test wrote or asked for
	require(t, err)
	require(t, json.Unmarshal(data, into))
}

// planCriteria are the tickets of planRepo: two on the plain stack, one in an
// environment and one that runs by hand.
var planCriteria = map[string]string{
	"issue_1_test.go":        "func TestIssue1_A(t *testing.T) {}\nfunc TestIssue1_B(t *testing.T) {}\n",
	"issue_2_test.go":        "func TestIssue2_A(t *testing.T) { run(\"e2e/pictures/tile.spec.ts\") }\n",
	"issue_9_test.go":        "func TestIssue9_A(t *testing.T) {}\n",
	"issue_8_test.go":        "func TestIssue8_A(t *testing.T) {}\n",
	"issue_1_helper_test.go": "func helper() {}\n",
}

// planRepo is a git repository holding the planner and planCriteria, on main
// with one commit.
func planRepo(t *testing.T) string {
	t.Helper()
	root := envRepo(t, "alpha  ^TestIssue9_  A=1\nbyhand  ^TestIssue8_  manual\n")
	for _, script := range []string{planScript, deltaScript, "scripts/schedule-lane.py"} {
		data, err := os.ReadFile(filepath.Join("..", "..", script)) // #nosec G304 -- the repository's own scripts
		require(t, err)
		writeFile(t, root, script, string(data))
	}
	for name, body := range planCriteria {
		writeFile(t, root, filepath.Join("test", "acceptance", name), body)
	}
	writeFile(t, root, "test/acceptance/time-sensitive.txt", "TestIssue2_A deadline polls\n")
	deltaGit(t, root, "init", "-q", "-b", "main")
	commitAll(t, root, "first")
	return root
}

func runPlanner(t *testing.T, root string, env []string, args ...string) (string, bool) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "python3", append([]string{filepath.Join(root, planScript)}, args...)...) // #nosec G204 -- a fixed script under a root this test made
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GITHUB_OUTPUT=", "GITHUB_EVENT_NAME=", "GITHUB_ACTIONS=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// TestTheFirstRunRunsEveryCriterionOnce holds the plan of a first run on this
// repository to its files: every criterion that is not run by hand is in
// exactly one group, in the environment environments.txt gives it, the plain
// stack's groups are about the same length, and the browser suite the binary
// serves runs with one of them.
func TestTheFirstRunRunsEveryCriterionOnce(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	require(t, err)
	out := filepath.Join(t.TempDir(), "plan.json")
	said, ok := runPlanner(t, repo, []string{"GITHUB_EVENT_NAME=schedule"}, "plan", "--out", out)
	if !ok {
		t.Fatalf("plan failed:\n%s", said)
	}
	var plan acceptancePlan
	readJSON(t, out, &plan)
	if plan.Mode != "full" {
		t.Fatalf("a scheduled run is %q: %s", plan.Mode, plan.Reason)
	}
	seen := map[string]int{}
	viewers := 0
	for _, g := range plan.Groups {
		if g.Count != 1 {
			t.Errorf("group %s runs each criterion %d times", g.Group, g.Count)
		}
		if g.Viewer {
			viewers++
			if g.Environment != "dev" {
				t.Errorf("the browser suite runs on %s", g.Environment)
			}
		}
		for _, c := range g.Criteria {
			seen[c]++
		}
	}
	if viewers != 1 {
		t.Errorf("the browser suite runs %d times", viewers)
	}
	envOf, manual := environmentPatterns(t, repo)
	decl := regexp.MustCompile(`(?m)^func (TestIssue\d+_\w+)\(`)
	files, err := filepath.Glob(filepath.Join(repo, "test", "acceptance", "*_test.go"))
	require(t, err)
	declared := 0
	for _, f := range files {
		body, err := os.ReadFile(f) // #nosec G304 -- a glob of the repository's own test files
		require(t, err)
		for _, m := range decl.FindAllSubmatch(body, -1) {
			name, want := string(m[1]), 1
			if manual.MatchString(name) {
				want = 0
			}
			declared++
			if seen[name] != want {
				t.Errorf("%s runs %d times, want %d", name, seen[name], want)
			}
			delete(seen, name)
		}
	}
	if declared < 3000 {
		t.Errorf("read %d criteria; the glob missed the suite", declared)
	}
	if len(seen) > 0 {
		t.Errorf("the plan names criteria no file declares: %v", slices.Sorted(maps.Keys(seen)))
	}
	for _, g := range plan.Groups {
		for _, c := range g.Criteria {
			if want := cmpEnv(envOf, c); g.Environment != want {
				t.Errorf("%s runs on %s, want %s", c, g.Environment, want)
			}
		}
	}
	holdEvenGroups(t, repo, plan)
}

func cmpEnv(envOf map[string]*regexp.Regexp, criterion string) string {
	for name, pattern := range envOf {
		if pattern.MatchString(criterion) {
			return name
		}
	}
	return "dev"
}

// environmentPatterns reads environments.txt: the pattern of each environment
// the nightly runs, and one matching every criterion run by hand.
func environmentPatterns(t *testing.T, repo string) (map[string]*regexp.Regexp, *regexp.Regexp) {
	t.Helper()
	envs, manual := map[string]*regexp.Regexp{}, []string{}
	for line := range strings.SplitSeq(readRepoFile(t, envManifest), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if slices.Contains(fields[2:], "manual") {
			manual = append(manual, fields[1])
			continue
		}
		envs[fields[0]] = regexp.MustCompile(fields[1])
	}
	if len(envs) == 0 || len(manual) == 0 {
		t.Fatalf("%s: read %d environments and %d run by hand", repo, len(envs), len(manual))
	}
	return envs, regexp.MustCompile(strings.Join(manual, "|"))
}

// holdEvenGroups fails when the longest group of the plain stack is measured
// at over a tenth more than the shortest: split by ticket number they ran from
// 10 to 42 minutes, and the run is as long as its longest.
func holdEvenGroups(t *testing.T, repo string, plan acceptancePlan) {
	t.Helper()
	seconds := map[string]float64{}
	data, err := os.ReadFile(filepath.Join(repo, "test", "acceptance", "durations.tsv")) // #nosec G304 -- the repository's own file
	require(t, err)
	for line := range strings.SplitSeq(string(data), "\n") {
		if name, value, ok := strings.Cut(line, "\t"); ok && !strings.HasPrefix(line, "#") {
			var s float64
			_, err := fmt.Sscan(value, &s)
			require(t, err)
			seconds[name] = s
		}
	}
	var totals []float64
	for _, g := range plan.Groups {
		if g.Environment != "dev" {
			continue
		}
		total := 0.0
		for _, c := range g.Criteria {
			total += max(seconds[c], 1)
		}
		totals = append(totals, total)
	}
	if low, high := slices.Min(totals), slices.Max(totals); high > low*1.1 {
		t.Errorf("the plain stack's groups run from %.0f to %.0f seconds", low, high)
	}
}

// followUp runs follow_up_plan of the planner in root over a ledger, a push's
// paths and the Affects lines of its commits.
func followUp(t *testing.T, root string, ledger ledgerFile, paths, affects []string) (plan acceptancePlan, said string, ok bool) {
	t.Helper()
	args, err := json.Marshal(map[string]any{"ledger": ledger, "paths": paths, "affects": affects})
	require(t, err)
	program := `import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("p", "scripts/acceptance-plan.py")
p = importlib.util.module_from_spec(spec); sys.modules["p"] = p; spec.loader.exec_module(p)
a = json.loads(sys.argv[1])
print(json.dumps(p.follow_up_plan(a["ledger"], a["paths"], a["affects"] or [])))`
	cmd := exec.CommandContext(t.Context(), "python3", "-c", program, string(args)) // #nosec G204 -- a fixed program over a tree this test made
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		return plan, string(out), false
	}
	require(t, json.Unmarshal([]byte(lastLine(string(out))), &plan))
	return plan, string(out), true
}

const firstRun = "https://example.com/runs/1"

// allPassedBut is the ledger of a run on which everything passed except the
// named criteria.
func allPassedBut(failed ...string) ledgerFile {
	passed := map[string]string{}
	for _, name := range []string{"TestIssue1_A", "TestIssue1_B", "TestIssue2_A", "TestIssue9_A"} {
		if !slices.Contains(failed, name) {
			passed[name] = firstRun
		}
	}
	return ledgerFile{Passed: passed, Suites: map[string]string{"e2e": firstRun, "upgrade": firstRun, "viewer": firstRun}}
}

// TestAPushAfterAFailedRunRunsWhatIsLeft: what a push runs again is what had
// not passed, what it changed and what it names, and nothing else.
func TestAPushAfterAFailedRunRunsWhatIsLeft(t *testing.T) {
	root := planRepo(t)
	all := []string{"TestIssue1_A", "TestIssue1_B", "TestIssue2_A", "TestIssue9_A"}
	cases := []struct {
		name    string
		failed  []string
		paths   []string
		affects []string
		want    []string
		mode    string
		suites  []string
	}{
		{"only the failed one", []string{"TestIssue1_B"}, []string{"internal/project/pages_test.go"}, nil, []string{"TestIssue1_B"}, "follow-up", nil},
		{"a changed criteria file", nil, []string{"test/acceptance/issue_1_test.go"}, nil, []string{"TestIssue1_A", "TestIssue1_B"}, "follow-up", nil},
		{"a file beside a criteria file", nil, []string{"test/acceptance/issue_1_helper_test.go"}, nil, []string{"TestIssue1_A", "TestIssue1_B"}, "follow-up", nil},
		{"a browser spec a criterion names", nil, []string{"ui/e2e/pictures/tile.spec.ts"}, nil, []string{"TestIssue2_A"}, "follow-up", []string{"viewer"}},
		{"docs", nil, []string{"docs/server/tools.md", "README.md"}, nil, nil, "follow-up", nil},
		{"the log of local recordings", nil, []string{"scripts/acceptance-runs.tsv"}, nil, nil, "follow-up", nil},
		{"the plan itself", nil, []string{"scripts/acceptance-plan.py"}, nil, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"a suite's own test", nil, []string{"test/e2e/search_test.go"}, nil, nil, "follow-up", []string{"e2e"}},
		{"product code that names a ticket", nil, []string{"internal/project/pages.go"}, []string{"#9"}, []string{"TestIssue9_A"}, "follow-up", []string{"e2e", "upgrade", "viewer"}},
		{"product code that affects nothing", nil, []string{"ui/src/app.tsx"}, []string{"none, only a label"}, nil, "follow-up", []string{"e2e", "upgrade", "viewer"}},
		{"a migration", nil, []string{"pkg/database/migrate/migrations/000400_x.up.sql"}, []string{"none, new table"}, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"sign-in", nil, []string{"pkg/oauth/server.go"}, []string{"#1"}, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"permissions", nil, []string{"internal/portal/access/access.go"}, []string{"#1"}, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"a persona", nil, []string{"pkg/persona/filter.go"}, []string{"#1"}, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"encryption", nil, []string{"pkg/platform/fieldcrypt/keys.go"}, []string{"#1"}, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"the stack", nil, []string{"dev/start.sh"}, nil, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"the suite's helpers", nil, []string{"test/acceptance/acceptance_test.go"}, nil, all, "full", []string{"e2e", "upgrade", "viewer"}},
		{"a unit test of sign-in", nil, []string{"pkg/oauth/server_test.go"}, nil, nil, "follow-up", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, said, ok := followUp(t, root, allPassedBut(tc.failed...), tc.paths, tc.affects)
			if !ok {
				t.Fatalf("no plan:\n%s", said)
			}
			if plan.Mode != tc.mode || !slices.Equal(plan.chosen(), tc.want) {
				t.Errorf("%s run of %v, want a %s run of %v (%s)", plan.Mode, plan.chosen(), tc.mode, tc.want, plan.Reason)
			}
			var suites []string
			for _, s := range slices.Sorted(maps.Keys(plan.Suites)) {
				if plan.Suites[s] == "" {
					suites = append(suites, s)
				}
			}
			if !slices.Equal(suites, tc.suites) {
				t.Errorf("runs the suites %v, want %v", suites, tc.suites)
			}
			for _, name := range all {
				if _, carried := plan.Carried[name]; carried == slices.Contains(plan.chosen(), name) {
					t.Errorf("%s: carried %v and run %v", name, carried, !carried)
				}
			}
		})
	}
}

// TestAPushOfProductCodeSaysWhatItAffects: a push that changes product code is
// refused until a commit of it says which older tickets it can affect, and
// what it says is read strictly.
func TestAPushOfProductCodeSaysWhatItAffects(t *testing.T) {
	root := planRepo(t)
	for _, tc := range []struct {
		name    string
		affects []string
		want    string
	}{
		{"nothing said", nil, "Affects: #2705"},
		{"none without a reason", []string{"none"}, "gives its reason"},
		{"prose", []string{"the comments"}, "neither a list of tickets"},
		{"a ticket without criteria", []string{"#1, #77"}, "without criteria: [77]"},
	} {
		if _, said, ok := followUp(t, root, allPassedBut(), []string{"internal/project/pages.go"}, tc.affects); ok || !strings.Contains(said, tc.want) {
			t.Errorf("%s: accepted %v, said %q; want a refusal naming %q", tc.name, ok, lastLine(said), tc.want)
		}
	}
}

// ghWithLedger puts a gh on PATH that lists one finished run of the pull
// request, on sha, and serves its ledger.
func ghWithLedger(t *testing.T, sha string, ledger ledgerFile) []string {
	t.Helper()
	dir := t.TempDir()
	body, err := json.Marshal(ledger)
	require(t, err)
	writeFile(t, dir, "ledger.json", string(body))
	writeFile(t, dir, "runs.json", `{"workflow_runs":[{"id":1,"head_sha":"`+sha+`"}]}`)
	writeFile(t, dir, "bin/gh", `#!/bin/sh
case "$1 $2" in
  "api "*) cat "$FAKE/runs.json" ;;
  "run download") for last; do :; done; cp "$FAKE/ledger.json" "$last/ledger.json" ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
`)
	require(t, os.Chmod(filepath.Join(dir, "bin", "gh"), 0o700)) // #nosec G302 -- the fake must be executable
	return []string{"FAKE=" + dir, "PATH=" + filepath.Join(dir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
}

// TestAPushIsPlannedFromTheLedgerOfTheRunBeforeIt goes through the workflow's
// own command, on the merge commit GitHub checks out: the ledger of the run
// before is read, the push's paths and its commits' Affects lines with it, and
// a main that has moved since runs everything.
func TestAPushIsPlannedFromTheLedgerOfTheRunBeforeIt(t *testing.T) {
	root := planRepo(t)
	main := deltaGit(t, root, "rev-parse", "HEAD")
	deltaGit(t, root, "checkout", "-q", "-b", "feat/x")
	writeFile(t, root, "internal/project/pages.go", "package project\n")
	commitAll(t, root, "feature")
	head := deltaGit(t, root, "rev-parse", "HEAD")
	ledger := allPassedBut("TestIssue2_A")
	ledger.Head, ledger.Main = head, main
	ledger.Tree = deltaGit(t, root, "rev-parse", "HEAD^{tree}")

	writeFile(t, root, "internal/project/pages.go", "package project\n\n// fixed\n")
	commitAll(t, root, "fix\n\nAffects: #9")
	pushed := deltaGit(t, root, "rev-parse", "HEAD")
	plan := func(onto string) acceptancePlan {
		t.Helper()
		deltaGit(t, root, "checkout", "-q", "--detach", onto)
		deltaGit(t, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "merge", "-q", "--no-ff", "-m", "merge", pushed)
		out := filepath.Join(t.TempDir(), "plan.json")
		said, ok := runPlanner(t, root, append(ghWithLedger(t, head, ledger),
			"GITHUB_EVENT_NAME=pull_request", "EVENT_ACTION=synchronize", "GITHUB_REPOSITORY=txn2/example",
			"PR_HEAD_REF=feat/x", "PR_HEAD_SHA="+pushed), "plan", "--out", out)
		if !ok {
			t.Fatalf("plan failed:\n%s", said)
		}
		var got acceptancePlan
		readJSON(t, out, &got)
		return got
	}
	if got := plan(main); got.Mode != "follow-up" || !slices.Equal(got.chosen(), []string{"TestIssue2_A", "TestIssue9_A"}) {
		t.Errorf("%s run of %v (%s)", got.Mode, got.chosen(), got.Reason)
	}

	deltaGit(t, root, "checkout", "-q", "main")
	writeFile(t, root, "internal/search/rank.go", "package search\n")
	commitAll(t, root, "another change")
	if got := plan("main"); got.Mode != "full" || !strings.Contains(got.Reason, "main has moved") {
		t.Errorf("after main moved: a %s run (%s)", got.Mode, got.Reason)
	}
}

// TestAPullRequestPassesWhenEveryCriterionHas: the last job counts what
// earlier runs passed, and a criterion that failed, was cut off or never ran is
// not one that passed.
func TestAPullRequestPassesWhenEveryCriterionHas(t *testing.T) {
	root := planRepo(t)
	event := func(action, name string, second int) string {
		return fmt.Sprintf(`{"Time":"2026-12-30T10:00:%02dZ","Action":%q,"Test":%q}`, second, action, name)
	}
	cases := []struct {
		name       string
		stream     []string
		viewer     bool
		acceptance string
		upgrade    string
		want       string
	}{
		{"all passed", []string{event("run", "TestIssue1_B", 0), event("pass", "TestIssue1_B", 4)}, true, "success", "success", ""},
		{"it failed", []string{event("run", "TestIssue1_B", 0), event("fail", "TestIssue1_B", 4)}, true, "failure", "success", "TestIssue1_B"},
		{"it was cut off", []string{event("run", "TestIssue1_B", 0)}, true, "failure", "success", "TestIssue1_B"},
		{"it never ran", nil, true, "success", "success", "TestIssue1_B"},
		{"the browser suite failed", []string{event("run", "TestIssue1_B", 0), event("pass", "TestIssue1_B", 4)}, false, "failure", "success", "the viewer suite"},
		{"the upgrade failed", []string{event("run", "TestIssue1_B", 0), event("pass", "TestIssue1_B", 4)}, true, "success", "failure", "the upgrade suite"},
		{"a job failed for another reason", []string{event("run", "TestIssue1_B", 0), event("pass", "TestIssue1_B", 4)}, true, "failure", "success", "a job of the run failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			plan := acceptancePlan{
				Mode: "follow-up", Carried: allPassedBut("TestIssue1_B").Passed, Suites: map[string]string{"e2e": firstRun},
				Groups: []planGroup{{Group: "dev-1", Environment: "dev", Criteria: []string{"TestIssue1_B"}, Count: 1, Viewer: true}},
			}
			body, err := json.Marshal(plan)
			require(t, err)
			writeFile(t, dir, "plan.json", string(body))
			writeFile(t, dir, "stream.jsonl", strings.Join(tc.stream, "\n"))
			if tc.viewer {
				writeFile(t, dir, "viewer.txt", "passed\n")
			}
			at := func(name string) string { return filepath.Join(dir, name) }
			writeFile(t, dir, "run/results-dev-1/x", "")
			if said, ok := runPlanner(t, root, nil, "results", "--stream", at("stream.jsonl"), "--viewer", at("viewer.txt"),
				"--out", at("run/results-dev-1/acceptance-results.json")); !ok {
				t.Fatalf("results failed:\n%s", said)
			}
			said, ok := runPlanner(t, root, []string{"E2E=skipped", "UPGRADE=" + tc.upgrade, "ACCEPTANCE=" + tc.acceptance, "GITHUB_SERVER_URL=https://example.com"},
				"ledger", "--plan", at("plan.json"), "--results", at("run"), "--out", at("ledger.json"))
			if ok != (tc.want == "") || !strings.Contains(said, tc.want) {
				t.Errorf("passed %v, want %v naming %q:\n%s", ok, tc.want == "", tc.want, said)
			}
			var kept ledgerFile
			readJSON(t, at("ledger.json"), &kept)
			if _, has := kept.Passed["TestIssue1_B"]; has == (tc.want == "TestIssue1_B") {
				t.Errorf("the ledger holds the criterion: %v", has)
			}
			if kept.Passed["TestIssue1_A"] != firstRun || kept.Tree == "" {
				t.Errorf("the ledger dropped what an earlier run passed, or the tree: %+v", kept)
			}
		})
	}
}

// TestCriteriaThatRunAtOnceShareTheirTime: the times of a group add up to how
// long it ran. Each of the ten criteria of one ticket that ran side by side
// for six minutes counted as six, and one ticket filled a group.
func TestCriteriaThatRunAtOnceShareTheirTime(t *testing.T) {
	root := planRepo(t)
	stream := `{"Time":"2026-12-30T10:00:00Z","Action":"run","Test":"TestIssue1_A"}
{"Time":"2026-12-30T10:00:00Z","Action":"pause","Test":"TestIssue1_A"}
{"Time":"2026-12-30T10:00:00Z","Action":"run","Test":"TestIssue2_A"}
{"Time":"2026-12-30T10:00:10Z","Action":"pass","Test":"TestIssue2_A","Elapsed":10}
{"Time":"2026-12-30T10:00:10Z","Action":"run","Test":"TestIssue1_B"}
{"Time":"2026-12-30T10:00:10Z","Action":"cont","Test":"TestIssue1_A"}
{"Time":"2026-12-30T10:01:10Z","Action":"pass","Test":"TestIssue1_B","Elapsed":60}
{"Time":"2026-12-30T10:01:40Z","Action":"pass","Test":"TestIssue1_A","Elapsed":90}
`
	writeFile(t, root, "runs/dev-1/build/acceptance.jsonl", stream)
	if said, ok := runPlanner(t, root, nil, "durations", "--runs", filepath.Join(root, "runs")); !ok {
		t.Fatalf("durations failed:\n%s", said)
	}
	data, err := os.ReadFile(filepath.Join(root, "test", "acceptance", "durations.tsv")) // #nosec G304 -- written by the script under this test's tree
	require(t, err)
	if want := "TestIssue1_A\t60\nTestIssue1_B\t30\nTestIssue2_A\t10\n"; !strings.HasSuffix(string(data), want) {
		t.Errorf("durations.tsv:\n%s\nwant it to end in\n%s", data, want)
	}
}

// TestTheRepeatIsAScheduleOfItsOwn: a pull request repeats nothing, and the
// scheduled repeat runs the time-sensitive and lately changed criteria several
// times each, reporting under its own name.
func TestTheRepeatIsAScheduleOfItsOwn(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-05T10:00:00Z")
	root := planRepo(t)
	plan := func() acceptancePlan {
		t.Helper()
		out := filepath.Join(t.TempDir(), "plan.json")
		if said, ok := runPlanner(t, root, nil, "repeat-plan", "--out", out); !ok {
			t.Fatalf("repeat-plan failed:\n%s", said)
		}
		var got acceptancePlan
		readJSON(t, out, &got)
		return got
	}
	if got := plan(); !slices.Equal(got.chosen(), []string{"TestIssue2_A"}) || got.Groups[0].Count < 3 || got.Groups[0].Viewer {
		t.Errorf("the repeat runs %+v; want the time-sensitive criterion several times, and no browser suite", got.Groups)
	}
	t.Setenv("GIT_COMMITTER_DATE", "")
	writeFile(t, root, "test/acceptance/issue_9_test.go", planCriteria["issue_9_test.go"]+"\n// changed\n")
	commitAll(t, root, "a criterion changed")
	if got, want := plan().chosen(), []string{"TestIssue2_A", "TestIssue9_A"}; !slices.Equal(got, want) {
		t.Errorf("the repeat runs %v; want what main changed lately too: %v", got, want)
	}
	nightly, repeat := readRepoFile(t, ".github/workflows/e2e-nightly.yml"), readRepoFile(t, ".github/workflows/acceptance-repeat.yml")
	if strings.Contains(nightly, "repeat") {
		t.Error("e2e-nightly.yml repeats criteria")
	}
	if strings.Contains(repeat, "pull_request") || strings.Contains(repeat, "e2e_nightly.py") {
		t.Error("the repeat runs on pull requests, or reports as the nightly")
	}
}

// TestTheNightlyRunsThePlan holds the workflow to the plan: every pull request
// runs it, a push cancels the run it replaced, each job runs when the plan says
// so, and the last job settles what has passed and keeps it.
func TestTheNightlyRunsThePlan(t *testing.T) {
	body := readRepoFile(t, ".github/workflows/e2e-nightly.yml")
	for _, want := range []string{
		"  pull_request:\n",
		"cancel-in-progress: ${{ github.event_name == 'pull_request' }}",
		"run: python3 scripts/acceptance-plan.py plan --out plan.json",
		"include: ${{ fromJSON(needs.plan.outputs.groups) }}",
		"if: needs.plan.outputs.groups != '[]'",
		"if: needs.plan.outputs.e2e == 'true'",
		"if: needs.plan.outputs.upgrade == 'true'",
		"uses: ./.github/workflows/acceptance-run.yml",
		"name: E2E Nightly (pre-merge)",
		"needs: [plan, e2e, upgrade, acceptance]",
		"if: always() && github.event_name == 'pull_request'",
		"run: python3 scripts/acceptance-plan.py ledger ",
		"name: acceptance-ledger",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("e2e-nightly.yml lacks %q", want)
		}
	}
	if !strings.Contains(body, "github.ref == 'refs/heads/main'") {
		t.Error("the tracking-issue report no longer runs on main alone; a pull request's run would open or close it")
	}
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if strings.Contains(ci, "acceptance-run.yml") {
		t.Error("ci.yml runs criteria the E2E Nightly runs on the same commit")
	}
	if !strings.Contains(ci, "run: make e2e-standalone") {
		t.Error("CI does not run the test/e2e tests that need no service (#2342)")
	}
}

// TestVerifyRunsTheStandaloneE2EBeforeItsLanes: the test/e2e tests that need no
// service run in make verify (#2342), with the ones that do left out.
func TestVerifyRunsTheStandaloneE2EBeforeItsLanes(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	verify := recipe(t, makefile, "verify")
	standalone, lanes := indexOf(verify, "e2e-standalone"), indexOf(verify, "verify-checks")
	if standalone < 0 || standalone > lanes {
		t.Errorf("verify runs e2e-standalone at %d and the lanes at %d; it must run before them", standalone, lanes)
	}
	if !strings.Contains(strings.Join(recipe(t, makefile, "e2e-standalone"), "\n"), "E2E_STANDALONE=1") {
		t.Error("e2e-standalone does not set E2E_STANDALONE=1, so the tests that need the services are not skipped")
	}
}

// TestTicketFlagsRunThoseTicketsOnThePlainStack: --tickets runs the named
// tickets' criteria with every other environment's left out, and refuses a
// malformed list or a named environment.
func TestTicketFlagsRunThoseTicketsOnThePlainStack(t *testing.T) {
	root := envRepo(t, "alpha  ^TestIssue9_  A=1\n")
	out, stderr, ok := envRun(t, root, "flags", "dev", "--tickets", "30,3,3")
	if want := `-run '^TestIssue(3|30)_' -skip '^TestIssue9_'`; !ok || strings.TrimSpace(out) != want {
		t.Errorf("--tickets 30,3,3 = %q (ok %v, %s); want %s", out, ok, stderr, want)
	}
	for _, args := range [][]string{
		{"flags", "dev", "--tickets", "3,"},
		{"flags", "dev", "--tickets", "three"},
		{"flags", "alpha", "--tickets", "3"},
	} {
		if out, _, ok := envRun(t, root, args...); ok {
			t.Errorf("%v = %q; want a refusal", args, out)
		}
	}
}
