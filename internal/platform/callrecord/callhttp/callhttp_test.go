package callhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
)

func TestFilterFromQuery(t *testing.T) {
	t.Parallel()

	q := url.Values{
		"kind":       {"sql"},
		"connection": {"acme-warehouse"},
		"outcome":    {"satisfied"},
		"target":     {"urn:li:dataset:(urn:li:dataPlatform:trino,sales.orders,PROD)"},
		"session_id": {"dps_abc"},
		"q":          {"revenue"},
		"queue":      {"promotable"},
		// The caller is deliberately not a query parameter: each surface
		// assigns it, so a hand-written one must not widen a listing.
		"user_id": {"someone-else"},
	}
	f := FilterFromQuery(q)

	if f.UserID != "" {
		t.Errorf("UserID = %q, want empty: the shared parser must never read the caller", f.UserID)
	}
	if f.Kind != callrecord.KindSQL || f.Connection != "acme-warehouse" || f.Outcome != callrecord.OutcomeSatisfied {
		t.Errorf("facets not parsed: %+v", f)
	}
	if f.SessionID != "dps_abc" || f.Search != "revenue" || !f.PromotableOnly {
		t.Errorf("facets not parsed: %+v", f)
	}
	if f.Limit != callrecord.DefaultPerPage {
		t.Errorf("Limit = %d, want the default %d", f.Limit, callrecord.DefaultPerPage)
	}
}

func TestFilterFromQueryDropsUnknownValues(t *testing.T) {
	t.Parallel()

	f := FilterFromQuery(url.Values{"kind": {"graphql"}, "outcome": {"promoted"}})
	// An unknown facet value is absent rather than passed through: a typo
	// should show the unfiltered list, not an empty one that reads as an
	// answer.
	if f.Kind != "" || f.Outcome != "" {
		t.Errorf("unknown facet values must be dropped, got %+v", f)
	}
}

func TestWriteActionError_NamesWhoDecided(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	if !WriteActionError(w, fmt.Errorf("x: %w", &callrecord.DecidedError{Review: callrecord.ReviewDeclined, By: "sam@example.com", At: time.Unix(10, 0)})) || w.Code != 409 {
		t.Fatalf("status %d", w.Code)
	}
	var got Decided
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.DecidedBy != "sam@example.com" || got.DecidedAt == nil || got.Review != callrecord.ReviewDeclined {
		t.Errorf("body %s", w.Body)
	}
	for err, want := range map[error]int{callrecord.ErrNotFound: 404, callrecord.ErrNoteTooLong: 400, callrecord.ErrNotPublished: 409, callrecord.ErrNoPromotionTarget: 409, errors.New("x"): 500} {
		w := httptest.NewRecorder()
		if !WriteActionError(w, err) || w.Code != want {
			t.Errorf("%v answered %d, want %d", err, w.Code, want)
		}
	}
	if WriteActionError(w, nil) {
		t.Error("no error is not answered")
	}
}
