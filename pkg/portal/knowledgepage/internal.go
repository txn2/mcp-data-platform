// Package knowledgepage is the store and ranked-search backend for canonical
// business/domain knowledge pages (#633): org-shared markdown documents stored
// inline in Postgres so their content is vector- and full-text searchable. It is
// a sibling of the portal package (not part of it) so the portal package stays
// within its size budget; the portal REST handler and the unified-search
// provider consume this package's Store and Searcher.
package knowledgepage

import sq "github.com/Masterminds/squirrel"

// psq is the PostgreSQL statement builder with dollar placeholders, mirroring
// pkg/portal so this subpackage does not depend on portal-internal state.
var psq = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// Search result limits, mirroring pkg/portal so every ranked surface clamps the
// same way. DefaultSearchLimit is the top-K when the caller does not specify
// one; MaxHonoredLimit bounds an explicit request.
const (
	DefaultSearchLimit = 20
	// MaxHonoredLimit is the largest limit the store honors. A larger request is
	// NOT clamped down to it — it falls back to DefaultSearchLimit — so a caller
	// that offers its own page-window parameter must bound it by this value, or
	// asking for more will return fewer.
	MaxHonoredLimit = 100
)

// clampSearchLimit clamps a requested limit into [1, MaxHonoredLimit], defaulting
// an unset or out-of-range value to DefaultSearchLimit.
func clampSearchLimit(limit int) int {
	if limit <= 0 || limit > MaxHonoredLimit {
		return DefaultSearchLimit
	}
	return limit
}
