//go:build integration

package filekind

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestKindOfAType_RealDB(t *testing.T) {
	db := testdb.New(t)
	for given, want := range map[string][2]string{
		"text/csv":                       {"csv", Tables},
		"Text/HTML; charset=utf-8":       {"web", Documents},
		"text/jsx":                       {"app", Documents},
		"image/svg+xml":                  {"svg", Pictures},
		"image/png":                      {"picture", Pictures},
		"video/mp4":                      {"video", Media},
		"application/zip+dotlottie":      {"motion", Media},
		"text/x-sql":                     {"code", Else},
		"application/zip":                {"other", Else},
		"":                               {"other", Else},
		"application/vnd.apache.parquet": {"parquet", Tables},
	} {
		var kind, group string
		require.NoError(t, db.QueryRow("SELECT "+SQL("x.ct")+", "+GroupSQL("x.ct")+" FROM (SELECT $1::text AS ct) x", given).Scan(&kind, &group))
		assert.Equal(t, want, [2]string{kind, group}, given)
		assert.Equal(t, kind, Of(given), "the page and the filter name it alike")
	}
}

func TestLabels_RealDB(t *testing.T) {
	values := []listquery.Value{{Value: "csv"}, {Value: "other"}}
	Labels(values)
	assert.Equal(t, "Table (CSV)", values[0].Label)
	assert.Equal(t, "Other file", values[1].Label)
	values = []listquery.Value{{Value: Media}}
	GroupLabels(values)
	assert.Equal(t, "Video and sound", values[0].Label)
}
