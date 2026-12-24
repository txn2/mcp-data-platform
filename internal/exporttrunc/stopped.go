package exporttrunc

import (
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/timeoutcap"
)

// Stopped says which limit stopped an export's query and what changes it
// (#3565): limit is the timeout the query ran under, asked the timeout_seconds
// the call named, zero for none, and most the longest the deployment allows.
func Stopped(limit time.Duration, asked int, most time.Duration) string {
	owner := "this deployment's default for an export (portal.export.default_timeout)"
	if asked > 0 {
		owner = "this call's timeout_seconds"
	}
	text := fmt.Sprintf("The query was stopped after %s, %s.", inSeconds(limit), owner)
	if limit >= most {
		return text + " No export on this deployment may run longer (portal.export.max_timeout), so the query must do less: " +
			"filter it, or export one range at a time."
	}
	return text + fmt.Sprintf(" Pass a longer timeout_seconds, up to %d on this deployment (portal.export.max_timeout), "+
		"or make the query do less.", timeoutcap.WholeSeconds(most))
}

// inSeconds is d in whole seconds, as timeout_seconds is given.
func inSeconds(d time.Duration) string {
	if n := timeoutcap.WholeSeconds(d); n != 1 {
		return fmt.Sprintf("%d seconds", n)
	}
	return "1 second"
}
