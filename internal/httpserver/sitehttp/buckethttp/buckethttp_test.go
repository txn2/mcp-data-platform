package buckethttp

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// buckets has one connection, lake.
type buckets struct{}

func (buckets) Connections(context.Context) []bucketsource.Connection {
	return []bucketsource.Connection{{Name: "lake"}}
}

func (buckets) Buckets(_ context.Context, connection string) ([]string, error) {
	if connection != "lake" {
		return nil, fmt.Errorf("there is no connection %s: %w", connection, bucketsource.ErrRefused)
	}
	return nil, nil
}

func (buckets) Folders(_ context.Context, src bucketsource.Source, _ string) (*bucketsource.Folders, error) {
	if src.Bucket == "" {
		return nil, bucketsource.ErrRefused
	}
	return &bucketsource.Folders{}, nil
}

func TestSources(t *testing.T) {
	w := sitetest.New()
	Register(w.Mux, Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Buckets: buckets{}})
	assert.Empty(t, w.Refuses(t.Context(), "GET /sources/connections", "GET /sources/buckets", "GET /sources/folders"))
	for path, want := range map[string]int{
		"connections": http.StatusOK, "buckets?connection=lake": http.StatusOK, "buckets?connection=other": http.StatusUnprocessableEntity,
		"folders?connection=lake&bucket=web": http.StatusOK, "folders": http.StatusUnprocessableEntity,
	} {
		status, body := w.Do(t.Context(), sitetest.Jane, http.MethodGet, "/sources/"+path, nil)
		assert.Equal(t, want, status, path)
		assert.NotContains(t, body, "null")
	}
}
