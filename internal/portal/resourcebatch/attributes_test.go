package resourcebatch_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// TestFolderAttributes: a folder of one library answers its groups, and a
// path in no one library is no one folder.
func TestFolderAttributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindResourceFolder)
	global := resource.ScopeFilter{Scope: resource.ScopeGlobal}
	assert.Equal(t, []attribute.GroupView{}, resourcebatch.FolderAttributes(t.Context(), global, "clients/acme"))
	assert.Nil(t, resourcebatch.FolderAttributes(t.Context(), resource.ScopeFilter{}, "clients/acme"))
	assert.Nil(t, resourcebatch.FolderAttributes(t.Context(), global, ""))
}
