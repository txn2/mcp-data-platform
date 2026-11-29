package gates

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// timedComparison is one place an acceptance criterion compares a measured
// duration with a fixed bound: the file and the function it is in.
type timedComparison struct {
	file, function string
	line           int
}

func (c timedComparison) key() string { return c.file + ":" + c.function }

// durationName is the name of a variable that holds a measured duration by
// the criteria's own convention, whatever call returned it (a helper that
// times a request returns took).
var durationName = regexp.MustCompile(`(?i)^(took|elapsed|latency|waited|p50|p95|p99)\w*$`)

// measured reports whether e is a measured duration: a call of time.Since,
// an identifier the function assigned from one, or one named as a duration.
func measured(e ast.Expr, fromSince map[string]bool) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return measured(x.X, fromSince)
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Since" {
				return true
			}
		}
	case *ast.Ident:
		return fromSince[x.Name] || durationName.MatchString(x.Name)
	}
	return false
}

// fixed reports whether e is a bound written into the criterion: a literal, a
// time unit, a constant (consts names the file's), or arithmetic over those.
func fixed(e ast.Expr, consts map[string]bool) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return fixed(x.X, consts)
	case *ast.BinaryExpr:
		return fixed(x.X, consts) && fixed(x.Y, consts)
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok && pkg.Name == "time" {
			return true
		}
	case *ast.Ident:
		return consts[x.Name]
	case *ast.CallExpr:
		// time.Duration(n) of a fixed n.
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && len(x.Args) == 1 {
				return fixed(x.Args[0], consts)
			}
		}
	}
	return false
}

// timedComparisons finds every comparison of a measured duration with a fixed
// bound in one acceptance file.
func timedComparisons(t *testing.T, path string) []timedComparison {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	require(t, err)
	consts := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if gd, ok := n.(*ast.GenDecl); ok && gd.Tok == token.CONST {
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, name := range vs.Names {
					consts[name.Name] = true
				}
			}
		}
		return true
	})
	var out []timedComparison
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fromSince := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok {
				for i, rhs := range as.Rhs {
					if i < len(as.Lhs) && measured(rhs, nil) {
						if id, ok := as.Lhs[i].(*ast.Ident); ok {
							fromSince[id.Name] = true
						}
					}
				}
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			be, ok := n.(*ast.BinaryExpr)
			if !ok {
				return true
			}
			switch be.Op {
			case token.LSS, token.GTR, token.LEQ, token.GEQ:
			default:
				return true
			}
			if (measured(be.X, fromSince) && fixed(be.Y, consts)) || (measured(be.Y, fromSince) && fixed(be.X, consts)) {
				out = append(out, timedComparison{file: filepath.Base(path), function: fn.Name.Name, line: fset.Position(be.Pos()).Line})
			}
			return true
		})
	}
	return out
}

// timingExempt reads test/acceptance/timing-exempt.txt: <file>:<function>
// <reason>, one per line.
func timingExempt(t *testing.T, path string) map[string]string {
	t.Helper()
	fh, err := os.Open(path) // #nosec G304 -- a path the test names
	require(t, err)
	defer func() { _ = fh.Close() }()
	out := map[string]string{}
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, reason, _ := strings.Cut(line, " ")
		if strings.TrimSpace(reason) == "" {
			t.Errorf("timing-exempt.txt: %s has no reason", key)
		}
		out[key] = reason
	}
	require(t, sc.Err())
	return out
}

