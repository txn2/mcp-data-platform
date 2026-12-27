package schedlist

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// What a mark of the timeline is.
const (
	markDone    = "done"
	markFailed  = "failed"
	markSkipped = "skipped"
	markOther   = "other"
	markRunning = "running"
	markPlanned = "planned"
	markPaused  = "paused"
)

// span is how much time the timeline shows, how many runs of one schedule are
// named with their ids, and the time one bar over the drawing stands for.
type span struct {
	days, marks int
	step        time.Duration
}

var spans = map[string]span{
	"day": {1, 24, time.Hour}, "week": {7, 56, 6 * time.Hour}, "quarter": {91, 45, 7 * 24 * time.Hour},
}

const (
	// crowded is how many automations in one minute are said to be many.
	crowded = 5
	// drawnFrequent and drawnSet are the most runs of one schedule that are sent
	// one by one: of a frequent one as many as a wide screen has room for lines,
	// of one at set times all of them, for the bars over the drawing.
	drawnFrequent, drawnSet = 300, 800
	// oddMarks is the most failed or skipped runs beside a schedule that is drawn
	// as a bar.
	oddMarks = 100
	// firstYear and lastYear bound the day a timeline begins at.
	firstYear, lastYear = 2000, 2100
	wholeDay            = 24 * time.Hour
	// busyDays is the longest time the busiest minute is looked for in: over
	// three months no minute says much.
	busyDays = 7
)

// Timeline is what ran and will run in a time.
type Timeline struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Now  time.Time `json:"now"`
	// Rows are the schedules that match, the one that starts first first; one
	// without a run in this time has no marks.
	Rows []Row `json:"rows"`
	// Starts is how many runs of the schedules at set times start in each step:
	// an hour of a day, six hours of a week, a week of three months. Those that
	// run every few minutes or hours are left out.
	Starts []int `json:"starts"`
	// Busy is the minute at which the most automations with a set time start,
	// among the schedules that match; absent below five.
	Busy *Busy `json:"busy,omitempty"`
	// Clocks are the days in this time on which the clocks change.
	Clocks []ClockChange `json:"clocks"`
	listquery.Counts
	ProjectGone bool `json:"project_gone,omitempty"`
}

// Row is one schedule on the timeline.
type Row struct {
	Schedule Schedule `json:"schedule"`
	// Counts is how many runs there are of each kind.
	Counts map[string]int `json:"counts"`
	// Band is that Marks does not hold every run, but only those that failed or
	// were skipped, at most 100 of them.
	Band  bool   `json:"band,omitempty"`
	Marks []Mark `json:"marks"`
	// Lines are the other runs of a Band while there is room to draw each, by
	// kind, in minutes after From.
	Lines map[string][]int `json:"lines,omitempty"`
	// Bars are the first and the last of the runs of a Band without Lines.
	Bars []Bar `json:"bars,omitempty"`

	from time.Time
}

