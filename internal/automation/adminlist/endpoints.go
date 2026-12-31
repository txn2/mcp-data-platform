package adminlist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/period"
)

// Endpoint is one address where an automation answers, with its numbers.
type Endpoint struct {
	ID string `json:"id" example:"5b1c4e2a-7d0f-4a63-9d5e-1f2a3b4c5d6e"`
	// Name is the last part of the address, and URL the whole of it.
	Name       string     `json:"name" example:"holiday-hours"`
	URL        string     `json:"url" example:"https://portal.example.com/endpoints/holiday-hours"`
	Form       bool       `json:"form"`
	Automation Automation `json:"automation"`
	Enabled    bool       `json:"enabled"`
	// Access is who can call it: authenticated (the personas and API keys in
	// callers, and administrators), public (anyone), bot_check (anyone who
	// passes the check bot_check names) or application (people signed in to
	// the application).
	Access   string   `json:"access" example:"authenticated" enums:"authenticated,public,bot_check,application"`
	Callers  []string `json:"callers" example:"persona:analyst,api_key:Supplier sync"`
	BotCheck string   `json:"bot_check,omitempty" example:"default"`
	Methods  []string `json:"methods" example:"GET,POST"`
	Traffic
}

// Traffic is the requests of a time.
type Traffic struct {
	Requests int64 `json:"requests" example:"1840"`
	// Failed is the requests the automation broke on, Mistakes those it
	// answered with an error for the caller, and Refused those turned away
	// before it started, which are not among Requests.
	Failed   int64 `json:"failed" example:"3"`
	Mistakes int64 `json:"mistakes" example:"120"`
	Refused  int64 `json:"refused" example:"12"`
	// HalfMS and MostMS are the times half and 95 of 100 requests were answered
	// within; absent without a request.
	HalfMS *int64     `json:"half_ms,omitempty" example:"80"`
	MostMS *int64     `json:"most_ms,omitempty" example:"210"`
	LastAt *time.Time `json:"last_at,omitempty"`
}

// EndpointList is a page of endpoints with their numbers over a time.
type EndpointList struct {
	period.Period
	Items []Endpoint `json:"items"`
	listquery.Counts
}

// endpoints answers a page of all endpoints.
//
// @Summary      List the endpoints with their requests
// @Description  For administrators: a page of all endpoints with their numbers over at (24h, the default, or 7d). q searches the address, the automation, its owner and who can call it. Filters, each repeatable: f.show (public, failures, off), f.access (authenticated, public, bot_check, application), f.state (on, off), f.owner (an address), f.requests (all_failed, some_failed, none_failed, none, refused), f.method. sort: name (the order without one), access, requests, failed, refused, automation, state, most_ms, last, owner, with - for descending. Turn several off or on with POST /portal/handlers/bulk and their ids.
// @Tags         Endpoints
// @Produce      json
// @Param        at        query  string  false  "24h or 7d"
// @Param        tz        query  string  false  "Time zone of the days"
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as -requests"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  EndpointList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/script-endpoints/list [get]
func (a *api) endpoints(w http.ResponseWriter, r *http.Request) {
	at, err := period.Read(r, "24h", a.Now(), "24h", "7d")
	if err != nil {
		answer(w, r, "endpoints", nil, err)
		return
	}
	req, err := listquery.Read(withoutTime(r), endpointColumns.Fields())
	if err != nil {
		answer(w, r, "endpoints", nil, err)
		return
	}
	all, err := a.allEndpoints(r.Context(), at)
	out := &EndpointList{Period: at}
	out.Items, out.Counts = endpointColumns.Of(all, req)
	answer(w, r, "endpoints", out, err)
}

// withoutTime is r without the time of the numbers, which is no filter of the
// list.
func withoutTime(r *http.Request) *http.Request {
	out := r.Clone(r.Context())
	q := out.URL.Query()
	q.Del(period.Param)
	out.URL.RawQuery = q.Encode()
	return out
}

// accessWords is who can call an endpoint as people search for it.
var accessWords = map[string]string{
	epbinding.AuthAuthenticated: "Signed in or with an API key", epbinding.AuthPublic: "Anyone, without a check, open to everyone",
	epbinding.AuthBotCheck: "Anyone, after a bot check", epbinding.AuthApplication: "Signed in to the application",
}

var accessOrder = map[string]int{epbinding.AuthPublic: 0, epbinding.AuthBotCheck: 1, epbinding.AuthApplication: 2, epbinding.AuthAuthenticated: 3}

