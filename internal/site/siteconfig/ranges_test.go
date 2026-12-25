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
		"Most files in a release can be from 1 to 1,000,000.":                {MaxFiles: 1_000_001},
		"Most pages when a website is copied can be from 1 to 100,000.":      {CrawlMaxPages: -1},
		"Largest file can be from 1 byte to 1 TB.":                           {MaxFileBytes: 1<<40 + 1},
		"Largest release can be from 1 byte to 10 TB.":                       {MaxReleaseBytes: 11 << 40},
		"Largest copy of a website can be from 1 byte to 10 TB.":             {CrawlMaxBytes: 11 << 40},
		"Releases to keep can be from 1 to 100,000.":                         {ReleasesKeep: n(100_001)},
		"Keep the figures of each minute for can be from 1 hour to 30 days.": {TrafficMinuteHours: n(721)},
		"Keep the figures of each hour for can be from 1 day to 3,650 days.": {TrafficHourDays: n(-2)},
		"There can be at most 50 private address ranges.":                    {IdentityPrivateCIDRs: make([]string, 51)},
	} {
		assert.Equal(t, want, s.Refused(portal))
	}
	assert.Equal(t, HoldsPortal, Settings{PagesDomain: portal}.Refused(portal))
	assert.Empty(t, Settings{PagesDomain: "le.com"}.Refused(portal), "an ending that is no parent domain")
}
