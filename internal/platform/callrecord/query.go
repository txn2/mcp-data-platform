package callrecord

const (
	// DefaultPerPage is the page size when the caller states none.
	DefaultPerPage = 25
	// MaxPerPage caps a caller-stated page size. Each row derives its outcome
	// from what cites it, so an uncapped page is an uncapped query.
	MaxPerPage = 200
)

// ClampPerPage bounds a requested page size into [1, MaxPerPage].
func ClampPerPage(limit int) int {
	switch {
	case limit <= 0:
		return DefaultPerPage
	case limit > MaxPerPage:
		return MaxPerPage
	default:
		return limit
	}
}