var endpointColumns = listquery.Memory[Endpoint]{
	Text: func(e Endpoint) []string {
		return append([]string{epbinding.PathPrefix + e.Name, accessWords[e.Access], e.BotCheck, strings.Join(e.Callers, "\n")}, e.Automation.names()...)
	},
	Owners: func(e Endpoint) []listquery.Owner { return e.Automation.owners() },
	Name:   func(e Endpoint) []string { return []string{e.Name} },
	Filters: map[string]func(Endpoint) []string{
		"show": func(e Endpoint) []string {
			var out []string
			if e.Access == epbinding.AuthPublic {
				out = append(out, "public")
			}
			if e.Failed > 0 {
				out = append(out, "failures")
			}
			if !e.Enabled {
				out = append(out, "off")
			}
			return out
		},
		"access":   func(e Endpoint) []string { return []string{e.Access} },
		fieldState: func(e Endpoint) []string { return []string{e.state()} },
		fieldOwner: func(e Endpoint) []string { return e.Automation.ownerKey() },
		"requests": Endpoint.went,
		"method":   func(e Endpoint) []string { return e.Methods },
	},
	Sorts: map[string]func(x, y Endpoint) int{
		"name":          func(x, y Endpoint) int { return strings.Compare(x.Name, y.Name) },
		"access":        func(x, y Endpoint) int { return cmp.Compare(accessOrder[x.Access], accessOrder[y.Access]) },
		"requests":      func(x, y Endpoint) int { return cmp.Compare(x.Requests, y.Requests) },
		"failed":        func(x, y Endpoint) int { return cmp.Compare(x.Failed, y.Failed) },
		"refused":       func(x, y Endpoint) int { return cmp.Compare(x.Refused, y.Refused) },
		fieldAutomation: func(x, y Endpoint) int { return byText(x.Automation.title(), y.Automation.title()) },
		fieldState:      func(x, y Endpoint) int { return strings.Compare(x.state(), y.state()) },
		"most_ms":       func(x, y Endpoint) int { return cmp.Compare(orZero(x.MostMS), orZero(y.MostMS)) },
		"last":          func(x, y Endpoint) int { return x.last().Compare(y.last()) },
		fieldOwner:      func(x, y Endpoint) int { return byText(x.Automation.ownerShown(), y.Automation.ownerShown()) },
	},
	Default: func(x, y Endpoint) int { return strings.Compare(x.Name, y.Name) },
}

func (e Endpoint) state() string {
	if e.Enabled {
		return StateOn
	}
	return StateOff
}

// went is how its requests went, for the filter.
func (e Endpoint) went() []string {
	out := []string{"none"}
	switch {
	case e.Requests == 0:
	case e.Failed == e.Requests:
		out[0] = "all_failed"
	case e.Failed > 0:
		out[0] = "some_failed"
	default:
		out[0] = "none_failed"
	}
	if e.Refused > 0 {
		out = append(out, "refused")
	}
	return out
}

func (e Endpoint) last() time.Time {
	if e.LastAt == nil {
		return time.Time{}
	}
	return *e.LastAt
}

func orZero(ms *int64) int64 {
	if ms == nil {
		return 0
	}
	return *ms
}

// The requests of a time, of every endpoint or the one $3 names. created_date
// is what audit_logs is divided by, so naming it leaves the older days unread.
const (
	requestRows = ` FROM audit_logs WHERE event_kind = 'endpoint_request' AND timestamp >= $1 AND timestamp < $2
		AND created_date >= ($1::timestamptz AT TIME ZONE 'UTC')::date AND created_date <= ($2::timestamptz AT TIME ZONE 'UTC')::date
		AND ($3 = '' OR tool_name = 'endpoint:' || $3)`

	// mistake is a request the automation answered with an error for the
	// caller; an answer of 500 or more it sends on purpose is an answer.
	mistake = `success AND left(parameters->>'status', 1) = '4'`

	trafficStmt = `SELECT substr(tool_name, 10), COUNT(*), COUNT(*) FILTER (WHERE NOT success), COUNT(*) FILTER (WHERE ` + mistake + `),
		COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms), 0)::bigint,
		COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms), 0)::bigint, MAX(timestamp)` + requestRows + ` GROUP BY 1`

	refusedStmt = `SELECT e.name, SUM(r.count) FROM script_endpoint_refusals r JOIN script_endpoints e ON e.id = r.endpoint_id
		WHERE r.hour >= date_trunc('hour', $1::timestamptz) AND r.hour < $2 AND ($3 = '' OR e.name = $3) GROUP BY 1`
)

