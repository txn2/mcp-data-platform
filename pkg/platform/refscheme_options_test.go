package platform

import (
	"context"
	"slices"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// A managed script's session reads results canonical, and a script's code
// and what it reports are kept verbatim through manage_script and run_script
// (#2788).
func TestReferenceSchemeOptions(t *testing.T) {
	o := referenceSchemeOptions()
	if !o.Canonical(middleware.WithSource(context.Background(), middleware.SourceScript)) {
		t.Error("a script's session is not canonical")
	}
	if o.Canonical(context.Background()) || o.Canonical(middleware.WithSource(context.Background(), middleware.SourceREST)) {
		t.Error("an agent's or a REST caller's session is canonical")
	}
	author, run := o.Verbatim["manage_script"], o.Verbatim["run_script"]
	for _, f := range []string{"source", "edits", "log", "result", "tests"} {
		if !slices.Contains(author.Results, f) {
			t.Errorf("manage_script's results do not keep %s verbatim", f)
		}
	}
	if !slices.Contains(author.Arguments, "source") || slices.Contains(author.Arguments, "state") || len(run.Arguments) != 0 {
		t.Errorf("arguments kept verbatim: manage_script %v, run_script %v", author.Arguments, run.Arguments)
	}
	if slices.Contains(run.Results, "source") || !slices.Contains(run.Results, "log") {
		t.Errorf("run_script's verbatim result fields: %v", run.Results)
	}
	if !slices.Equal(o.PlatformText, []string{defaultInitTool}) {
		t.Errorf("platform text tools: %v", o.PlatformText)
	}
}
