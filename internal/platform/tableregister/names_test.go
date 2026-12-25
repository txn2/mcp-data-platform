package tableregister

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

func TestDirectoryOfAndLocationURI(t *testing.T) {
	assert.Equal(t, "a/b/", DirectoryOf("a/b/content.csv"))
	assert.Empty(t, DirectoryOf("content.csv"), "a key with no directory can hold no table")
	assert.Equal(t, "s3://bucket/a/b/", LocationURI("bucket", "a/b/"))
}

func TestIsStale(t *testing.T) {
	reg := Registration{Location: "s3://b/d/v1/"}

	assert.False(t, reg.IsStale("b", "d/v1/content.csv"), "the head is still in the registered directory")
	assert.True(t, reg.IsStale("b", "d/v2/content.csv"), "a new revision moved the head")
	assert.True(t, reg.IsStale("other", "d/v1/content.csv"), "a different bucket is a different location")
	assert.True(t, reg.IsStale("b", "content.csv"), "a head with no directory can match nothing")
}

func TestQualifiedName(t *testing.T) {
	reg := Registration{Catalog: "scratch", Schema: "uploads", Table: "analyst_keys"}
	assert.Equal(t, "scratch.uploads.analyst_keys", reg.QualifiedName())
}

func TestJoinAnd(t *testing.T) {
	assert.Empty(t, tablecsv.JoinAnd(nil))
	assert.Equal(t, "a", tablecsv.JoinAnd([]string{"a"}))
	assert.Equal(t, "a and b", tablecsv.JoinAnd([]string{"a", "b"}))
	assert.Equal(t, "a, b, and c", tablecsv.JoinAnd([]string{"a", "b", "c"}))
}

func TestFileNameOf(t *testing.T) {
	assert.Equal(t, "content.csv", fileNameOf("a/b/content.csv"))
	assert.Equal(t, "content.csv", fileNameOf("content.csv"))
}