// traffic is the requests between two times by the name of the endpoint.
func (a *api) traffic(ctx context.Context, from, to time.Time, name string) (map[string]Traffic, error) {
	out, refused := map[string]Traffic{}, map[string]int64{}
	g, ctx := errgroup.WithContext(ctx)
	args := []any{from, to, name}
	g.Go(func() error {
		return eachrow.Do(ctx, a.DB, eachrow.Query{What: "the requests", SQL: trafficStmt, Args: args}, func(rows *sql.Rows) error {
			var t Traffic
			var of string
			var half, most int64
			var last time.Time
			if err := rows.Scan(&of, &t.Requests, &t.Failed, &t.Mistakes, &half, &most, &last); err != nil {
				return fmt.Errorf("an endpoint's requests: %w", err)
			}
			last = last.UTC()
			t.HalfMS, t.MostMS, t.LastAt = &half, &most, &last
			out[of] = t
			return nil
		})
	})
	g.Go(func() error {
		return eachrow.Do(ctx, a.DB, eachrow.Query{What: refusedRequests, SQL: refusedStmt, Args: args}, func(rows *sql.Rows) error {
			var of string
			var n int64
			if err := rows.Scan(&of, &n); err != nil {
				return fmt.Errorf("an endpoint's refused requests: %w", err)
			}
			refused[of] = n
			return nil
		})
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("counting requests: %w", err)
	}
	for of, n := range refused {
		t := out[of]
		t.Refused = n
		out[of] = t
	}
	return out, nil
}

const endpointsStmt = `SELECT e.id::text, e.name, e.path, s.is_form, s.id::text, s.name, s.display_name, s.owner_email,
	       COALESCE((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email)), ''),
	       e.enabled, e.auth_mode, e.callers, COALESCE(e.bot_check, ''), e.methods
	  FROM script_endpoints e JOIN scripts s ON s.id = e.script_id WHERE $1 = '' OR e.name = $1 ORDER BY e.name`

func (a *api) allEndpoints(ctx context.Context, at period.Period) ([]Endpoint, error) {
	all, traffic := []Endpoint{}, map[string]Traffic{}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { all, err = a.bound(gctx, ""); return err })
	g.Go(func() (err error) { traffic, err = a.traffic(gctx, at.From, at.To, ""); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the endpoints: %w", err)
	}
	for i := range all {
		all[i].Traffic = traffic[all[i].Name]
	}
	return all, nil
}

// bound is every endpoint, or the one with a name.
func (a *api) bound(ctx context.Context, name string) ([]Endpoint, error) {
	all := []Endpoint{}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the endpoints", SQL: endpointsStmt, Args: []any{name}}, func(rows *sql.Rows) error {
		var e Endpoint
		var path string
		au := &e.Automation
		if err := rows.Scan(&e.ID, &e.Name, &path, &e.Form, &au.ID, &au.Name, &au.DisplayName, &au.Owner, &au.ownerName,
			&e.Enabled, &e.Access, pq.Array(&e.Callers), &e.BotCheck, pq.Array(&e.Methods)); err != nil {
			return fmt.Errorf("an endpoint: %w", err)
		}
		e.URL = a.BaseURL + epbinding.PathPrefix + e.Name + path
		e.Callers, e.Methods = append([]string{}, e.Callers...), append([]string{}, e.Methods...)
		all = append(all, e)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing: %w", err)
	}
	return all, nil
}

// Candidate is an automation that can get an address, or why it cannot.
type Candidate struct {
	Automation
	CanAnswer bool `json:"can_answer"`
	// Reason is why it cannot.
	Reason    string `json:"reason,omitempty" example:"Its code cannot answer requests"`
	Form      bool   `json:"form"`
	Endpoints int    `json:"endpoints" example:"1"`
}

// CandidateList is a page of automations for a new endpoint.
type CandidateList struct {
	Items []Candidate `json:"items"`
	listquery.Counts
}

var candidateColumns = listquery.Memory[Candidate]{
	Text:   func(c Candidate) []string { return c.names() },
	Owners: func(c Candidate) []listquery.Owner { return c.owners() },
	Name:   func(c Candidate) []string { return c.names() },
	Default: func(x, y Candidate) int {
		first := func(c Candidate) int {
			if c.CanAnswer {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(first(x), first(y)), byText(x.title(), y.title()), strings.Compare(x.ID, y.ID))
	},
}

// candidates answers the automations a new endpoint can be for.
//
// @Summary      List the automations a new endpoint can be for
// @Description  For administrators: all automations, those that can answer requests first, and why the others cannot. q searches the names and the owner.
// @Tags         Endpoints
// @Produce      json
// @Param        q         query  string  false  "Search words"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  CandidateList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/script-endpoints/automations [get]
func (a *api) candidates(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, candidateColumns.Fields())
	if err != nil {
		answer(w, r, "automations", nil, err)
		return
	}
	var all []Candidate
	// Only code that names one of the functions is read as code.
	err = eachrow.Do(r.Context(), a.DB, eachrow.Query{What: "the automations", SQL: `SELECT s.id::text, s.name, s.display_name, s.owner_email,
		       COALESCE((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email)), ''),
		       s.library, s.is_form, (SELECT COUNT(*) FROM script_endpoints e WHERE e.script_id = s.id),
		       CASE WHEN s.source_code ~ 'def\s+(handle|form_spec)\s*\(' THEN s.source_code ELSE '' END FROM scripts s`}, func(rows *sql.Rows) error {
		var c Candidate
		var library bool
		var source string
		if err := rows.Scan(&c.ID, &c.Name, &c.DisplayName, &c.Owner, &c.ownerName, &library, &c.Form, &c.Endpoints, &source); err != nil {
			return fmt.Errorf("an automation: %w", err)
		}
		switch {
		case library:
			c.Reason = "Libraries have no address"
		case source == "" || epbinding.Callable(source) != nil:
			c.Reason = "Its code cannot answer requests"
		default:
			c.CanAnswer = true
		}
		all = append(all, c)
		return nil
	})
	out := &CandidateList{}
	out.Items, out.Counts = candidateColumns.Of(slices.Clip(all), req)
	answer(w, r, "automations", out, err)
}
