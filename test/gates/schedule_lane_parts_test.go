package gates

// SCHEDULE_LANE_PART cuts the schedule lane into parts that CI runs beside
// each other (#3584). A test that falls between the parts was not run, and the
// lane says nothing of it, so the parts are held to every changed test here,
// and the workflow to every part.

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestScheduleLaneParts_TogetherRunEveryChangedTestOnce(t *testing.T) {
	t.Parallel()
	root := newLaneRepo(t)
	writeFile(t, root, "ordering/ordering_test.go", failsAtOneCPU)
	for _, pkg := range []string{"one", "two", "three", "four"} {
		writeFile(t, root, pkg+"/"+pkg+"_test.go", strings.Replace(steady, "package steady", "package "+pkg, 1))
	}
	ran := regexp.MustCompile(`example\.com/lanefixture/(\w+): 1 test\(s\) x 5 at -cpu=1 `)
	var all []string
	failed := 0
	for _, part := range []string{"1/3", "2/3", "3/3"} {
		out, passed := lane(t, root, "SCHEDULE_LANE_PART="+part)
		here := ran.FindAllStringSubmatch(out, -1)
		if len(here) == 0 || len(here) > 2 {
			t.Errorf("part %s ran %d of 5 packages:\n%s", part, len(here), out)
		}
		for _, m := range here {
			all = append(all, m[1])
		}
		if !passed {
			failed++
			assertOutput(t, out, passed, expect{want: []string{"FAIL TestFailsAtOneCPU", "reproduce: go test -race -cpu=1 -count=300"}})
		}
	}
	slices.Sort(all)
	if want := []string{"four", "one", "ordering", "three", "two"}; !slices.Equal(all, want) {
		t.Errorf("the parts ran %v, want each of %v once", all, want)
	}
	if failed != 1 {
		t.Errorf("%d parts failed for one failing test, want 1", failed)
	}
}

// The cut itself, over a change the size of #3584 with three packages that
// hold most of the tests.
func TestScheduleLaneParts_AreCutByCost(t *testing.T) {
	t.Parallel()
	root := newLaneRepo(t)
	writeFile(t, root, "probe.py", `import importlib.util, json
spec = importlib.util.spec_from_file_location("l", "scripts/schedule-lane.py")
l = importlib.util.module_from_spec(spec); spec.loader.exec_module(l)
sizes = [409, 279, 153] + [i % 60 + 1 for i in range(400)]
tests = {f"./p{i}": {f"Test{n}" for n in range(size)} for i, size in enumerate(sizes)}
packages = {f"m/p{i}": f"./p{i}" for i in range(len(sizes))}
parts = [l.packages_of_part(packages, tests, f"{n}/4") for n in (1, 2, 3, 4)]
print(json.dumps({
    "once": sorted(p for part in parts for p in part) == sorted(packages),
    "largest": [sum(f"m/p{i}" in part for i in range(3)) for part in parts],
    "cost": [sum(l.PACKAGE_COST + len(tests[r]) for r in part.values()) for part in parts],
    "all": l.packages_of_part(packages, tests, "") == packages,
}))
`)
	out, ok := runScript(t, root, []string{"probe.py"}, nil)
	if !ok {
		t.Fatalf("the cut failed:\n%s", out)
	}
	var got struct {
		Once, All     bool
		Largest, Cost []int
	}
	if err := json.Unmarshal([]byte(lastLine(out)), &got); err != nil {
		t.Fatalf("%v in %q", err, out)
	}
	if !got.Once || !got.All {
		t.Errorf("each package once: %t; all of them without a part: %t", got.Once, got.All)
	}
	if slices.Max(got.Largest) > 1 {
		t.Errorf("the largest packages per part are %v, want them in parts of their own", got.Largest)
	}
	if low, high := slices.Min(got.Cost), slices.Max(got.Cost); high-low > low/20 {
		t.Errorf("the parts cost %v, which is not about the same", got.Cost)
	}
}

func TestScheduleLaneParts_RefusesAPartThatIsNone(t *testing.T) {
	t.Parallel()
	root := newLaneRepo(t)
	writeFile(t, root, "steady/steady_test.go", steady)
	for _, part := range []string{"5/4", "0/4", "2", "a/b"} {
		out, passed := lane(t, root, "SCHEDULE_LANE_PART="+part)
		assertOutput(t, out, passed, expect{want: []string{"FAIL schedule-lane: SCHEDULE_LANE_PART is '" + part + "'"}})
	}
	out, passed := lane(t, root, "SCHEDULE_LANE_PART=4/4")
	assertOutput(t, out, passed, expect{pass: true, want: []string{"part 4/4 runs 0 of the 1 changed package(s)"}})
}

// The workflow runs every part, and the check the merge requires fails with
// any of them.
func TestScheduleLaneParts_AreAllInTheWorkflow(t *testing.T) {
	t.Parallel()
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	job := func(id string) string {
		_, after, found := strings.Cut(ci, "\n  "+id+":\n")
		if !found {
			t.Fatalf("ci.yml has no job %s", id)
		}
		if next := regexp.MustCompile(`(?m)^ {2}[a-z]`).FindStringIndex(after); next != nil {
			after = after[:next[0]]
		}
		return after
	}
	for id, wants := range map[string][]string{
		"schedule-lane": {
			"part: [1, 2, 3, 4]\n", "SCHEDULE_LANE_PART: ${{ matrix.part }}/4\n", "run: make schedule-lane\n",
			"fail-fast: false", "needs.delta.outputs.skip_test != 'true'", "scripts/ci-delta.py rebuild",
		},
		"test": {
			"name: Test\n", "needs: [delta, test-suite, test-database, test-coverage, schedule-lane]\n", "always()",
			`[ "$SUITE" = success ] && [ "$DATABASE" = success ] && [ "$COVERAGE" = success ] && [ "$LANE" = "$LANE_WANTED" ]`,
		},
		// Each suite writes its profile, and one job reads both (#3726).
		"test-suite":    {"-coverprofile=coverage.out", "name: coverage-unit\n", "if-no-files-found: error\n"},
		"test-database": {"run: make test-realdb\n", "name: coverage-realdb\n", "if-no-files-found: error\n", "scripts/ci-delta.py rebuild"},
		"test-coverage": {
			"needs: [delta, test-suite, test-database]\n", "pattern: coverage-*\n", "merge-multiple: true\n", "run: touch coverage.out coverage-realdb.out\n",
			"scripts/coverage-merge.py coverage.out coverage-realdb.out", "make patch-coverage-check", "files: ./coverage.out,./coverage-realdb.out\n",
		},
	} {
		body := job(id)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("the job %s of ci.yml does not contain %q", id, want)
			}
		}
	}
}
