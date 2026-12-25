package gates

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
)

// platformUseRe matches one entry of USES, what the secrets pages offer beside
// the connections, by its reserved name; everyoneRe matches a use that the
// field for personas is left out for.
var (
	platformUseRe = regexp.MustCompile(`(?m)^\s+(\w+): \{ label: "[^"]+", about: "[^"]+" \},$`)
	everyoneRe    = regexp.MustCompile(`connections\.includes\("([^"]+)"\)`)
)

// TestSecretEditorOffersEveryPlatformUse is #2388: a reserved secret use the
// platform reads (a bot check's provider key, a script token's signing key)
// is listed in allow_connections under a name that is no connection, and the
// secrets pages offer exactly those names among the connections. A use added
// in Go and not offered there is a secret no administrator can create in the
// portal, which is how a provider bot check could not be set up.
func TestSecretEditorOffersEveryPlatformUse(t *testing.T) {
	want := []string{appidentity.SecretUse, botcheck.SecretUse, scripttoken.SecretUse}
	if got := namedIn(t, "words.tsx", platformUseRe); !slices.Equal(got, want) {
		t.Errorf("USES offers %v, want exactly %v", got, want)
	}
	// A provider key is read for every caller, so it names no personas; a
	// token key's personas are checked against the script author's.
	if got := namedIn(t, "LimitFields.tsx", everyoneRe); !slices.Equal(got, []string{botcheck.SecretUse}) {
		t.Errorf("personas are not asked for with %v, want only %q", got, botcheck.SecretUse)
	}
}

// namedIn is the names re finds in a file of the secrets pages, sorted, each
// once.
func namedIn(t *testing.T, file string, re *regexp.Regexp) []string {
	t.Helper()
	src, err := fs.ReadFile(os.DirFS("../../ui/src/pages/secrets"), file)
	if err != nil {
		t.Fatal(err)
	}
	found := re.FindAllStringSubmatch(string(src), -1)
	names := make([]string, len(found))
	for i, m := range found {
		names[i] = m[1]
	}
	slices.Sort(names)
	return slices.Compact(names)
}
