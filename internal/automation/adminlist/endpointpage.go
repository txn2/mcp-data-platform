package adminlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprefusal"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/period"
)

const (
	// failuresKept is how long failed requests are kept one by one.
	failuresKept = 7 * 24 * time.Hour
	maxMessages  = 100
	maxCallers   = 10
)

// EndpointPage is how one endpoint is doing.
type EndpointPage struct {
	period.Period
	Endpoint Endpoint `json:"endpoint"`
	// Settings are its access and limits.
	Settings epbinding.Binding `json:"settings"`
	// Version is the version of the automation that answers now, and SavedAt
	// when it was saved: a failure last seen in an older one stopped since.
	Version int        `json:"version" example:"8"`
	SavedAt *time.Time `json:"saved_at,omitempty"`
	// Now is the numbers of the time and Before those of the time before.
	Now    Traffic       `json:"now"`
	Before Traffic       `json:"before"`
	Steps  []RequestStep `json:"steps"`
	// Refusals are the reasons requests were refused for, the most frequent
	// first.
	Refusals []Refusal `json:"refusals"`
	// Callers are the ten that sent most requests.
	Callers []CallerShare `json:"callers"`
	// Failures are the messages of the last seven days, whatever the time of
	// the page, the one seen last first, at most 100 of FailureKinds.
	Failures     []FailedWith `json:"failures"`
	FailureKinds int          `json:"failure_kinds" example:"3"`
}

// RequestStep is one bar of the chart. Its parts do not overlap.
type RequestStep struct {
	Start    time.Time `json:"start"`
	Answered int64     `json:"answered" example:"120"`
	Mistakes int64     `json:"mistakes" example:"4"`
	Failed   int64     `json:"failed" example:"1"`
	Refused  int64     `json:"refused" example:"2"`
}

// Refusal is one reason requests were turned away before the automation.
type Refusal struct {
	Reason string `json:"reason" example:"rate_limit" enums:"bot_check,rate_limit,caller_rate_limit,ip_rate_limit,body_limit,credential,caller,origin"`
	Count  int64  `json:"count" example:"12"`
	// Limit is the limit that was passed: requests in a minute, or bytes for
	// body_limit. Absent for the other reasons.
	Limit int `json:"limit,omitempty" example:"600"`
}

// CallerShare is one caller's requests.
type CallerShare struct {
	Caller   string `json:"caller" example:"jane@example.com"`
	Requests int64  `json:"requests" example:"1122"`
}

