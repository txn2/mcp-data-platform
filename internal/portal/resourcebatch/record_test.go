package resourcebatch

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func TestRecordOf(t *testing.T) {
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	got := RecordOf(&resource.Resource{
		ID: "r1", URI: "mcp://user/u1/a/b.csv", Filename: "b.csv", OriginalFilename: "B.csv", DisplayName: "B", Scope: resource.ScopeUser,
		ScopeID: "u1", Path: "a", MIMEType: "text/csv", SizeBytes: 3, UploaderEmail: "a@example.com", CreatedAt: at, UpdatedAt: at,
	})
	assert.Equal(t, &Record{
		ResourceID: "r1", Reference: "mcp:resource:r1", URI: "mcp://user/u1/a/b.csv", Filename: "b.csv", OriginalFilename: "B.csv",
		DisplayName: "B", Scope: "user", ScopeID: "u1", Path: "a", ContentType: "text/csv", SizeBytes: 3, UploadedBy: "a@example.com",
		CreatedAt: at, UpdatedAt: at,
	}, got)
}

func TestHolds(t *testing.T) {
	assert.False(t, Holds{More: true}.Any())
	assert.True(t, Holds{Sites: 1}.Any())
	assert.Equal(t, []string{"1 asset references this file", "2 prompts attach this file", "3 managed scripts load this file", "1 site serves this file from a mounted media folder"},
		Holds{Assets: 1, Prompts: 2, Scripts: 3, Sites: 1}.Describe())
}
