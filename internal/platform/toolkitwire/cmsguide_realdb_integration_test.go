//go:build integration

package toolkitwire

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// cmsGuide is the page an agent builds an editor from.
const cmsGuide = "../knowledgebuiltin/pages/building-a-cms.md"

// guideBlocks is every fenced block of the CMS guide in lang.
func guideBlocks(t *testing.T, lang string) []string {
	t.Helper()
	raw, err := os.ReadFile(cmsGuide)
	require.NoError(t, err)
	var out []string
	for _, block := range strings.Split(string(raw), "```"+lang+"\n")[1:] {
		body, _, _ := strings.Cut(block, "```")
		out = append(out, body)
	}
	return out
}

// TestTheCMSGuidesTestsPass_RealDB runs the tests the CMS guide's endpoint is
// saved with on its own tables: publishing at a time writes the live file
// with visible_from, and nothing publishes on a schedule (#3253).
func TestTheCMSGuidesTestsPass_RealDB(t *testing.T) {
	source := guideBlocks(t, "python")
	require.Len(t, source, 1)
	testdb.OnAppDBTargets(t, func(t *testing.T) {
		live := appdbRunner{Toolkit: guideDatabase(t)}
		scriptsession.InstallAppDB(scriptsession.AppDB{
			Runner: func() scriptsession.AppDBRunner { return live },
			TestDatabase: func(context.Context, string, []string) (scriptsession.AppDBRunner, func(), error) {
				return appdbRunner{Toolkit: guideDatabase(t)}, func() {}, nil
			},
		})
		t.Cleanup(func() { scriptsession.InstallAppDB(scriptsession.AppDB{}) })

		report, err := scripttest.Run(context.Background(), scripttest.Request{Source: source[0], Name: "harbor-cms"})
		require.NoError(t, err)
		require.Len(t, report.Tests, 3)
		for _, r := range report.Tests {
			assert.True(t, r.Passed, "%s: %s (line %d)", r.Name, r.Failure, r.Line)
		}
		assert.GreaterOrEqual(t, report.Coverage.Percent, 80.0, "a save asks for this much")
	})
}

// guideDatabase is a new database holding the guide's tables, served as the
// guide's connection.
func guideDatabase(t *testing.T) *postgreskit.Toolkit {
	t.Helper()
	target := testdb.AppDBTarget(t)
	_, err := target.TargetDB(t).Exec(guideBlocks(t, "sql")[0])
	require.NoError(t, err)
	multi, err := postgreskit.ParseMultiConfig("content", map[string]map[string]any{"content": target.Target})
	require.NoError(t, err)
	kit := postgreskit.NewMulti(multi)
	t.Cleanup(func() { _ = kit.Close() })
	return kit
}
