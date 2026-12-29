package retiredcall

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReason(t *testing.T) {
	for name, c := range map[string]struct {
		tool string
		args map[string]any
		want []string
	}{
		"a site file":          {manageAsset, map[string]any{"action": "patch", "asset_id": "mcp:site:docs/dev/a/b.html"}, []string{"manage_site command=patch", "site=docs, environment=dev, path=a/b.html", "file_edits"}},
		"a site":               {manageAsset, map[string]any{"action": "outline", "asset_id": "mcp:site:docs/dev"}, []string{"manage_site command=outline with site=docs, environment=dev."}},
		"part of one":          {manageAsset, map[string]any{"action": "locate", "asset_id": "mcp:site:"}, []string{"manage_site command=locate with site, environment and path"}},
		"shared":               {manageAsset, map[string]any{"action": "share", "asset_id": "mcp:site:docs/dev"}, []string{"use manage_site with"}},
		"a resource":           {manageAsset, map[string]any{"action": "get_content", "asset_id": "mcp:resource:r1"}, []string{"manage_resource action=get_content with reference=mcp:resource:r1"}},
		"an address":           {manageAsset, map[string]any{"asset_id": "mcp://global/a.csv"}, []string{"use manage_resource with reference=mcp://global/a.csv"}},
		"an argument":          {manageAsset, map[string]any{"action": "patch", "asset_id": "a1", "files": nil}, []string{`no longer takes "files"`, "file_edits"}},
		"a command":            {manageSite, map[string]any{"command": "branch_copy"}, []string{`no longer takes command "branch_copy"`, "Release tab"}},
		"a combination":        {manageSite, map[string]any{"command": "capture", "paths": nil}, []string{`manage_site capture no longer takes "paths"`, "path"}},
		"paths to check":       {manageSite, map[string]any{"command": "check_paths", "paths": nil}, nil},
		"a collection's share": {manageAsset, map[string]any{"action": "share", "collection_id": "c1"}, []string{`share no longer takes "collection_id"`, "in the portal"}},
		"a collection":         {manageAsset, map[string]any{"action": "get_collection", "collection_id": "c1"}, nil},
		"a screen":             {manageAsset, map[string]any{"action": "capture", "width": 1100}, []string{`no longer takes "width"`, "1100x800"}},
		"an asset":             {manageAsset, map[string]any{"action": "patch", "asset_id": "mcp:asset:a1", "edits": nil}, nil},
		"its new way":          {manageSite, map[string]any{"command": "patch", "site": "docs", "path_pattern": "*.md"}, nil},
		"other tool":           {"trino_query", map[string]any{"files": 1}, nil},
	} {
		got := Reason(c.tool, c.args)
		if c.want == nil {
			assert.Empty(t, got, name)
		}
		for _, want := range c.want {
			assert.Contains(t, got, want, name)
		}
	}
	assert.Equal(t, []string{"action", "command", "asset_id"}, Arguments())
	assert.Empty(t, Value(manageAsset, "scope", "mine"))
}
