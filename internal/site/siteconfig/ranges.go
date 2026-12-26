package siteconfig

import (
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// The most a value may be saved as in Admin > Settings > Sites (#3517).
const (
	maxFiles        = 1_000_000
	maxCrawlPages   = 100_000
	maxReleasesKept = 100_000
	maxFileBytes    = int64(1) << 40
	maxReleaseBytes = int64(10) << 40
	maxMinuteHours  = 30 * 24
	maxHourDays     = 3650
	maxPrivate      = 50
)

// HoldsPortal refuses a pages domain the portal itself is under.
const HoldsPortal = "The portal uses this domain, so sites could access its sign-in data. Enter a separate domain for sites."

// Refused is why the settings cannot be saved, in the words of the page, or
// empty. 0 is a limit not given, for which the usual one applies. It is asked of
// a save alone: a configuration file or a section saved before may hold more.
func (s Settings) Refused(portalHost string) string {
	if s.PagesDomain != "" && (s.PagesDomain == portalHost || site.SameOrUnder(portalHost, s.PagesDomain)) {
		return HoldsPortal
	}
	for _, f := range []struct {
		name  string
		value int64
		most  int64
		span  string
	}{
		{"Maximum files per release", int64(s.MaxFiles), maxFiles, "1 to 1,000,000"},
		{"Maximum pages per website copy", int64(s.CrawlMaxPages), maxCrawlPages, "1 to 100,000"},
		{"Maximum file size", s.MaxFileBytes, maxFileBytes, "1 byte to 1 TB"},
		{"Maximum release size", s.MaxReleaseBytes, maxReleaseBytes, "1 byte to 10 TB"},
		{"Maximum size of a website copy", s.CrawlMaxBytes, maxReleaseBytes, "1 byte to 10 TB"},
		{"Releases to keep", given(s.ReleasesKeep), maxReleasesKept, "1 to 100,000"},
		{"Keep per-minute data for", given(s.TrafficMinuteHours), maxMinuteHours, "1 hour to 30 days"},
		{"Keep hourly data for", given(s.TrafficHourDays), maxHourDays, "1 day to 3,650 days"},
	} {
		if f.value < 0 || f.value > f.most {
			return fmt.Sprintf("%s must be from %s.", f.name, f.span)
		}
	}
	if len(s.IdentityPrivateCIDRs) > maxPrivate {
		return fmt.Sprintf("You can add up to %d private address ranges.", maxPrivate)
	}
	return ""
}

func given(n *int) int64 {
	if n == nil {
		return 0
	}
	return int64(*n)
}
