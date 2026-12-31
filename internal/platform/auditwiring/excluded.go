package auditwiring

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/configwarn"
)

// WarnUnknownExcluded logs each configured name that matches no persona in
// known, which is a name that excludes nothing and says so nowhere: the catalog
// goes on filling with an automated system's traffic while the operator
// believes it is not. A name is compared as the rule compares it, so one the
// rule accepts is never reported as one it does not.
func WarnUnknownExcluded(configured, known []string) {
	defined := callrecord.NewExclusion(known)
	for _, name := range configured {
		if !defined.Configured(name) {
			configwarn.Warn(context.Background(), configwarn.CodeExcludePersonaUnknown, "calls.exclude_personas names an unknown persona; its calls are still cataloged",
				"persona", logsan.SanitizeForLog(name))
		}
	}
}
