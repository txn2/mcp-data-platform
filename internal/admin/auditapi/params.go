package auditapi

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// maxNamedParam bounds how much of an unknown parameter's name the refusal
// repeats.
const maxNamedParam = 64

// eventParams are the query parameters the events list reads; filterParams
// those the filter values read. Both in the order a refusal lists them.
var (
	eventParams = []string{
		colConnection, paramEndTime, colEventKind, "page", "per_page", "search", "session_id", "sort_by", "sort_order",
		colSource, paramStartTime, paramSuccess, colToolName, colToolkitKind, colUserID,
	}
	filterParams = []string{paramEndTime, paramStartTime}
)

// accepts reports whether every parameter of q is one the route reads, and
// answers 400 when one is not (#3069): a misspelled filter that is ignored
// answers with every event, which reads as a result. The refusal names the
// parameter and never repeats its value.
func accepts(w http.ResponseWriter, q url.Values, known []string) bool {
	unknown := ""
	for name := range q {
		if !slices.Contains(known, name) && (unknown == "" || name < unknown) {
			unknown = name
		}
	}
	if _, empty := q[""]; unknown == "" && !empty {
		return true
	}
	if len(unknown) > maxNamedParam {
		unknown = strings.ToValidUTF8(unknown[:maxNamedParam], "")
	}
	reads := "it reads none"
	if len(known) > 0 {
		reads = "it reads " + strings.Join(known, ", ")
	}
	httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("this route does not read the query parameter %q; %s", unknown, reads))
	return false
}
