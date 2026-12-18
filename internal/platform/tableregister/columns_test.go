package tableregister

import (
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestQuoteIdentifier is the guard on the DDL: a column name comes from the
// first line of a file somebody uploaded, and Trino has no parameter binding
// for identifiers, so the quote-doubling is what closes the statement.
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

func TestDirectoryOfAndLocationURI(t *testing.T) {
	assert.Equal(t, "a/b/", DirectoryOf("a/b/content.csv"))
	assert.Empty(t, DirectoryOf("content.csv"), "a key with no directory can hold no table")
	assert.Equal(t, "s3://bucket/a/b/", LocationURI("bucket", "a/b/"))
}

// TestIsStale is the whole revision story in one assertion set.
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

// TestBuildDDL pins the statements and their order. CREATE SCHEMA is first and
// idempotent because the first registration on a connection has to make it;
// DROP appears only when replacing, because an unconditional one would let a
// name collision quietly remove somebody else's table.
func TestBuildDDL(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_keys",
		Location: "s3://b/d/",
		Columns:  []Column{{Name: "id", Type: "VARCHAR"}},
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

// TestSampleJoinSQL: every column is VARCHAR, so the obvious join fails with a
// type error that explains nothing. This is the explanation.
func TestSampleJoinSQL(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_keys",
		Columns: []Column{{Name: "store_id", Type: "VARCHAR"}},
	}
	sample := SampleJoinSQL(reg)
	assert.Contains(t, sample, "SELECT * FROM scratch.uploads.analyst_keys")
	assert.Contains(t, sample, `CAST(t."store_id" AS BIGINT)`)

	assert.Empty(t, SampleJoinSQL(Registration{}), "a table with no columns has no join to show")
}

// TestBuildDDL_JSONLines: a JSON-lines table is read by the JSON reader, with
// no header to skip and no escape to declare (#1820).
func TestBuildDDL_JSONLines(t *testing.T) {
	reg := Registration{
		Catalog: "scratch", Schema: "uploads", Table: "analyst_rows", Location: "s3://b/d/",
		Format: FormatJSONLines, Columns: []Column{{Name: "id", Type: "VARCHAR"}, {Name: "note", Type: "VARCHAR"}},
	}
	assert.Equal(t, `CREATE TABLE "scratch"."uploads"."analyst_rows" ("id" VARCHAR, "note" VARCHAR) `+
		`WITH (external_location = 's3://b/d/', format = 'JSON')`, BuildDDL(reg, false)[1])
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