// acceptanceTimingViolations returns the comparisons in dir that no exemption
// covers, and the exemptions no comparison needs.
func acceptanceTimingViolations(t *testing.T, dir string, exempt map[string]string) (unexempted []timedComparison, stale []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	require(t, err)
	used := map[string]bool{}
	for _, path := range files {
		if filepath.Base(path) == "timing_test.go" {
			continue
		}
		for _, c := range timedComparisons(t, path) {
			if _, ok := exempt[c.key()]; ok {
				used[c.key()] = true
				continue
			}
			unexempted = append(unexempted, c)
		}
	}
	for key := range exempt {
		if !used[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	return unexempted, stale
}

// TestAcceptanceTimingGoesThroughTheHelpers: an acceptance criterion that
// compares a measured duration with a bound written into it goes through
// compareLatency or pollUntil (test/acceptance/timing_test.go), or is listed
// in test/acceptance/timing-exempt.txt with its reason; an entry no file needs
// any longer fails (#2857). A constant copied from a fast workstation was how
// a criterion failed on a loaded runner without the product changing.
func TestAcceptanceTimingGoesThroughTheHelpers(t *testing.T) {
	dir := "../acceptance"
	unexempted, stale := acceptanceTimingViolations(t, dir, timingExempt(t, filepath.Join(dir, "timing-exempt.txt")))
	for _, c := range unexempted {
		t.Errorf("%s:%d (%s) compares a measured duration with a fixed bound; use compareLatency or pollUntil, or list %s in test/acceptance/timing-exempt.txt with the reason the bound holds on a loaded runner",
			c.file, c.line, c.function, c.key())
	}
	for _, key := range stale {
		t.Errorf("test/acceptance/timing-exempt.txt lists %s, which no longer compares a measured duration with a fixed bound; remove it", key)
	}
}

// TestAcceptanceTimingGateCatchesADirectBound: the gate fails a criterion that
// asserts time.Since(start) < 2*time.Second directly, and one that keeps the
// measurement in a variable first, and passes the helpers' own form.
func TestAcceptanceTimingGateCatchesADirectBound(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "issue_1_test.go", `package acceptance

import (
	"testing"
	"time"
)

const bound1 = 3 * time.Second

func TestIssue1_Direct(t *testing.T) {
	start := time.Now()
	if time.Since(start) < 2*time.Second {
		t.Log("fast")
	}
}

func TestIssue1_Kept(t *testing.T) {
	start := time.Now()
	took := time.Since(start)
	if took > bound1 {
		t.Fatal("slow")
	}
}

func TestIssue1_Polled(t *testing.T) {
	pollUntil(t, "done", 5*time.Second, func() (bool, string) { return true, "" })
}
`)
	unexempted, stale := acceptanceTimingViolations(t, dir, map[string]string{})
	got := map[string]bool{}
	for _, c := range unexempted {
		got[c.function] = true
	}
	if !got["TestIssue1_Direct"] || !got["TestIssue1_Kept"] || got["TestIssue1_Polled"] || len(stale) != 0 {
		t.Fatalf("the gate found %v (stale %v); want the direct and kept bounds and not the polled one", unexempted, stale)
	}
	_, stale = acceptanceTimingViolations(t, dir, map[string]string{"issue_1_test.go:TestIssue1_Direct": "x", "issue_1_test.go:TestIssue1_Gone": "y"})
	if len(stale) != 1 || stale[0] != "issue_1_test.go:TestIssue1_Gone" {
		t.Fatalf("stale = %v; want the entry no function needs", stale)
	}
}

// TestTimeSensitiveCriteriaExist: every criterion test/acceptance/
// time-sensitive.txt lists is declared by an acceptance file, so the
// pre-merge repetition never silently repeats nothing (#2857).
func TestTimeSensitiveCriteriaExist(t *testing.T) {
	declared := map[string]bool{}
	files, err := filepath.Glob("../acceptance/*_test.go")
	require(t, err)
	decl := regexp.MustCompile(`(?m)^func (TestIssue\d+_\w+)\(`)
	for _, path := range files {
		data, err := os.ReadFile(path) // #nosec G304 -- a file the glob found
		require(t, err)
		for _, m := range decl.FindAllStringSubmatch(string(data), -1) {
			declared[m[1]] = true
		}
	}
	data, err := os.ReadFile("../acceptance/time-sensitive.txt")
	require(t, err)
	classes := map[string]bool{"relative": true, "throughput": true, "deadline": true, "absence": true, "feature-latency": true, "long": true}
	for i, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if !declared[fields[0]] {
			t.Errorf("time-sensitive.txt:%d names %s, which no acceptance file declares", i+1, fields[0])
		}
		if len(fields) < 3 || !classes[fields[1]] {
			t.Errorf("time-sensitive.txt:%d: %q needs a class (relative, throughput, deadline, absence, feature-latency, long) and what holds it", i+1, line)
		}
	}
}
