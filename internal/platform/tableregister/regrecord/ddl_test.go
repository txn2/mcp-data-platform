package regrecord

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
)

func TestQuoteIdentifier(t *testing.T) {
	assert.Equal(t, `"store_id"`, QuoteIdentifier("store_id"))
	assert.Equal(t, `"a""b"`, QuoteIdentifier(`a"b`))
	assert.Equal(t, `"x"" , format = 'CSV') --"`, QuoteIdentifier(`x" , format = 'CSV') --`))
	assert.Equal(t, `""`, QuoteIdentifier(""))
}

func TestQuoteLiteral(t *testing.T) {
	assert.Equal(t, `'s3://b/d/'`, QuoteLiteral("s3://b/d/"))
	assert.Equal(t, `'it''s'`, QuoteLiteral("it's"))
}

func TestBuildDDL(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_keys",
		Location: "s3://b/d/",
		Columns:  []tablecsv.Column{{Name: "id", Type: "VARCHAR"}},
	}

	assert.Equal(t, []string{
		`CREATE SCHEMA IF NOT EXISTS "scratch"."uploads"`,
		`CREATE TABLE "scratch"."uploads"."analyst_keys" ("id" VARCHAR) ` +
			`WITH (external_location = 's3://b/d/', format = 'CSV', skip_header_line_count = 1, csv_escape = U&'\0000')`,
	}, BuildDDL(reg, false))

	replacing := BuildDDL(reg, true)
	require.Len(t, replacing, 3)
	assert.Equal(t, `DROP TABLE IF EXISTS "scratch"."uploads"."analyst_keys"`, replacing[1])
}

func TestSampleJoinSQL(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_keys",
		Columns: []tablecsv.Column{{Name: "store_id", Type: "VARCHAR"}},
	}
	sample := SampleJoin(reg)
	assert.Contains(t, sample, "SELECT * FROM scratch.uploads.analyst_keys")
	assert.Contains(t, sample, `CAST(t."store_id" AS BIGINT)`)

	assert.Empty(t, SampleJoin(Registration{}), "a table with no columns has no join to show")
}

func TestBuildDDL_JSONLines(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_rows", Location: "s3://b/d/",
		Format: fileread.FormatJSONLines, Columns: []tablecsv.Column{{Name: "id", Type: "VARCHAR"}, {Name: "note", Type: "VARCHAR"}},
	}
	assert.Equal(t, `CREATE TABLE "scratch"."uploads"."analyst_rows" ("id" VARCHAR, "note" VARCHAR) `+
		`WITH (external_location = 's3://b/d/', format = 'JSON')`, BuildDDL(reg, false)[1])
}
