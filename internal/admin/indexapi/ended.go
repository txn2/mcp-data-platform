package indexapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/period"
)

// Figures are the runs that ended in a time.
type Figures struct {
	Indexed int `json:"indexed" example:"412"`
	Failed  int `json:"failed" example:"3"`
	// Half of the runs that indexed something took at most MedianMS, and 19 of
	// 20 at most P95MS. Both are missing where none did.
	MedianMS *float64 `json:"median_ms,omitempty" example:"820"`
	P95MS    *float64 `json:"p95_ms,omitempty" example:"4100"`
}

// EndedStep is one step of the time.
type EndedStep struct {
	At time.Time `json:"at"`
	Figures
}

// Ended is how much was indexed in a time and how long it took.
type Ended struct {
	period.Period
	Now   Figures     `json:"now"`
	Steps []EndedStep `json:"steps"`
	// KeptDays is how long a run that ended is kept, 0 for always. Steps before
	// that have only the failures nobody dealt with.
	KeptDays int `json:"kept_days" example:"14"`
}

var endedTimes = []string{"1h", "6h", "24h", "7d", "30d", "90d"}

// endedSQL reads each half by the index made for it.
const endedSQL = `WITH ended AS (
		SELECT completed_at, started_at, status FROM index_jobs
			WHERE (status = 'succeeded' OR (status = 'failed' AND resolved_at IS NOT NULL)) AND completed_at >= $1 AND completed_at < $2
		UNION ALL
		SELECT completed_at, started_at, status FROM index_jobs
			WHERE status = 'failed' AND resolved_at IS NULL AND completed_at >= $1 AND completed_at < $2),
	timed AS (SELECT width_bucket(completed_at, $3::timestamptz[]) AS step, status,
		CASE WHEN status = 'succeeded' THEN GREATEST(0, EXTRACT(EPOCH FROM completed_at - started_at) * 1000)::float8 END AS ms FROM ended)
	SELECT COALESCE(step, 0), COUNT(*) FILTER (WHERE status = 'succeeded'), COUNT(*) FILTER (WHERE status = 'failed'),
		PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY ms), PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY ms)
	FROM timed GROUP BY GROUPING SETS ((step), ())`

// ended handles GET /api/v1/admin/index-jobs/ended.
//
// @Summary      Read how much was indexed and how fast
// @Description  The runs that ended in a time and in each step of it: how many indexed something, how many failed, and how long half and 19 of 20 of them took. It is counted from the runs the platform keeps, so it needs no metrics server. Runs that ended well are kept for kept_days only.
// @Tags         System
// @Produce      json
// @Param        at  query  string  false  "1h, 6h, 24h, 7d (default), 30d, 90d or days such as 2026-12-01..2026-12-05"
// @Param        tz  query  string  false  "Time zone of the days"
// @Success      200  {object}  Ended
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/index-jobs/ended [get]
func (c *Config) ended(w http.ResponseWriter, r *http.Request) {
	p, err := period.Read(r, "7d", time.Now(), endedTimes...)
	if err != nil {
		listanswer.Failed(w, r, whatEnded, err)
		return
	}
	out := Ended{Period: p, Steps: make([]EndedStep, len(p.Starts)), KeptDays: c.KeptDays}
	for i, at := range p.Starts {
		out.Steps[i].At = at
	}
	if err := c.readEnded(r.Context(), &out); err != nil {
		listanswer.Failed(w, r, whatEnded, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

const whatEnded = "how much was indexed"

func (c *Config) readEnded(ctx context.Context, out *Ended) error {
	rows, err := c.DB.QueryContext(ctx, endedSQL, out.From, out.To, pq.Array(out.Starts))
	if err != nil {
		return fmt.Errorf("counting the runs that ended: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var step int
		var f Figures
		var half, most sql.NullFloat64
		if err := rows.Scan(&step, &f.Indexed, &f.Failed, &half, &most); err != nil {
			return fmt.Errorf("counting the runs that ended: %w", err)
		}
		if half.Valid {
			f.MedianMS, f.P95MS = &half.Float64, &most.Float64
		}
		if step == 0 { // the whole time
			out.Now = f
		} else if step <= len(out.Steps) {
			out.Steps[step-1].Figures = f
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting the runs that ended: %w", err)
	}
	return nil
}
