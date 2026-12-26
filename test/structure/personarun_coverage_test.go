package structure_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/personarun"
)

// TestEveryToolSaysWithWhoseRightsItWorks fails when a tool or one of its
// commands is registered and internal/toolwrite/personarun does not say
// whether it works with the rights of the persona an administrator chose.
//
// The tools of a connected server are absent, as in
// TestEveryRegisteredToolIsClassified: no source registers them.
func TestEveryToolSaysWithWhoseRightsItWorks(t *testing.T) {
	schemas := listedInputSchemas(t, actionToolServer(t))
	for _, tool := range toolwrite.ActionTools() {
		require.Contains(t, schemas, tool, "add its owner to actionToolServer")
	}
	registered := registeredToolNames(t)
	require.NotEmpty(t, registered)

	missing := make([]string, 0, len(registered))
	for _, tool := range registered {
		missing = append(missing, personarun.Missing(tool, schemaEnum(schemas[tool]))...)
	}
	sort.Strings(missing)
	require.Empty(t, missing,
		"calls nobody decided on:\n  %s\nPut each in internal/toolwrite/personarun/personarun.go: under only when nothing works "+
			"with other rights than the caller's, under starts when an automation may follow, under never when it starts or changes "+
			"what then works with the rights of its owner.", strings.Join(missing, "\n  "))
}
