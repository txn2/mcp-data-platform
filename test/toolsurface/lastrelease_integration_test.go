//go:build integration

package toolsurface

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Files a release is compared by, from the repository's root.
const (
	swaggerFile    = "internal/apidocs/swagger.json"
	configKeysFile = "pkg/platform/testdata/config-keys.txt"
)

// TestNothingIsRemovedUnlisted compares the routes and configuration keys of
// the working tree with the last final release's (#2715). `make surface-check`
// runs it, naming the release in SURFACE_BASE; the upgrade test compares the
// tools, which only a running server lists.
func TestNothingIsRemovedUnlisted(t *testing.T) {
	base := os.Getenv("SURFACE_BASE")
	if release(base) == nil {
		t.Fatalf("SURFACE_BASE is %q, not a final release: run `make surface-check`, in a checkout that has the tags", base)
	}
	text, err := os.ReadFile("removed-surface.txt")
	require.NoError(t, err)
	list, err := ParseList(string(text))
	require.NoError(t, err)

	was, err := OfSwagger(at(t, base, swaggerFile))
	require.NoError(t, err)
	now, err := os.ReadFile(filepath.Join("..", "..", swaggerFile)) // #nosec G304 -- a file of this repository
	require.NoError(t, err)
	is, err := OfSwagger(now)
	require.NoError(t, err)
	found := append(RouteRemovals(was, is), configKeysGone(t, base)...)
	for _, wrong := range Unlisted(found, list, base, SourceKinds, nil) {
		t.Error(wrong)
	}
	t.Logf("%d routes of %s compared; %d removals", len(was), base, len(found))
}

// configKeysGone is each key the last release accepted that this tree's list
// does not carry in any form. A release from before the list has none to
// compare.
func configKeysGone(t *testing.T, base string) []string {
	t.Helper()
	if exec.CommandContext(t.Context(), "git", "cat-file", "-e", base+":"+configKeysFile).Run() != nil { // #nosec G204 -- a tag this test checked
		t.Logf("%s has no %s: its configuration keys are not compared", base, configKeysFile)
		return nil
	}
	now, err := os.ReadFile(filepath.Join("..", "..", configKeysFile)) // #nosec G304 -- a file of this repository
	require.NoError(t, err)
	accepted := configKeys(string(now))
	var gone []string
	for _, key := range configKeys(string(at(t, base, configKeysFile))) {
		if !slices.Contains(accepted, key) {
			gone = append(gone, KindConfigKey+" "+key)
		}
	}
	return gone
}

// configKeys is the keys a list says are accepted: the plain ones and the
// retired ones, which still are.
func configKeys(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 1 && !strings.HasPrefix(fields[0], "#"):
			out = append(out, fields[0])
		case len(fields) > 2 && fields[0] == "retired":
			out = append(out, fields[2])
		}
	}
	return out
}

// at is a file as the release base has it.
func at(t *testing.T, base, file string) []byte {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "show", base+":"+file).Output() // #nosec G204 -- a tag this test checked
	require.NoError(t, err, "reading %s at %s", file, base)
	return out
}
