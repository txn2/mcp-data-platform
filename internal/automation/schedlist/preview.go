package schedlist

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Preview is what an expression means.
type Preview struct {
	// Runs are the next five times it starts a run, fewer when it ends before.
	Runs []time.Time `json:"runs"`
	// Refusal says why it cannot be used; the save says the same.
	Refusal string `json:"refusal,omitempty" example:"the schedule would never start a run"`
	// Also are other automations that start at the minute of the first run, by
	// name and at most three, and AlsoTotal how many there are.
	Also      []string `json:"also"`
	AlsoTotal int      `json:"also_total" example:"4"`
}

const (
	// previewed is how many runs a preview shows.
	previewed = 5
	// alsoNamed is how many of the others it names.
	alsoNamed = 3
)

// preview says what an expression means before it is saved.
//
// @Summary      Preview a schedule
// @Description  The next five runs of an expression, why it cannot be used, and which other automations start at the same minute. Saves nothing.
// @Tags         Scripts
// @Produce      json
// @Param        cron      query  string  true   "The expression"
// @Param        timezone  query  string  false  "Its time zone (UTC)"
// @Param        ends_on   query  string  false  "Its last day"
// @Param        except    query  string  false  "Id of the automation it is for, which is not counted among the others"
// @Success      200  {object}  Preview
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/schedules/preview [get]
func (a *api) preview(w http.ResponseWriter, r *http.Request) {
	a.answer(w, r, func(_ context.Context, all []Schedule, _ *linkfilter.Projects) (any, error) {
		q := r.URL.Query()
		return previewOf(all, proposed{q.Get("cron"), q.Get("timezone"), q.Get("ends_on"), q.Get("except")}, a.Now()), nil
	})
}

// proposed is a schedule that is not saved, and the automation it is for.
type proposed struct{ spec, zone, ends, except string }

func previewOf(all []Schedule, p proposed, now time.Time) Preview {
	out := Preview{Runs: []time.Time{}, Also: []string{}}
	built, err := script.BuildSchedule(&script.Script{ID: "preview"}, nil, script.ScheduleRequest{CronSpec: p.spec, Timezone: p.zone, EndsOn: &p.ends}, now)
	if err != nil {
		out.Refusal = err.Error()
		return out
	}
	cron, err := built.Cron()
	if err != nil {
		out.Refusal = err.Error()
		return out
	}
	for at := cron.Next(now); !at.IsZero() && len(out.Runs) < previewed; at = cron.Next(at) {
		out.Runs = append(out.Runs, at.UTC())
	}
	if len(out.Runs) == 0 || strings.HasPrefix(strings.TrimSpace(p.spec), "@every") {
		return out
	}
	out.beside(all, p.except)
	return out
}

// beside adds the other automations that start at the minute of the first run.
func (p *Preview) beside(all []Schedule, except string) {
	minute := p.Runs[0].Truncate(time.Minute)
	seen := map[string]bool{except: true}
	for i := range all {
		s := &all[i]
		if seen[s.Automation.ID] || !s.startsAt(minute) {
			continue
		}
		seen[s.Automation.ID] = true
		p.AlsoTotal++
		if len(p.Also) < alsoNamed {
			p.Also = append(p.Also, s.Automation.title())
		}
	}
}

// startsAt reports whether the schedule starts a run in the minute.
func (s *Schedule) startsAt(minute time.Time) bool {
	if s.cron == nil || !s.Enabled || s.State == StateOff || s.State == StateEnded {
		return false
	}
	at := s.cron.Next(minute.Add(-time.Second))
	return !at.Before(minute) && at.Before(minute.Add(time.Minute))
}
