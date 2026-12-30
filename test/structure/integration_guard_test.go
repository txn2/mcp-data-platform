package structure_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// This guard closes the "integration test that never runs" gap (#880 finding
// 3.1). CI executes integration-tagged tests only through `make test-realdb`,
// which runs `go test -tags=integration -run 'RealDB' ./...`. A test whose
// name does not contain "RealDB" therefore runs nowhere automated and rots
// silently. TestIntegrationTestsAreExecuted fails when such an orphan exists,
// turning silent rot into a compile-adjacent failure.

// allowlistedIntegrationDirs maps a repo-relative directory prefix to the
// justification for why every integration-tagged test under it may skip the
// RealDB-executed pattern. These suites need external systems CI does not
// provide and stay manual.
var allowlistedIntegrationDirs = map[string]string{
	"test/e2e":        "manual e2e suite against an assembled server and its upstreams; a nightly is #880 finding 3.4",
	"test/smoke":      "manual post-deploy smoke against a running MCP server (requires MCP_API_KEY)",
	"test/upgrade":    "the last release upgraded to this tree in containers: run by `make upgrade-test`, in the release workflow before the build and in the E2E Nightly (#2715)",
	"test/acceptance": "per-ticket acceptance suite against a running platform (make dev): run by `make acceptance` and nightly through `make acceptance-release`, each changed ticket's run required by `make verify-release`; a test here fails, never skips, when no server answers",
}

// allowlistedIntegrationFuncs maps "relpath::FuncName" to a justification for a
// single integration-tagged test that cannot run under `make test-realdb`.
var allowlistedIntegrationFuncs = map[string]string{
	"pkg/platform/integration_embedjobs_realollama_test.go::TestEmbedJobs_RealOllama_BatchedPathCompletes": "requires a live Ollama container + model pull; too heavy for the per-commit RealDB gate",
	"test/toolsurface/lastrelease_integration_test.go::TestNothingIsRemovedUnlisted":                       "needs a checkout of the last final release: run by `make surface-check`, in the local gate and CI (#2715)",
}

// TestIntegrationTestsAreExecuted walks the module for integration-tagged test
// files and fails unless every test function either matches the "RealDB"
// pattern that `make test-realdb` runs or carries a justified allowlist entry.
func TestIntegrationTestsAreExecuted(t *testing.T) {
	projectRoot := moduleRoot(t)

	fset := token.NewFileSet()
	walkErr := filepath.Walk(projectRoot, func(path string, info os.FileInfo, fErr error) error {
		if fErr != nil {
			// A path can vanish between its parent's ReadDir and its own lstat,
			// because `make verify` runs its lanes concurrently: goreleaser's
			// --clean removes and recreates dist/, and the UI lane rebuilds
			// ui/dist-content-viewer, whose hashed chunk names change every
			// build. Pruning by name cannot keep up with the build tools'
			// output directories, and a file that no longer exists is not a
			// test this guard has to find, so a vanished path is passed over
			// whatever it was called.
			if errors.Is(fErr, fs.ErrNotExist) {
				return nil
			}
			return fErr
		}
		if info.IsDir() {
			if path != projectRoot && skipWalkDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		content, readErr := os.ReadFile(path) //nolint:gosec // test reads project sources
		if readErr != nil {
			return fmt.Errorf("reading %s: %w", path, readErr)
		}
		if !requiresIntegrationTag(content) {
			return nil
		}

		rel, relErr := filepath.Rel(projectRoot, path)
		require.NoError(t, relErr)
		rel = filepath.ToSlash(rel)

		file, parseErr := parser.ParseFile(fset, path, content, 0)
		require.NoError(t, parseErr, "parsing %s", rel)

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !isTestFuncName(fn.Name.Name) {
				continue
			}
			require.True(t, integrationTestReachesCI(rel, fn.Name.Name),
				integrationOrphanMessage(rel, fn.Name.Name))
		}
		return nil
	})
	require.NoError(t, walkErr)
}

