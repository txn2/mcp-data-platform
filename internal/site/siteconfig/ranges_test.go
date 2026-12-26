package siteconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRefused: each value of the section outside its range is refused by the
// name the page gives it (#3517).
func TestRefused(t *testing.T) {
	n := func(v int) *int { return &v }
	const portal = "portal.example.com"
	for want, s := range map[string]Settings{
		"":          {PagesDomain: "pages.example.net", MaxFiles: 1_000_000, ReleasesKeep: n(100_000), TrafficHourDays: n(3650), TrafficMinuteHours: n(720), MaxFileBytes: 1 << 40},
		HoldsPortal: {PagesDomain: "example.com"},
		"Maximum files per release must be from 1 to 1,000,000.":       {MaxFiles: 1_000_001},
		"Maximum pages per website copy must be from 1 to 100,000.":    {CrawlMaxPages: -1},
		"Maximum file size must be from 1 byte to 1 TB.":               {MaxFileBytes: 1<<40 + 1},
		"Maximum release size must be from 1 byte to 10 TB.":           {MaxReleaseBytes: 11 << 40},
		"Maximum size of a website copy must be from 1 byte to 10 TB.": {CrawlMaxBytes: 11 << 40},
		"Releases to keep must be from 1 to 100,000.":                  {ReleasesKeep: n(100_001)},
		"Keep per-minute data for must be from 1 hour to 30 days.":     {TrafficMinuteHours: n(721)},
		"Keep hourly data for must be from 1 day to 3,650 days.":       {TrafficHourDays: n(-2)},
		"You can add up to 50 private address ranges.":                 {IdentityPrivateCIDRs: make([]string, 51)},
	} {
		assert.Equal(t, want, s.Refused(portal))
	}
	assert.Equal(t, HoldsPortal, Settings{PagesDomain: portal}.Refused(portal))
	assert.Empty(t, Settings{PagesDomain: "le.com"}.Refused(portal), "an ending that is no parent domain")
}
