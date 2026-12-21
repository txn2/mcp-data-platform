package scriptopts

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
)

func TestCompose_RefusesWhatAnExecutionLeftOut(t *testing.T) {
	none := In("", nil)
	for _, tc := range []struct {
		name string
		e    Execution
		want error
	}{
		{"no environment stated", Execution{}, errNoEnvironment},
		{"a run outside an application", Execution{Environment: none}, nil},
		{"refuses writes with no classifier", Execution{Environment: none, Writes: scriptrun.WritesRefused}, errNoClassifier},
		{"reports writes with no classifier", Execution{Environment: none, Writes: scriptrun.WritesReported}, errNoClassifier},
		{"refuses writes with one", Execution{Environment: none, Writes: scriptrun.WritesRefused, Classifier: &toolwrite.Classifier{}}, nil},
	} {
		_, err := Compose(scriptrun.Options{}, tc.e)
		if tc.want == nil {
			require.NoError(t, err, tc.name)
			continue
		}
		require.ErrorIs(t, err, tc.want, tc.name)
	}
}

// What an execution supplies reaches the script, over the limits it was given.
func TestCompose_ReachesTheScript(t *testing.T) {
	at := time.Date(2026, 1, 5, 23, 0, 0, 0, time.FixedZone("west", -8*3600))
	opts, err := Compose(scriptrun.RunLimits(scriptrun.PlatformLimits{MaxRows: 7}), Execution{
		Source: `print(run.run_id, run.fire_time, run.params["n"], run.state["seen"], platform.environment(), platform.env("API_BASE"))`,
		Name:   "daily", RunID: "run_1", FireTime: at, Params: map[string]any{"n": int64(3)}, State: map[string]any{"seen": true},
		Environment: In("dev", map[string]string{"API_BASE": "{{secret:api}}"}),
	})
	require.NoError(t, err)
	assert.Equal(t, 7, opts.MaxRows)
	res, err := scriptrun.Run(context.Background(), opts)
	require.NoError(t, err)
	assert.Equal(t, "run_1 2026-01-06T07:00:00Z 3 True dev {{secret:api}}\n", res.Log)
}

// A refused call is a *toolwrite.RefusedError however deep the script made it,
// so whoever ran it can name the tool and method (#3070).
func TestCompose_ARefusedCallIsReadOffTheError(t *testing.T) {
	opts, err := Compose(scriptrun.Options{}, Execution{
		Source: "def send():\n    return platform.call(\"api_invoke_endpoint\", {\"connection\": \"crm\", \"operation_id\": \"createItem\"})\n\ndef main():\n    send()\n",
		Name:   "page", Caller: noCalls{t}, Environment: In("", nil),
		Writes: scriptrun.WritesRefused,
		Classifier: &toolwrite.Classifier{ResolveMethod: func(_, _, _ string) (string, bool) {
			return "POST", true
		}},
	})
	require.NoError(t, err)
	_, err = scriptrun.Run(context.Background(), opts)
	var refused *toolwrite.RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "api_invoke_endpoint", refused.Tool)
	assert.Equal(t, "POST", refused.Method)
	assert.Equal(t, "api_invoke_endpoint POST", refused.Named())
}

// noCalls fails the test when a call reaches it.
type noCalls struct{ t *testing.T }

func (c noCalls) CallTool(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
	c.t.Errorf("%s was called", name)
	return nil, errors.New("called")
}

// composers are the packages that write a scriptrun.Options literal or start
// from a platform run's limits: this one, the engine, the tests' replay, which
// reaches no upstream, and the four that hand their limits to Compose.
var composers = map[string]bool{
	"internal/platform/scriptopts": true, "internal/platform/scriptrun": true, "internal/platform/scripttest": true,
	"internal/platform/scriptexec": true, "internal/platform/scriptdraft": true,
	"internal/endpoint/eprun": true, "internal/platform/callrun": true,
}

// runsWhatItIsGiven are the packages that run options another composed. They
// build none of their own (composers does not name them), so what they run came
// from Compose: a planned run is executed twice from the worker's (#2438), and
// one that may ask for an approval once, through what it is asked with (#2439).
var runsWhatItIsGiven = map[string]bool{"internal/platform/scriptplan": true, "internal/platform/scriptgate": true}

// TestOptionsAreComposedHere holds every execution of a script to Compose: a
// package that calls scriptrun.Run calls it, so none can leave out the
// environment or the classifier (#3070).
func TestOptionsAreComposedHere(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	running := 0
	for _, tree := range []string{"internal", "pkg", "cmd"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, tree), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, filepath.Dir(path))
			uses := usesOf(t, path)
			if uses["Options"] && !composers[filepath.ToSlash(rel)] {
				t.Errorf("%s builds scriptrun options; build them with scriptopts.Compose", path)
			}
			if uses["Run"] && rel != filepath.Join("internal", "platform", "scripttest") {
				running++
				if !uses["Compose"] && !runsWhatItIsGiven[filepath.ToSlash(rel)] {
					t.Errorf("%s runs a script without scriptopts.Compose", path)
				}
			}
			return nil
		}))
	}
	assert.GreaterOrEqual(t, running, 4, "the run worker, drafts, endpoints and tool-call handlers were read")
}

// usesOf is which of scriptrun's Run, Options and RunLimits, and Compose, the
// file at path uses: Options covers a literal and RunLimits.
func usesOf(t *testing.T, path string) map[string]bool {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	out := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if isSel(n.Type, "scriptrun", "Options") {
				out["Options"] = true
			}
		case *ast.CallExpr:
			out["Run"] = out["Run"] || isSel(n.Fun, "scriptrun", "Run")
			out["Options"] = out["Options"] || isSel(n.Fun, "scriptrun", "RunLimits")
			out["Compose"] = out["Compose"] || isSel(n.Fun, "scriptopts", "Compose")
		}
		return true
	})
	return out
}

func isSel(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}
