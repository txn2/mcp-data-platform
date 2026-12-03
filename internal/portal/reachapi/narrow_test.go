package reachapi

import (
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNarrowFrom(t *testing.T) {
	q := url.Values{
		"content_types":     {"text/csv, text/html", "", "application/pdf"},
		"collection":        {" c1 "},
		"created_from":      {"2026-01-02"},
		"created_to":        {"2026-02-01T10:00:00+02:00"},
		"updated_from":      {"yesterday"},
		"source_connection": {" warehouse "},
		"source_target":     {"sales.orders"},
	}
	n := NarrowFrom(q)
	assert.Equal(t, []string{"text/csv", "text/html", "application/pdf"}, n.ContentTypes)
	assert.Equal(t, "c1", n.CollectionID)
	require.NotNil(t, n.CreatedFrom)
	assert.Equal(t, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), *n.CreatedFrom)
	require.NotNil(t, n.CreatedTo)
	assert.Equal(t, time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC), *n.CreatedTo)
	assert.Nil(t, n.UpdatedFrom, "an unreadable bound is ignored")
	assert.Nil(t, n.UpdatedTo)
	assert.Equal(t, "warehouse", n.SourceConnection)
	assert.Equal(t, "sales.orders", n.SourceTarget)
	assert.False(t, n.IsZero())
	assert.True(t, NarrowFrom(url.Values{}).IsZero())
}
