// Package bulkroute carries out one action on many items in one request
// (#3584), each through the route that acts on one of them, served in process
// with the caller's own sign-in. So every item is allowed or refused by exactly
// the rule its own route applies, and one that is refused is left as it was.
package bulkroute

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

const (
	// MaxItems is the most items one request acts on.
	MaxItems = 500
	// ReasonHidden is why an item the caller cannot open, or that is not there,
	// was skipped: one sentence for both, so a request that guesses ids learns
	// nothing.
	ReasonHidden = "not found or no access"

	workers   = 8
	maxBody   = 256 << 10
	maxAnswer = 64 << 10
)

// Call is the request to one item's own route.
type Call struct {
	Method, Path string
	// Body is encoded as JSON; nil sends none.
	Body any
	// Lane names what the call changes when only one change of it runs at a
	// time: calls of one lane are made one after another, in their order.
	Lane string `json:"-"`
}

// Action builds the call for one item from the arguments of the request. An
// error refuses the whole request, before anything was done.
type Action func(id string, args json.RawMessage) (Call, error)

// Request is a bulk action.
type Request struct {
	Action string   `json:"action" example:"pause"`
	IDs    []string `json:"ids"`
	// Args are the action's own arguments, the same for every item.
	Args json.RawMessage `json:"args,omitempty" swaggertype:"object"`
}

// Skipped is an item the action was not carried out on.
type Skipped struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Result is what became of each item.
type Result struct {
	Action    string    `json:"action"`
	Requested int       `json:"requested"`
	Applied   []string  `json:"applied"`
	Skipped   []Skipped `json:"skipped"`
}

// Handler answers POST with a Request over the named actions, asking routes,
// the handler that serves the single routes to the same callers.
func Handler(routes http.Handler, actions map[string]Action) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		calls, err := req.calls(actions)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		out := Result{Action: req.Action, Requested: len(req.IDs), Applied: []string{}, Skipped: []Skipped{}}
		for i, reason := range Run(r, routes, calls) {
			if reason == "" {
				out.Applied = append(out.Applied, req.IDs[i])
				continue
			}
			out.Skipped = append(out.Skipped, Skipped{ID: req.IDs[i], Reason: reason})
		}
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}

func (req *Request) calls(actions map[string]Action) ([]Call, error) {
	action, ok := actions[req.Action]
	if !ok {
		names := make([]string, 0, len(actions))
		for name := range actions {
			names = append(names, name)
		}
		slices.Sort(names)
		return nil, fmt.Errorf("unknown action %q: use %s", req.Action, strings.Join(names, ", "))
	}
	req.IDs = distinct(req.IDs)
	if len(req.IDs) == 0 || len(req.IDs) > MaxItems {
		return nil, fmt.Errorf("ids names from 1 to %d items", MaxItems)
	}
	calls := make([]Call, len(req.IDs))
	for i, id := range req.IDs {
		c, err := action(id, req.Args)
		if err != nil {
			return nil, err
		}
		calls[i] = c
	}
	return calls, nil
}

func distinct(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Run makes every call as the caller of r, some beside each other, and answers
// for each why it was refused, or nothing when it was done.
func Run(r *http.Request, routes http.Handler, calls []Call) []string {
	reasons := make([]string, len(calls))
	for i, a := range Ask(r, routes, calls) {
		reasons[i] = Reason(a.Status, a.Body)
	}
	return reasons
}

// Answer is what one item's route answered, its body cut at 64 KB.
type Answer struct {
	Status int
	Body   []byte
}

// Ask is Run for a caller that reads the answers themselves.
func Ask(r *http.Request, routes http.Handler, calls []Call) []Answer {
	answers := make([]Answer, len(calls))
	var wg sync.WaitGroup
	free := make(chan struct{}, workers)
	for _, lane := range lanes(calls) {
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			for _, i := range lane {
				answers[i].Status, answers[i].Body = serve(r, routes, calls[i])
			}
		})
	}
	wg.Wait()
	return answers
}

// lanes groups the calls that wait for each other, by their place; one without
// a lane is alone.
func lanes(calls []Call) [][]int {
	out, at := make([][]int, 0, len(calls)), map[string]int{}
	for i, c := range calls {
		n, known := at[c.Lane]
		if c.Lane != "" && known {
			out[n] = append(out[n], i)
			continue
		}
		at[c.Lane] = len(out)
		out = append(out, []int{i})
	}
	return out
}

// Reason is a refusal in words for the caller, and nothing for a success.
func Reason(status int, answer []byte) string {
	switch {
	case status >= http.StatusOK && status < http.StatusMultipleChoices:
		return ""
	case status == http.StatusNotFound || status == http.StatusGone:
		return ReasonHidden
	}
	// The routes of a file say it in "error", every other one in "detail".
	var p struct{ Detail, Error string }
	if json.Unmarshal(answer, &p) == nil && strings.TrimSpace(p.Detail+p.Error) != "" {
		return cmp.Or(strings.TrimSpace(p.Detail), p.Error)
	}
	return strings.ToLower(http.StatusText(status))
}

// serve asks one route in process. The headers go with it, since a route may
// be behind a sign-in of its own, except those that describe the bulk
// request's body or the version of one thing.
func serve(r *http.Request, routes http.Handler, c Call) (status int, answer []byte) {
	var sent bytes.Buffer
	if c.Body != nil {
		if err := json.NewEncoder(&sent).Encode(c.Body); err != nil {
			return http.StatusInternalServerError, nil
		}
	}
	one, err := http.NewRequestWithContext(context.WithoutCancel(r.Context()), c.Method, c.Path, &sent)
	if err != nil {
		return http.StatusInternalServerError, nil
	}
	one.Header = r.Header.Clone()
	for _, h := range []string{"Content-Length", "Content-Encoding", "Transfer-Encoding", basedon.Header} {
		one.Header.Del(h)
	}
	one.Header.Set("Content-Type", "application/json")
	one.Host, one.RemoteAddr, one.TLS = r.Host, r.RemoteAddr, r.TLS
	rec := &recorder{header: http.Header{}}
	routes.ServeHTTP(rec, one)
	return max(rec.status, http.StatusOK), rec.body.Bytes()
}

// recorder keeps one answer: its status and the start of its body.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

// Header implements http.ResponseWriter.
func (r *recorder) Header() http.Header { return r.header }

// WriteHeader implements http.ResponseWriter: the first status counts.
func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

// Write implements http.ResponseWriter.
func (r *recorder) Write(p []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if room := maxAnswer - r.body.Len(); room > 0 {
		_, _ = r.body.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
