package thumbdue

import (
	"strings"
	"testing"
)

// The statements built on these run against PostgreSQL in the stores' own
// real-database tests. What is held here is that the three parts agree: each
// reads as much of a type as the index does (migration 000343), or a type past
// it would match in one and not in another.
func TestDueTypes_EachPartReadsATypeTheSameWay(t *testing.T) {
	opened := Assets.DueTypes("content_type")
	const read = "left(content_type, 255)"
	if n := strings.Count(opened, read); n != 3 {
		t.Errorf("the due types are read by %s %d times, want 3:\n%s", read, n, opened)
	}
	if strings.Count(opened, "FROM portal_assets") != 2 || !strings.Contains(opened, "due_types AS (") {
		t.Errorf("the statement does not open with the due types of the table:\n%s", opened)
	}
	is, known := TypeIs("content_type", "$3"), TypeKnown("content_type")
	if want := read + " = ANY(ARRAY(SELECT t FROM due_types WHERE t ILIKE ANY($3)))"; is != want {
		t.Errorf("TypeIs = %q, want %q", is, want)
	}
	if want := read + " = ANY(ARRAY(SELECT t FROM due_types))"; known != want {
		t.Errorf("TypeKnown = %q, want %q", known, want)
	}
}
