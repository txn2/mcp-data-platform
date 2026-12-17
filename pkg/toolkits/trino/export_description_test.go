package trino

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// A query that fits is described whole; one that does not is cut at a word
// boundary under the library's cap, marked as shortened, and keeps its prefix
// (#3108).
func TestDerivedDescriptionFitsTheLibraryCap(t *testing.T) {
	short := derivedDescription("  SELECT 1  ")
	assert.Equal(t, "Exported by trino_export from: SELECT 1", short)

	long := "WITH " + strings.Repeat("orders_by_region AS (SELECT region, sum(total) FROM orders GROUP BY region), ", 70) + "SELECT 1"
	got := derivedDescription(long)
	assert.LessOrEqual(t, utf8.RuneCountInString(got), derivedDescriptionMax)
	assert.True(t, strings.HasPrefix(got, "Exported by trino_export from: WITH orders_by_region"))
	assert.True(t, strings.HasSuffix(got, "… (query shortened)"))
	assert.NotContains(t, got, " … (query", "the cut drops trailing whitespace before the marker")
	assert.NoError(t, resource.ValidateDescription(got))

	// One word with no space to cut at is still cut under the cap.
	noSpace := derivedDescription(strings.Repeat("x", 5000))
	assert.LessOrEqual(t, utf8.RuneCountInString(noSpace), derivedDescriptionMax)
	assert.True(t, strings.HasSuffix(noSpace, queryShortened))

	// Multi-byte runes are counted as characters, never split.
	wide := derivedDescription(strings.Repeat("é ", 3000))
	assert.True(t, utf8.ValidString(wide))
	assert.LessOrEqual(t, utf8.RuneCountInString(wide), derivedDescriptionMax)
}

// A caller's own description is passed through untouched, however long, so the
// library's own check refuses it naming description.
func TestExportDestinationKeepsTheCallersDescription(t *testing.T) {
	desc := strings.Repeat("d", 2500)
	dest := exportDestinationOf(exportInput{SQL: "SELECT 1", Description: desc, Resource: salesDestination()})
	assert.Equal(t, desc, dest.Description)
	err := resource.ValidateDescription(dest.Description)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "description")
		assert.Contains(t, err.Error(), "2000")
	}
}
