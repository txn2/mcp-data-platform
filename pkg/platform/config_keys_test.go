package platform

import (
	"bytes"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/semver"

	"github.com/txn2/mcp-data-platform/internal/platform/configwarn"
)

// updateConfigKeys adds the configuration's new keys to the list:
//
//	go test ./pkg/platform -run TestConfigKeys -args -update-config-keys
//
// It never takes one away: a key that is gone needs a retired line, which a
// person writes.
var updateConfigKeys = flag.Bool("update-config-keys", false, "add new configuration keys to testdata/config-keys.txt")

const configKeysPath = "testdata/config-keys.txt"

const configKeysHeader = `# Every key the configuration file accepts (#2715). A key a deployment's file
# uses is accepted for at least one minor release after it is renamed or
# removed (docs/library/stability.md), so it leaves this list in two steps.
#
#   retired v1.195.0 workflow.old_key {workflow: {old_key: true}}
#       v1.195.0 no longer reads it, and still starts with it: the loader logs
#       it as deprecated_key. The YAML is a file using it, which the test loads.
#
#   refused v1.196.0 retired v1.195.0 workflow.old_key
#       v1.196.0, a later minor, treats it as any unknown key.
#
# New keys are added by:
#   go test ./pkg/platform -run TestConfigKeys -args -update-config-keys
`

// keysOf lists the keys t accepts under prefix: * for a map's own names and []
// for a list's items. A map of anything is where the platform stops checking,
// and so does this.
func keysOf(t reflect.Type, prefix string, open []reflect.Type) []string {
	switch t.Kind() {
	case reflect.Pointer:
		return keysOf(t.Elem(), prefix, open)
	case reflect.Slice, reflect.Array:
		return keysOf(t.Elem(), prefix+"[]", open)
	case reflect.Map:
		return keysOf(t.Elem(), prefix+".*", open)
	case reflect.Struct:
	default:
		return nil
	}
	if slices.Contains(open, t) {
		return nil
	}
	open = append(slices.Clone(open), t)
	var out []string
	for f := range t.Fields() {
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		switch {
		case !f.IsExported() || name == "-":
			continue
		case strings.Contains(opts, "inline"):
			out = append(out, keysOf(f.Type, prefix, open)...)
			continue
		case name == "":
			name = strings.ToLower(f.Name)
		}
		at := strings.TrimPrefix(prefix+"."+name, ".")
		out = append(append(out, at), keysOf(f.Type, at, open)...)
	}
	return out
}

func currentConfigKeys() []string {
	keys := keysOf(reflect.TypeFor[Config](), "", nil)
	slices.Sort(keys)
	return slices.Compact(keys)
}

// keyList is testdata/config-keys.txt, read.
type keyList struct {
	accepted []string
	retired  map[string]string // key to a file using it
	moved    []string          // the retired and refused lines as written
}

func readKeyList(t *testing.T, text string) keyList {
	t.Helper()
	l := keyList{retired: map[string]string{}}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		f := strings.Fields(line)
		switch {
		case len(f) == 0 || strings.HasPrefix(line, "#"):
		case len(f) == 1:
			l.accepted = append(l.accepted, line)
		case f[0] == "retired" && len(f) > 3 && semver.IsValid(f[1]):
			l.retired[f[2]] = strings.SplitN(line, " ", 4)[3]
			l.moved = append(l.moved, line)
		case f[0] == "refused" && len(f) == 5 && f[2] == "retired" && semver.IsValid(f[1]) && semver.IsValid(f[3]):
			assert.Positive(t, semver.Compare(semver.MajorMinor(f[1]), semver.MajorMinor(f[3])),
				"%s: a key is accepted for at least one minor release after it is retired", line)
			l.moved = append(l.moved, line)
		default:
			t.Errorf("%s: cannot read %q", configKeysPath, line)
		}
	}
	return l
}

// TestConfigKeys holds the list equal to the configuration, so a key cannot be
// renamed or removed without a retired line, and holds each retired key to its
// promise: a file using it still loads, and says deprecated_key.
func TestConfigKeys(t *testing.T) {
	text, err := os.ReadFile(configKeysPath)
	if !*updateConfigKeys {
		require.NoError(t, err)
	}
	list, current := readKeyList(t, string(text)), currentConfigKeys()
	if *updateConfigKeys {
		keys := slices.Concat(list.accepted, current)
		slices.Sort(keys)
		out := configKeysHeader + "\n" + strings.Join(slices.Compact(keys), "\n") + "\n"
		if len(list.moved) > 0 {
			out += "\n" + strings.Join(list.moved, "\n") + "\n"
		}
		require.NoError(t, os.WriteFile(configKeysPath, []byte(out), 0o600))
		return
	}
	for _, key := range list.accepted {
		assert.True(t, slices.Contains(current, key),
			"%s is no longer accepted: a deployment's file may use it. Accept it for one more minor release with a deprecated_key warning, and give it a retired line in %s", key, configKeysPath)
	}
	for _, key := range current {
		assert.True(t, slices.Contains(list.accepted, key) || list.retired[key] != "",
			"%s is new: go test ./pkg/platform -run TestConfigKeys -args -update-config-keys", key)
	}
	for key, file := range list.retired {
		t.Run(key, func(t *testing.T) { assert.Empty(t, brokenPromise(t, file)) })
	}
}

// brokenPromise is what loading file, which uses a retired key, does other
// than start and say deprecated_key.
func brokenPromise(t *testing.T, file string) string {
	t.Helper()
	var logs bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	_, err := LoadConfigFromBytes([]byte(file))
	switch {
	case err != nil:
		return fmt.Sprintf("refused: %v", err)
	case strings.Contains(logs.String(), "code="+configwarn.CodeUnrecognizedKeys):
		return "read as an unknown key"
	case !strings.Contains(logs.String(), "code="+configwarn.CodeDeprecatedKey):
		return "accepted with nothing said"
	}
	return ""
}

// The check itself: a key the loader still folds in passes, and one it dropped
// or misreads does not.
func TestConfigKeys_ARetiredKeyIsHeldToItsPromise(t *testing.T) {
	assert.Empty(t, brokenPromise(t, `{injection: {trino_semantic_enrichment: true}}`))
	assert.Equal(t, "read as an unknown key", brokenPromise(t, `{workflow: {require_discovery_before_query: true}}`))
	assert.Equal(t, "accepted with nothing said", brokenPromise(t, `{server: {name: x}}`))
	assert.Contains(t, brokenPromise(t, `{config: {strict: true}, workflow: {gone: 1}}`), "refused")
}
