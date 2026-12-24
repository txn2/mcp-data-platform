package thumbdue

import "fmt"

// How a statement over the due rows tests their types without matching each row
// with every pattern a drawable type is written by (#3564).

// dueTypes names the common table DueTypes defines.
const dueTypes = "due_types"

// maxDueType is how much of a type the due sets are indexed and read by
// (migration 000343): an index entry has a size limit, and nothing longer is a
// media type.
const maxDueType = 255

// DueTypes opens a statement with the distinct types among the due rows of
// the table, for TypeIs and TypeKnown to read. Each is one probe of the index
// on the due rows' types, so naming them does not read the due set: the due set
// is most of the table after a large import (#3564).
func (t Table) DueTypes(typeCol string) string {
	return fmt.Sprintf(`WITH RECURSIVE %[1]s_walk(t) AS (
			(SELECT left(%[3]s, %[4]d) FROM %[2]s WHERE thumbnail_due_at IS NOT NULL ORDER BY 1 LIMIT 1)
			UNION ALL
			SELECT (SELECT left(%[3]s, %[4]d) FROM %[2]s
			        WHERE thumbnail_due_at IS NOT NULL AND left(%[3]s, %[4]d) > w.t ORDER BY 1 LIMIT 1)
			FROM %[1]s_walk w WHERE w.t IS NOT NULL
		), %[1]s AS (SELECT t FROM %[1]s_walk WHERE t IS NOT NULL)
		`, dueTypes, t, typeCol, maxDueType)
}

// TypeIs is a predicate that a due row's type, in typeCol, matches one of the
// patterns bound at placeholder (a thumbtypes.TypeTest), in a statement DueTypes
// opens: each type among the due rows is matched with the patterns once, and a
// row is tested by equality. Matching every row with every pattern took 22 s
// over 190,000 due files (#3564).
//
// It is false for a type that came due after the statement's snapshot, so what
// takes rows OUT of the due set for failing it asks TypeKnown too.
func TypeIs(typeCol, placeholder string) string {
	return fmt.Sprintf("left(%s, %d) = ANY(ARRAY(SELECT t FROM %s WHERE t ILIKE ANY(%s)))", typeCol, maxDueType, dueTypes, placeholder)
}

// TypeKnown is whether TypeIs can answer for the row: its type is one the
// statement read. A row whose type changed while the statement waited for
// it is not, and is left for the next one.
func TypeKnown(typeCol string) string {
	return fmt.Sprintf("left(%s, %d) = ANY(ARRAY(SELECT t FROM %s))", typeCol, maxDueType, dueTypes)
}
