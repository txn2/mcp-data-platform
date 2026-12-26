package portalperm

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ownRules are the writes to automations that keep their own rules: who may use
// the area does them without the tool. A new route is put here or in
// changesOfScript, with a reason to say of it: is it a change of what the
// automation does, or a trial of code?
var ownRules = []string{
	"POST /api/v1/portal/scripts/bulk", "POST /api/v1/portal/scripts/runs/bulk", "PUT /api/v1/portal/scripts/runs/{runID}/looked",
	"POST /api/v1/portal/scripts/{id}/runs", "POST /api/v1/portal/scripts/{id}/runs/{runID}/again", "POST /api/v1/portal/scripts/{id}/runs/{runID}/cancel",
	"PUT /api/v1/portal/scripts/{id}/runs/{runID}/looked", "POST /api/v1/portal/scripts/{id}/enable", "POST /api/v1/portal/scripts/{id}/disable",
	"DELETE /api/v1/portal/scripts/{id}", "POST /api/v1/portal/scripts/{id}/grants", "DELETE /api/v1/portal/scripts/{id}/grants/{kind}/{principal}",
	"PUT /api/v1/portal/scripts/{id}/state", "DELETE /api/v1/portal/scripts/{id}/state", "PUT /api/v1/portal/scripts/{id}/metadata",
	"PUT /api/v1/portal/scripts/{id}/exclusive", "POST /api/v1/portal/scripts/{id}/submissions/one/{submission}/show",
}

// TestTool_EveryWriteOfAnAutomationIsDecided reads the routes the server
// registers: one that is in neither list asked for no tool, and nobody noticed
// (#3584).
func TestTool_EveryWriteOfAnAutomationIsDecided(t *testing.T) {
	// The comment of a handler says its route also where the path is a constant.
	routes := regexp.MustCompile(`(?m)^// @Router +(/portal/scripts\S*) +\[(post|put|patch|delete)\]`)
	found, tree := 0, os.DirFS("../..")
	require.NoError(t, fs.WalkDir(tree, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := fs.ReadFile(tree, path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		// The path first: the expression over every file took ten seconds with
		// the race detector.
		if !bytes.Contains(src, []byte("/portal/scripts")) {
			return nil
		}
		for _, m := range routes.FindAllStringSubmatch(string(src), -1) {
			found++
			method, route := strings.ToUpper(m[2]), "/api/v1"+m[1]
			if Tool(method, route) == "" {
				assert.Contains(t, ownRules, method+" "+route, "%s: put it in changesOfScript or, with its own rule, in ownRules", path)
			}
		}
		return nil
	}))
	assert.Greater(t, found, 25, "the routes are written another way now, and this test reads none of them")
}

func TestTool(t *testing.T) {
	const one = "/api/v1/portal/scripts/3f0c"
	for _, route := range []string{
		"POST /api/v1/portal/scripts", "PUT " + one + "/source",
		"PUT " + one + "/name", "PUT " + one + "/names", "PUT " + one + "/owner", "POST " + one + "/handlers", "PUT /api/v1/portal/handlers/h1",
		"POST " + one + "/versions/4/restore", "POST " + one + "/libraries/use", "POST " + one + "/validate", "POST " + one + "/dry-run",
		"POST " + one + "/tests", "POST " + one + "/form-try", "POST " + one + "/form-try/questions", "POST " + one + "/form-preview",
		"POST /api/v1/portal/vendor-templates/billing/sync/use",
	} {
		method, path, _ := strings.Cut(route, " ")
		assert.Equal(t, ToolManageScript, Tool(method, path), route)
		assert.Empty(t, Tool("GET", path), "reading: %s", path)
	}
	for _, route := range append([]string{
		"PUT /api/v1/portal/scripts/runs/r1/looked", "POST /api/v1/portal/handlers/h1/disable", "DELETE /api/v1/portal/handlers/h1",
		"POST /api/v1/portal/prompts", "POST /api/v1/admin/scripts",
	}, ownRules...) {
		method, path, _ := strings.Cut(route, " ")
		assert.Empty(t, Tool(method, path), route)
	}
}