// skipWalkDir reports whether a directory should be pruned from the walk:
// version control, dependency trees, build output, and hidden directories hold
// no first-party Go tests.
//
// A "_"-prefixed directory is pruned for the reason the go tool prunes it from
// ./...: it is not source. GoReleaser writes to _dist/ (#2042) and `make verify`
// runs release-check concurrently with the Go lane, so --clean removes and
// recreates that directory while this walk runs; a walk that descended into it
// would fail on "lstat _dist: no such file or directory" over a directory that
// never held a test. "dist" stays pruned for the same reason: it is the
// directory an older GoReleaser config left behind on a checkout. "build" is what
// the gates write to, ignored by git.
func skipWalkDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", "testdata", "dist", "build":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// requiresIntegrationTag reports whether the file's build constraints require
// the "integration" build tag: it builds when integration is set but not when
// no tags are set. Build constraints precede the package clause, so the scan
// stops there.
func requiresIntegrationTag(content []byte) bool {
	for line := range strings.SplitSeq(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "package ") {
			return false
		}
		if !constraint.IsGoBuild(trimmed) {
			continue
		}
		expr, err := constraint.Parse(trimmed)
		if err != nil {
			return false
		}
		withTag := expr.Eval(func(tag string) bool { return tag == "integration" })
		withoutTag := expr.Eval(func(string) bool { return false })
		return withTag && !withoutTag
	}
	return false
}

// isTestFuncName reports whether name is a Go test function name: "Test"
// followed by a non-lowercase rune. TestMain is the process entry point, not a
// test the runner executes, so it is excluded.
func isTestFuncName(name string) bool {
	if name == "TestMain" {
		return false
	}
	rest, ok := strings.CutPrefix(name, "Test")
	if !ok || rest == "" {
		return false
	}
	r := rest[0]
	return r < 'a' || r > 'z'
}

// integrationTestReachesCI reports whether an integration-tagged test at rel
// with the given function name runs in a CI-executed pattern or is justified
// on an allowlist.
func integrationTestReachesCI(rel, name string) bool {
	if strings.Contains(name, "RealDB") {
		return true
	}
	for dir := range allowlistedIntegrationDirs {
		if rel == dir || strings.HasPrefix(rel, dir+"/") {
			return true
		}
	}
	_, ok := allowlistedIntegrationFuncs[rel+"::"+name]
	return ok
}

// integrationOrphanMessage tells the author exactly which options resolve an
// orphaned integration test.
func integrationOrphanMessage(rel, name string) string {
	return fmt.Sprintf(
		"integration-tagged test %s in %s runs nowhere automated: CI executes integration "+
			"tests only via `make test-realdb` (go test -tags=integration -run 'RealDB' ./...), "+
			"and this name does not contain \"RealDB\".\nResolve it one of three ways:\n"+
			"  1. Needs only Docker/testcontainers (or nothing special): rename it to contain "+
			"\"RealDB\" (e.g. %s_RealDB) so `make test-realdb` runs it.\n"+
			"  2. Needs no infrastructure at all: remove the `//go:build integration` tag so it "+
			"runs in the plain `go test ./...` step.\n"+
			"  3. Needs an external service CI cannot provide (Ollama, a running MCP, a live "+
			"Trino): add an explicit env-var t.Skip and an allowlist entry in "+
			"integration_guard_test.go (allowlistedIntegrationDirs or allowlistedIntegrationFuncs) "+
			"with a one-line reason.",
		name, rel, name)
}

// TestSkipWalkDir pins the directories the guard's walk prunes. "_dist" is the
// one that matters for reliability rather than speed: `make verify` runs
// release-check beside the Go lane, and goreleaser's --clean deletes and
// recreates _dist/ while this test is walking it, so a walk that descends there
// fails on a directory that never held a first-party test (#2042).
func TestSkipWalkDir(t *testing.T) {
	for _, name := range []string{".git", "node_modules", "vendor", "testdata", "dist", "_dist", ".idea"} {
		require.True(t, skipWalkDir(name), "%s should be pruned from the walk", name)
	}
	for _, name := range []string{"pkg", "internal", "cmd", "distributed"} {
		require.False(t, skipWalkDir(name), "%s holds first-party source and must be walked", name)
	}
}

