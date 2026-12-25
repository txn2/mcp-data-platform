package regrecord

// Filter narrows a cross-source listing.
type Filter struct {
	// AllConnections lifts the connection boundary, which is what an
	// administrator gets.
	//
	// It is a flag rather than a nil Connections slice because the two states
	// it separates are opposites and both are reachable: a persona granted no
	// connection reaches nothing, and an administrator reaches everything.
	// Reading one as the other would either hide every table from an operator
	// or show every table to a persona that may query none of them.
	AllConnections bool
	// Connections is what the caller may see when AllConnections is not set.
	Connections []string
	// SourceKind limits the listing to KindResource or KindAsset. Empty spans
	// both, which is the point of the listing.
	SourceKind string
	// SourceID limits the listing to the registrations of one source; it is
	// read with SourceKind.
	SourceID string
	// Persona limits the listing to tables registered under a persona, which
	// is the prefix every such table's name carries (#2136).
	Persona string
	// Query matches the qualified name -- catalog, schema and table -- without
	// regard to case.
	Query string
	// Limit and Offset page the result. A Limit at or below zero takes
	// DefaultListLimit, and one above MaxListLimit takes that: the caller of a
	// listing does not get to ask for the whole table.
	Limit  int
	Offset int
}

// The bounds a listing page is served within.
const (
	// DefaultListLimit is the page size a caller who names none gets.
	DefaultListLimit = 50
	// MaxListLimit is the largest page the store will build, whatever was
	// asked for.
	MaxListLimit = 200
)

// EffectiveLimit is the page size a filter resolves to.
func (f Filter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultListLimit
	}
	if f.Limit > MaxListLimit {
		return MaxListLimit
	}
	return f.Limit
}
