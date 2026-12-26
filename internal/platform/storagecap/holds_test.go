package storagecap

import (
	"io/fs"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var created = regexp.MustCompile(`(?im)^\s*CREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?"?(\w+)`)

// TestHolds: every table a migration makes has a word for what it holds. An
// index is described by its table.
func TestHolds(t *testing.T) {
	migrations := os.DirFS("../../../pkg/database/migrate/migrations")
	files, err := fs.Glob(migrations, "*.up.sql")
	require.NoError(t, err)
	seen := 0
	for _, file := range files {
		text, err := fs.ReadFile(migrations, file)
		require.NoError(t, err)
		for _, name := range created.FindAllStringSubmatch(string(text), -1) {
			seen++
			assert.NotEmpty(t, Holds(name[1]), "%s makes %s: add what it holds to holds.go", file, name[1])
		}
	}
	assert.Greater(t, seen, 200)
	assert.Equal(t, "Runs of automations", Holds("script_runs"))
	assert.Empty(t, Holds("made_by_hand"))
}