// allowlistedOwnContainerFiles maps a repo-relative test file to why the tests
// in it must start a Postgres container of their own instead of taking the
// shared one from internal/testdb.
var allowlistedOwnContainerFiles = map[string]string{
	"pkg/database/migrate/migrate_test.go": "tests the migration runner itself and a single migration in isolation, " +
		"so both need a virgin database; testdb.New hands back an already-migrated one",
}

// TestIntegrationTestsUseTheSharedServer fails when a test starts a Postgres
// container of its own rather than taking the shared server from
// internal/testdb.
//
// A test that calls postgres.Run directly starts a container AND a
// testcontainers Ryuk reaper on every run, while every testdb.New caller clones
// a template database on the one server `make test-realdb` already started. The
// reaper is the part that times out under load: TestIndexJobsProgress_EndToEnd_RealDB
// failed on main twice in two days with "wait for reaper: context deadline
// exceeded" while every assertion in it was fine, and
// TestEmbeddingNoop_EndToEnd_RealDB had failed the same way before it.
//
// The pattern was fixed one test at a time each time it surfaced, which left
// the other copies in place to fail later. This turns "somebody remembers" into
// a gate: a new test cannot reintroduce the reaper dependency without an
// allowlist entry saying why it genuinely needs a database nothing has migrated.
func startsOwnPostgres(file *ast.File) bool {
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Run" {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if ok && pkg.Name == "postgres" {
			found = true
			return false
		}
		return true
	})
	return found
}

func TestIntegrationTestsUseTheSharedServer(t *testing.T) {
	projectRoot := moduleRoot(t)

	var offenders []string
	walkErr := filepath.Walk(projectRoot, func(path string, info os.FileInfo, fErr error) error {
		if fErr != nil {
			// A path can vanish between its parent's ReadDir and its own lstat,
			// because `make verify` runs its lanes concurrently: goreleaser's
			// --clean removes and recreates dist/, and the UI lane rebuilds
			// ui/dist-content-viewer, whose hashed chunk names change every
			// build. Pruning by name cannot keep up with the build tools'
			// output directories, and a file that no longer exists is not a
			// test this guard has to find, so a vanished path is passed over
			// whatever it was called.
			if errors.Is(fErr, fs.ErrNotExist) {
				return nil
			}
			return fErr
		}
		if info.IsDir() {
			if path != projectRoot && skipWalkDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		// Parsed rather than string-matched: the literal appears in this
		// file's own explanation, and a grep-shaped guard that flags its own
		// prose is a guard nobody keeps.
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseErr != nil {
			// A file this walk cannot parse is the other guard's problem, and
			// silently passing it here would let an unparseable file hide a
			// container start. Report it rather than skipping.
			return fmt.Errorf("parsing %s: %w", path, parseErr)
		}
		if !startsOwnPostgres(parsed) {
			return nil
		}
		rel, relErr := filepath.Rel(projectRoot, path)
		if relErr != nil {
			return fmt.Errorf("resolving %s against the project root: %w", path, relErr)
		}
		rel = filepath.ToSlash(rel)
		// internal/testdb is the shared harness; starting the container is its job.
		if strings.HasPrefix(rel, "internal/testdb/") {
			return nil
		}
		if _, allowed := allowlistedOwnContainerFiles[rel]; allowed {
			return nil
		}
		offenders = append(offenders, rel)
		return nil
	})
	require.NoError(t, walkErr)

	require.Empty(t, offenders, "these tests start a Postgres container of their own instead of "+
		"internal/testdb.New, which makes them depend on a testcontainers reaper the rest of the "+
		"gate does not need:\n  %s\n\nTake testdb.New (or NewWithDSN when the test hands a DSN to a "+
		"component that opens its own pool). If the test genuinely needs a database nothing has "+
		"migrated, add it to allowlistedOwnContainerFiles with the reason.",
		strings.Join(offenders, "\n  "))
}
