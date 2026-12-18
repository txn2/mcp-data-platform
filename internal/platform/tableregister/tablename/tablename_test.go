package tablename

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlugify(t *testing.T) {
	tests := []struct{ in, want string }{
		{"vendor-keys.csv", "vendor_keys"},
		{"Q3 Revenue.CSV", "q3_revenue"},
		{"  spaced  out  ", "spaced_out"},
		{"2026-report", "t_2026_report"},
		{"...", ""},
		{"", ""},
		{".hidden", ".hidden"[1:]}, // the leading dot is not an extension
		{strings.Repeat("a", 200), strings.Repeat("a", maxTableNameLength)},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, Slugify(tt.in), "input %q", tt.in)
	}
}

// TestPrefixed pins that the prefix is applied once. A person who
// names their table after their own persona should not get analyst_analyst_x.
func TestPrefixed(t *testing.T) {
	assert.Equal(t, "analyst_vendors", Prefixed("analyst", "vendors"))
	assert.Equal(t, "analyst_vendors", Prefixed("analyst", "analyst_vendors"))
	assert.Equal(t, "vendors", Prefixed("", "vendors"),
		"a caller with no persona gets the bare slug rather than a leading underscore")
	assert.Equal(t, "data_engineer_vendors", Prefixed("data-engineer", "vendors"))
}
