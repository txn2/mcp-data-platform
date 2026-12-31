// Package callhttp reads a request for the call catalog and answers a refused
// decision about a record.
//
// The call catalog is served twice: once to an operator over every record, and
// once to a user over their own. The query-string vocabulary those two surfaces
// accept is one vocabulary, parsed here, so a facet cannot come to mean one
// thing on the admin route and another on the portal route.
//
// One parameter is deliberately absent: the caller. Who a listing is scoped to
// is the whole difference between the two surfaces, so each sets Filter.UserID
// itself, and neither can acquire the other's reach by accident.
package callhttp

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
)

// FilterFromQuery reads the query string into a call filter, leaving UserID for
// the caller to set. An unparseable or unknown value is treated as absent
// rather than as an error: the failure mode of a bad filter is an unfiltered or
// empty page, never a 400 the UI has to model.
func FilterFromQuery(q url.Values) callrecord.Filter {
	f := callrecord.Filter{
		Kind:           kindOrEmpty(q.Get("kind")),
		Connection:     q.Get("connection"),
		Target:         q.Get("target"),
		SessionID:      q.Get("session_id"),
		Search:         q.Get("q"),
		PromotableOnly: q.Get("queue") == "promotable",
	}
	if outcome := q.Get("outcome"); callrecord.ValidOutcome(outcome) {
		f.Outcome = outcome
	}
	f.Limit = callrecord.ClampPerPage(httpjson.ParseLimit(q))
	f.Offset = httpjson.ParsePageOffset(q, f.Limit)
	return f
}

// kindOrEmpty keeps a stated kind only when it names one. An unknown kind is
// dropped rather than passed through as a value nothing matches, so a typo
// shows the unfiltered list instead of an empty one that looks like an answer.
func kindOrEmpty(kind string) string {
	if kind == callrecord.KindSQL || kind == callrecord.KindAPI {
		return kind
	}
	return ""
}

// Decided is the answer to a decision that came second: the error, and who
// decided first.
type Decided struct {
	httpjson.ProblemDetail
	Review    string     `json:"review,omitempty" example:"declined"`
	DecidedBy string     `json:"decided_by,omitempty" example:"dana@example.com"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// refusals are the errors that refuse a decision in their own words.
var refusals = []struct {
	why    error
	status int
}{
	{callrecord.ErrNotYours, http.StatusForbidden},
	{callrecord.ErrBeyondReach, http.StatusForbidden},
	{callrecord.ErrNoteTooLong, http.StatusBadRequest},
	{callrecord.ErrNotDescribed, http.StatusConflict},
	{callrecord.ErrNotPublished, http.StatusConflict},
	{callrecord.ErrNotDeclined, http.StatusConflict},
	{callrecord.ErrNotPromotable, http.StatusConflict},
	{callrecord.ErrNoPromotionTarget, http.StatusConflict},
}

// WriteActionError answers a decision that was refused or failed, and reports
// whether it did. A record in another state is a conflict: nothing about the
// request was wrong.
func WriteActionError(w http.ResponseWriter, err error) bool {
	var decided *callrecord.DecidedError
	switch {
	case err == nil:
		return false
	case errors.As(err, &decided):
		body := Decided{ProblemDetail: httpjson.Problem(http.StatusConflict, decided.Error()), Review: decided.Review, DecidedBy: decided.By}
		if !decided.At.IsZero() {
			body.DecidedAt = &decided.At
		}
		httpjson.WriteProblem(w, http.StatusConflict, body)
	case errors.Is(err, callrecord.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "call record not found")
	default:
		for _, refused := range refusals {
			if errors.Is(err, refused.why) {
				httpjson.WriteError(w, refused.status, refused.why.Error())
				return true
			}
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to update call record")
	}
	return true
}