// FailedWith is the requests that failed with one message.
type FailedWith struct {
	Message string `json:"message" example:"the field \"quantity\" is missing in the request"`
	Line    int    `json:"line,omitempty" example:"18"`
	// Text is the whole message, with where in the code it happened.
	Text    string    `json:"text"`
	Count   int       `json:"count" example:"9"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
	// Version is the newest version it was seen in.
	Version int      `json:"version" example:"7"`
	Methods []string `json:"methods" example:"POST"`
	Status  int      `json:"status" example:"500"`
	// Times are the last ten times.
	Times []time.Time `json:"times"`
}

// endpoint answers how one endpoint is doing.
//
// @Summary      One endpoint in numbers
// @Description  For administrators: an endpoint's access and limits, its requests over at (24h, the default, by hour, or 7d by day) and over the time before, the chart's steps, the reasons requests were refused for with the limit that was passed, the ten callers with most requests, and the failed requests of the last seven days by their message. failed counts the requests the automation broke on, not an answer of 500 or more it sends on purpose. The newest failed requests one by one are in GET /admin/endpoints/{name}.
// @Tags         Endpoints
// @Produce      json
// @Param        name  path   string  true   "Endpoint name"
// @Param        at    query  string  false  "24h or 7d"
// @Param        tz    query  string  false  "Time zone of the days"
// @Success      200  {object}  EndpointPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/script-endpoints/{name}/numbers [get]
func (a *api) endpoint(w http.ResponseWriter, r *http.Request) {
	at, err := period.Read(r, "24h", a.Now(), "24h", "7d")
	if err != nil {
		answer(w, r, "endpoint", nil, err)
		return
	}
	ctx := r.Context()
	b, err := epstore.New(a.DB).GetByName(ctx, r.PathValue("name"))
	if errors.Is(err, epbinding.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "There is no endpoint with this address. It may have been deleted or renamed.")
		return
	}
	if err != nil {
		answer(w, r, "endpoint", nil, err)
		return
	}
	out, err := a.page(ctx, b, at)
	answer(w, r, "endpoint", out, err)
}

// readsAtOnce is how many of the page's reads run at the same time.
const readsAtOnce = 4

// refusedRequests is what is read, for an error.
const refusedRequests = "the refused requests"

func (a *api) page(ctx context.Context, b *epbinding.Binding, at period.Period) (*EndpointPage, error) {
	out := &EndpointPage{Period: at, Settings: *b, Steps: []RequestStep{}, Refusals: []Refusal{}, Callers: []CallerShare{}, Failures: []FailedWith{}}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(readsAtOnce)
	g.Go(func() error {
		found, err := a.bound(ctx, b.Name)
		if err == nil && len(found) == 1 {
			out.Endpoint = found[0]
		}
		return err
	})
	g.Go(func() error { return a.version(ctx, b.ScriptID, out) })
	g.Go(func() error {
		t, err := a.traffic(ctx, at.From, at.To, b.Name)
		out.Now = t[b.Name]
		return err
	})
	g.Go(func() error {
		t, err := a.traffic(ctx, at.BeforeFrom, at.BeforeTo, b.Name)
		out.Before = t[b.Name]
		return err
	})
	g.Go(func() (err error) { out.Steps, err = a.steps(ctx, b, at); return err })
	g.Go(func() (err error) { out.Refusals, err = a.refusals(ctx, b, at); return err })
	g.Go(func() (err error) { out.Callers, err = a.callers(ctx, b.Name, at); return err })
	g.Go(func() error { return a.failures(ctx, b.ID, out) })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading an endpoint: %w", err)
	}
	out.Endpoint.Traffic = out.Now
	return out, nil
}

// version is the version that answers: the one released to the last
// environment of its application where only releases run, else the newest.
func (a *api) version(ctx context.Context, id string, out *EndpointPage) error {
	var at sql.NullTime
	err := a.DB.QueryRowContext(ctx, `WITH answers AS (SELECT s.id, COALESCE((
		SELECT CASE WHEN e.released_only THEN pin.version END
		  FROM application_parts p JOIN application_environments e ON e.application_id = p.application_id
		  LEFT JOIN application_release_pins pin ON pin.application_id = p.application_id AND pin.number = e.release
		   AND pin.kind = 'script' AND pin.part_id = p.part_id
		 WHERE p.kind = 'script' AND p.part_id = s.id::text ORDER BY e.position DESC LIMIT 1), s.version) AS version
		  FROM scripts s WHERE s.id = $1::uuid)
		SELECT a.version, v.created_at FROM answers a LEFT JOIN script_versions v ON v.script_id = a.id AND v.version = a.version`, id).
		Scan(&out.Version, &at)
	if err != nil {
		return fmt.Errorf("the version that answers: %w", err)
	}
	if at.Valid {
		saved := at.Time.UTC()
		out.SavedAt = &saved
	}
	return nil
}

func (a *api) steps(ctx context.Context, b *epbinding.Binding, at period.Period) ([]RequestStep, error) {
	out := make([]RequestStep, len(at.Starts))
	for i, start := range at.Starts {
		out[i].Start = start.UTC()
	}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the steps", SQL: `SELECT width_bucket(timestamp, $4::timestamptz[]), COUNT(*),
		COUNT(*) FILTER (WHERE NOT success), COUNT(*) FILTER (WHERE ` + mistake + `)` + requestRows + ` GROUP BY 1`, Args: []any{at.From, at.To, b.Name, pq.Array(at.Starts)}}, func(rows *sql.Rows) error {
		var i int
		var all int64
		var s RequestStep
		if err := rows.Scan(&i, &all, &s.Failed, &s.Mistakes); err != nil {
			return fmt.Errorf("a step: %w", err)
		}
		if i >= 1 && i <= len(out) {
			s.Start, s.Answered = out[i-1].Start, all-s.Failed-s.Mistakes
			out[i-1] = s
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the chart: %w", err)
	}
	err = eachrow.Do(ctx, a.DB, eachrow.Query{What: refusedRequests, SQL: `SELECT greatest(width_bucket(hour, $1::timestamptz[]), 1), SUM(count)
		FROM script_endpoint_refusals WHERE endpoint_id = $2::uuid AND hour >= date_trunc('hour', $3::timestamptz) AND hour < $4 GROUP BY 1`, Args: []any{pq.Array(at.Starts), b.ID, at.From, at.To}}, func(rows *sql.Rows) error {
		var i int
		var n int64
		if err := rows.Scan(&i, &n); err != nil {
			return fmt.Errorf("a step: %w", err)
		}
		if i <= len(out) {
			out[i-1].Refused = n
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the chart: %w", err)
	}
	return out, nil
}

func (a *api) refusals(ctx context.Context, b *epbinding.Binding, at period.Period) ([]Refusal, error) {
	limits := map[string]int{
		eprefusal.ReasonRateLimit: b.RateLimit, eprefusal.ReasonCallerRateLimit: b.CallerRateLimit,
		eprefusal.ReasonIPRateLimit: b.IPRateLimit, eprefusal.ReasonBodyLimit: b.MaxBodyBytes,
	}
	out := []Refusal{}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: refusedRequests, SQL: `SELECT reason, SUM(count) FROM script_endpoint_refusals
		WHERE endpoint_id = $1::uuid AND hour >= date_trunc('hour', $2::timestamptz) AND hour < $3 GROUP BY 1 ORDER BY 2 DESC, 1`, Args: []any{b.ID, at.From, at.To}}, func(rows *sql.Rows) error {
		var one Refusal
		if err := rows.Scan(&one.Reason, &one.Count); err != nil {
			return fmt.Errorf("a reason: %w", err)
		}
		one.Limit = limits[one.Reason]
		out = append(out, one)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the reasons: %w", err)
	}
	return out, nil
}

func (a *api) callers(ctx context.Context, name string, at period.Period) ([]CallerShare, error) {
	out := []CallerShare{}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the callers", SQL: `SELECT parameters->>'caller', COUNT(*)` + requestRows + `
		AND COALESCE(parameters->>'caller', '') <> '' GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT $4`, Args: []any{at.From, at.To, name, maxCallers}}, func(rows *sql.Rows) error {
		var c CallerShare
		if err := rows.Scan(&c.Caller, &c.Requests); err != nil {
			return fmt.Errorf("a caller: %w", err)
		}
		out = append(out, c)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("who called: %w", err)
	}
	return out, nil
}

func (a *api) failures(ctx context.Context, id string, out *EndpointPage) error {
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the failed requests", SQL: `SELECT error, COUNT(*), MIN(created_at), MAX(created_at), MAX(version),
		array_agg(DISTINCT method ORDER BY method), (array_agg(status ORDER BY created_at DESC))[1],
		array_to_json((array_agg(created_at ORDER BY created_at DESC))[1:10])::text, COUNT(*) OVER ()
		  FROM script_endpoint_failures WHERE endpoint_id = $1::uuid AND created_at >= $2 GROUP BY error ORDER BY 4 DESC, 1 LIMIT $3`, Args: []any{id, a.Now().Add(-failuresKept), maxMessages}}, func(rows *sql.Rows) error {
		var f FailedWith
		var times []byte
		if err := rows.Scan(&f.Text, &f.Count, &f.FirstAt, &f.LastAt, &f.Version, pq.Array(&f.Methods), &f.Status, &times, &out.FailureKinds); err != nil {
			return fmt.Errorf("a message: %w", err)
		}
		f.FirstAt, f.LastAt = f.FirstAt.UTC(), f.LastAt.UTC()
		f.Message, f.Line = runfact.Message(f.Text), runfact.Line(f.Text)
		if err := json.Unmarshal(times, &f.Times); err != nil {
			return fmt.Errorf("the times of a message: %w", err)
		}
		out.Failures = append(out.Failures, f)
		return nil
	})
	if err != nil {
		return fmt.Errorf("why requests failed: %w", err)
	}
	return nil
}
