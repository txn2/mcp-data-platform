package toolhelp

import (
	"sync"

	"github.com/txn2/mcp-data-platform/internal/retiredcall"
)

// retired holds the parameters a tool no longer takes, keyed by tool and
// parameter, each with the sentence that says what replaced it (#2891). A
// removed parameter is refused by the tool's closed schema like any unknown
// one; the refusal names the replacement rather than the closest accepted
// name, which for a removed parameter is never what the caller meant.
var retired sync.Map

// retiredKey is the map key for one tool's parameter.
func retiredKey(tool, param string) string { return tool + "\x00" + param }

// RetireParameter records that tool no longer takes param, and what a call
// does instead: the refusal of a call sending it says "<tool> no longer takes
// <param>: <instead>." The tool registers it beside its schema.
func RetireParameter(tool, param, instead string) {
	retired.Store(retiredKey(tool, param), instead)
}

// retiredInstead is what replaced tool's param, "" when it was never retired.
func retiredInstead(tool, param string) string {
	if instead := retiredcall.Parameter(tool, param); instead != "" {
		return instead
	}
	v, ok := retired.Load(retiredKey(tool, param))
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}
