package instructions

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The positioning statement is only worth anything if every surface says the
// same thing. This test fails when the documentation's copy drifts from the Go
// constant the agent is served. The portal has words of its own (#3349).

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine caller path")
	}
	// file = <root>/pkg/platform/instructions/positioning_verbatim_test.go
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestResourcePositioningIsVerbatim(t *testing.T) {
	root := repoRoot(t)

	// Every file that states the split.
	for _, rel := range []string{
		"docs/concepts/content-model.md",
		"docs/portal/resources.md",
	} {
		body, err := os.ReadFile(filepath.Join(root, rel)) //nolint:gosec // test reads project sources
		if err != nil {
			t.Fatalf("reading %s: %v", rel, err)
		}
		if !strings.Contains(string(body), ResourcePositioning) {
			t.Errorf("%s does not carry the positioning statement verbatim; it must match "+
				"instructions.ResourcePositioning exactly:\n%s", rel, ResourcePositioning)
		}
	}
}
