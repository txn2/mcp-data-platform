package conncallsapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/conncalls"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
)

// Choice is which calls a handler that is not saved yet would work on.
type Choice struct {
	// Operations are operation ids, tool names or "METHOD path" patterns; none
	// is every call.
	Operations []string `json:"operations" example:"createRefund"`
	// Personas and Users are who it applies to; both empty is everyone.
	Personas   []string                `json:"personas" example:"analyst"`
	Users      []string                `json:"users" example:"dana@example.com"`
	Conditions []callhandler.Condition `json:"conditions"`
}

// Fit is how many of the calls that were made a handler would have worked on.
type Fit struct {
	Fits   int `json:"fits" example:"312"`
	People int `json:"people" example:"8"`
	// NotKnown are calls that may fit: the connection keeps no values of its
	// calls, or they were too large to read, and the choice asks for a value.
	NotKnown int `json:"not_known" example:"0"`
	// Operations are the operations of the calls that fit, the most called
	// first, at most ten.
	Operations []Count `json:"operations"`
	Looked
}

// Count is an operation with its calls.
type Count struct {
	Operation string `json:"operation" example:"createRefund"`
	Calls     int    `json:"calls" example:"86"`
}

const operationsNamed = 10

// fit handles POST /api/v1/admin/connections/{kind}/{name}/calls/fit.
//
// @Summary      Count the calls a handler would work on
// @Description  How many calls of the last days a choice of operations, people and conditions fits, before a handler is saved with it (#3463). Nothing is run and nothing is stored. Calls of a connection that keeps no values are counted apart when the choice has conditions.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        kind  path   string  true   "Kind of the connection"
// @Param        name  path   string  true   "Name of the connection"
// @Param        days  query  int     false  "Days back, 7 without it, at most 90"
// @Param        body  body   Choice  true   "The choice"
// @Success      200  {object}  Fit
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/calls/fit [post]
func (a *api) fit(w http.ResponseWriter, r *http.Request) {
	var in Choice
	if err := httpjson.DecodeBody(w, r, &in, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The filter is not valid JSON.")
		return
	}
	days, err := daysOf(r, fitDays)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	if a.Shapes == nil {
		httpjson.WriteError(w, http.StatusConflict, noHandlers)
		return
	}
	h := callhandler.Handler{
		Kind: callhandler.KindWatch, Connection: "*", Operations: in.Operations, Personas: in.Personas, Users: in.Users,
		Conditions: in.Conditions, Enabled: true,
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": "+callhandler.ErrInvalid.Error()))
		return
	}
	n := newTally(h)
	connection := a.connection(r)
	looked, err := a.each(r, days, func(ctx context.Context, c conncalls.Call) { n.add(a.shape(ctx, connection, c), c.Whole) })
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, n.answer(looked))
}

const noHandlers = "Handlers are not available: the portal has no database, or approvals are not set up."

// tally counts the calls a handler fits.
type tally struct {
	whole, anyValue callhandler.Handler
	people          map[string]bool
	ops             map[string]int
	out             Fit
}

func newTally(h callhandler.Handler) *tally {
	loose := h
	loose.Conditions = nil
	return &tally{whole: h, anyValue: loose, people: map[string]bool{}, ops: map[string]int{}}
}

func (t *tally) add(c *callhandler.Call, valuesKnown bool) {
	if !valuesKnown && len(t.whole.Conditions) > 0 {
		if t.anyValue.Matches(c) {
			t.out.NotKnown++
		}
		return
	}
	if !t.whole.Matches(c) {
		return
	}
	t.out.Fits++
	t.ops[c.Operation]++
	if c.User != "" {
		t.people[strings.ToLower(c.User)] = true
	}
}

func (t *tally) answer(looked Looked) Fit {
	out := t.out
	out.People, out.Looked, out.Operations = len(t.people), looked, make([]Count, 0, len(t.ops))
	for name, n := range t.ops {
		out.Operations = append(out.Operations, Count{Operation: name, Calls: n})
	}
	slices.SortFunc(out.Operations, func(x, y Count) int {
		return cmp.Or(cmp.Compare(y.Calls, x.Calls), cmp.Compare(x.Operation, y.Operation))
	})
	out.Operations = out.Operations[:min(len(out.Operations), operationsNamed)]
	return out
}