// Bar is a time in which runs are too close together to draw one by one: those
// that started, the planned ones, or those that a paused schedule leaves out.
type Bar struct {
	What string    `json:"what" example:"done" enums:"done,planned,paused"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Mark is one run.
type Mark struct {
	At    time.Time `json:"at"`
	What  string    `json:"what" example:"done" enums:"done,failed,skipped,other,running,planned,paused"`
	RunID string    `json:"run_id,omitempty" example:"dpx_7c1e90"`
}

// Busy is a minute at which many automations start at a set time.
type Busy struct {
	At time.Time `json:"at"`
	// Schedules are the ones that start then, and Automations how many
	// automations they belong to.
	Schedules   []string `json:"schedules"`
	Automations int      `json:"automations" example:"9"`
	// Others is how many more automations start then because they run every few
	// minutes or hours.
	Others int `json:"others,omitempty" example:"8"`
}

// ClockChange is a day on which the clocks go forward or back.
type ClockChange struct {
	Day     string `json:"day" example:"2027-03-14"`
	Forward bool   `json:"forward"`
}

// timeline lays the schedules out on a day, a week or three months.
//
// @Summary      Lay out what ran and will run
// @Description  The runs of every schedule in a day, a week (Monday to Sunday) or 13 weeks: those that started with their result, and the planned ones. Takes the search words and filters of GET /portal/schedules/list. A schedule with many runs has band: marks then holds the runs that failed or were skipped, and lines the others in minutes after from, or bars the first and last of them where there are too many to draw. busy is the minute at which the most automations with a set time start, among the schedules that match, from five on; others is how many more start then because they run every few minutes or hours. Everyone signed in sees every schedule.
// @Tags         Scripts
// @Produce      json
// @Param        by    query  string  false  "day (default), week or quarter"  Enums(day, week, quarter)
// @Param        from  query  string  false  "A day in it, such as 2026-12-24; today without it"
// @Param        tz    query  string  false  "Time zone of the days"
// @Param        q     query  string  false  "Search words"
// @Success      200  {object}  Timeline
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/schedules/timeline [get]
func (a *api) timeline(w http.ResponseWriter, r *http.Request) {
	a.answer(w, r, func(ctx context.Context, all []Schedule, projects *linkfilter.Projects) (any, error) {
		l := columns(projects, a.Caller(r))
		req, err := listquery.Read(r, l.Fields())
		if err != nil {
			return nil, err
		}
		out, sp, err := a.window(r)
		if err != nil {
			return nil, err
		}
		out.ProjectGone = projects.Keep(&req)
		req.Page, req.PerPage = 1, max(len(all), 1)
		var shown []Schedule
		shown, out.Counts = l.Of(all, req)
		plans := make([]plan, len(shown))
		for i := range shown {
			plans[i] = shown[i].planned(out)
		}
		past, err := a.past(ctx, shown, plans, out)
		if err != nil {
			return nil, err
		}
		for i := range shown {
			out.Rows = append(out.Rows, lay(&shown[i], past[shown[i].ID], plans[i], out, sp))
		}
		slices.SortStableFunc(out.Rows, func(x, y Row) int { return cmp.Compare(x.first(), y.first()) })
		out.Starts = starts(out, sp)
		if sp.days > busyDays {
			return out, nil
		}
		if err := a.busiest(ctx, shown, plans, past, out); err != nil {
			return nil, err
		}
		return out, nil
	})
}

// first is when the row's first run starts.
func (r *Row) first() int64 {
	at := int64(math.MaxInt64)
	if len(r.Marks) > 0 {
		at = r.Marks[0].At.Unix()
	}
	for _, b := range r.Bars {
		at = min(at, b.From.Unix())
	}
	for _, line := range r.Lines {
		at = min(at, r.from.Add(time.Duration(line[0])*time.Minute).Unix())
	}
	return at
}

// window is the time a request asks for, in the caller's zone.
func (a *api) window(r *http.Request) (*Timeline, span, error) {
	q := r.URL.Query()
	by := cmp.Or(q.Get("by"), "day")
	sp, ok := spans[by]
	if !ok {
		return nil, sp, &listquery.RefusedError{Msg: "by is day, week or quarter"}
	}
	zone, err := time.LoadLocation(cmp.Or(q.Get("tz"), "UTC"))
	if err != nil {
		return nil, sp, &listquery.RefusedError{Msg: "tz is a time zone such as America/New_York"}
	}
	now := a.Now()
	day := now.In(zone)
	if from := q.Get("from"); from != "" {
		if day, err = time.ParseInLocation(time.DateOnly, from, zone); err != nil || day.Year() < firstYear || day.Year() > lastYear {
			return nil, sp, &listquery.RefusedError{Msg: "from is a day such as 2026-12-24"}
		}
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	if by != "day" {
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	}
	out := &Timeline{From: start, To: start.AddDate(0, 0, sp.days), Now: now.UTC(), Rows: []Row{}, Clocks: []ClockChange{}}
	for d := start; d.Before(out.To); d = d.AddDate(0, 0, 1) {
		if change := d.AddDate(0, 0, 1).Sub(d) - wholeDay; change != 0 {
			out.Clocks = append(out.Clocks, ClockChange{Day: d.Format(time.DateOnly), Forward: change < 0})
		}
	}
	return out, sp, nil
}
