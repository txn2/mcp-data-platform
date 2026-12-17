package search

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIncludeParts(t *testing.T) {
	ds := "mcp:dataset:(trino,warehouse,hive.sales.orders)"
	ctx := context.Background()

	got, msg := includeParts(ctx, ds, nil)
	assert.Empty(t, msg)
	assert.Equal(t, ctx, got)

	_, msg = includeParts(ctx, ds, []string{"description", "columns:amount"})
	assert.Empty(t, msg)

	_, msg = includeParts(ctx, ds, []string{"schema"})
	assert.Contains(t, msg, "description, columns, incidents, tags, glossary, owners, lineage")

	_, msg = includeParts(ctx, "mcp:knowledge_page:p1", []string{"description"})
	assert.Contains(t, msg, "parts of a dataset record")
	_, msg = includeParts(ctx, "not a reference", []string{"description"})
	assert.Contains(t, msg, "parts of a dataset record")
}
