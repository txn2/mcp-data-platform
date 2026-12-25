// Package listanswer is how the administrators' lists answer a request that
// was refused or failed (#3584).
package listanswer

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Failed answers err: a request the list cannot answer in its own words, and
// anything else as what could not be loaded, with the cause in the log.
func Failed(w http.ResponseWriter, r *http.Request, what string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		if refused.Code != "" {
			httpjson.WriteErrorCode(w, http.StatusBadRequest, refused.Code, refused.Msg)
			return
		}
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	slog.WarnContext(r.Context(), "admin list: reading failed", "what", what, "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "Could not load "+what+". Try again.")
}
