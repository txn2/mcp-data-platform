// Package appjobs runs the long requests of an application after their
// connection ended (#3368, #3370, #3371, #3375): an import, a release, a move
// and a preparation. A request that carries "Prefer: respond-async" is
// answered 202 with a job at once, its own route then runs it as it always
// did, and the job tells the step it is at and, in the end, what the route
// answered.
package appjobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// The states of a job. Stopped is one whose replica went away.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusStopped = "stopped"
)

// Job is one long request.
type Job struct {
	ID          string `json:"id" example:"3d6c1f0e-..."`
	Kind        string `json:"kind" enums:"import,release,promote,rollback,prepare" example:"release"`
	Application string `json:"application" example:"order-system"`
	Environment string `json:"environment,omitempty" example:"prod"`
	Status      string `json:"status" enums:"running,done,failed,stopped" example:"running"`
	// Step is what it does now: checking, creating, parts, migrations,
	// switching, releasing, testing or saving; "" before its first. Done and
	// Of count within a step that counts.
	Step       string     `json:"step" example:"migrations"`
	Done       int        `json:"done" example:"1"`
	Of         int        `json:"of" example:"2"`
	StartedBy  string     `json:"started_by" example:"dana@example.com"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Detail is why it failed, told to who started it and to administrators.
	Detail string `json:"detail,omitempty"`
	// Answer is what the route answered, told only to who started the job.
	Answer *Answer `json:"answer,omitempty"`
}

// Answer is the status and the body the route would have answered with.
type Answer struct {
	Status int             `json:"status" example:"200"`
	Body   json.RawMessage `json:"body" swaggertype:"object"`
}

// Store keeps jobs.
type Store interface {
	Start(ctx context.Context, j *Job) error
	// Step records where a job is, and that it still runs.
	Step(ctx context.Context, id string, s application.Step) error
	Finish(ctx context.Context, id string, end Ended) error
	// Get is a job with its answer, application.ErrNotFound for none.
	Get(ctx context.Context, id string) (*Job, error)
	// Latest is an application's newest job, without its answer.
	Latest(ctx context.Context, app string) (job *Job, found bool, err error)
}

// Ended is how a job ended.
type Ended struct {
	Status, Detail string
	Answer         Answer
}

// Runner runs long requests as jobs.
type Runner struct {
	Store Store
	// Who is the address of a request's caller, "" for none.
	Who func(*http.Request) string
	// Beat is how often a running job says so.
	Beat  time.Duration
	slots chan struct{}
}

// atOnce bounds the jobs one replica runs, limit how long one may take, and
// maxBody what a request may send, which is what an import takes.
const (
	atOnce  = 8
	limit   = 30 * time.Minute
	maxBody = 65 << 20
	beat    = 10 * time.Second
	save    = 10 * time.Second
)

// New is a runner over store.
func New(store Store, who func(*http.Request) string) *Runner {
	return &Runner{Store: store, Who: who, Beat: beat, slots: make(chan struct{}, atOnce)}
}

// kindPrepare is the one kind that is a job when it only reads, too.
const kindPrepare = "prepare"

// kinds are the routes that can run as a job, by their last segment.
var kinds = map[string]string{
	"import": "import", "release": "release", "promote": "promote", "rollback": "rollback", kindPrepare: kindPrepare,
}

// kindOf is what a request does, "" for one that is not a long one. Reading
// what a preparation would change runs the recorded runs, so it is long too.
func kindOf(r *http.Request) string {
	kind := kinds[r.Pattern[strings.LastIndex(r.Pattern, "/")+1:]]
	if r.Method == http.MethodPost || (r.Method == http.MethodGet && kind == kindPrepare) {
		return kind
	}
	return ""
}

// Async is next, run as a job when the request prefers so and its route is a
// long one.
func (j *Runner) Async(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := kindOf(r)
		if kind == "" || !strings.Contains(r.Header.Get("Prefer"), "respond-async") {
			next.ServeHTTP(w, r)
			return
		}
		j.start(w, r, next, kind)
	})
}

func (j *Runner) start(w http.ResponseWriter, r *http.Request, next http.Handler, kind string) {
	who := j.Who(r)
	if who == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to use applications")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "This file is larger than 64 MB. Files of up to 64 MB can be imported.")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request ended before all of it arrived")
		return
	}
	select {
	case j.slots <- struct{}{}:
	default:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Several releases and imports are running. Try again in a minute.")
		return
	}
	job := &Job{
		ID: uuid.NewString(), Kind: kind, Application: r.PathValue("app"), Environment: r.PathValue("env"),
		Status: StatusRunning, StartedBy: who, StartedAt: time.Now().UTC(),
	}
	if job.Application == "" {
		job.Application = importName(body)
	}
	if err := j.Store.Start(r.Context(), job); err != nil {
		<-j.slots
		slog.Warn("application job was not started", "kind", kind, "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "it could not be started; try again")
		return
	}
	run := r.Clone(context.WithoutCancel(r.Context()))
	run.Body, run.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	go func() {
		defer func() { <-j.slots }()
		j.run(run, next, *job)
	}()
	httpjson.WriteJSON(w, http.StatusAccepted, job)
}

// importName is the application a bundle names.
func importName(body []byte) string {
	var req struct {
		Bundle struct {
			Application struct {
				Name string `json:"name"`
			} `json:"application"`
		} `json:"bundle"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	return req.Bundle.Application.Name
}

// run serves the request and records its steps and its answer.
func (j *Runner) run(r *http.Request, next http.Handler, job Job) {
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	at := &progress{changed: make(chan struct{}, 1)}
	done, told := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(told)
		j.tell(ctx, job.ID, at, done)
	}()
	rec := &recorder{header: http.Header{}}
	serve(rec, r.WithContext(application.WithSteps(ctx, at.set)), basedon.Guard("/", next), job)
	close(done)
	<-told
	out := ended(max(rec.status, http.StatusOK), rec.body.Bytes())
	end, stop := context.WithTimeout(context.WithoutCancel(ctx), save)
	defer stop()
	if err := j.Store.Finish(end, job.ID, out); err != nil {
		slog.Warn("the end of an application job was not recorded", "job", job.ID, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// ended is how a job ended that its route answered so.
func ended(status int, body []byte) Ended {
	out := Ended{Status: StatusDone, Answer: Answer{Status: status, Body: body}}
	if !json.Valid(body) {
		out.Answer.Body = json.RawMessage("null")
	}
	if status >= http.StatusBadRequest {
		var p httpjson.ProblemDetail
		_ = json.Unmarshal(out.Answer.Body, &p) // no problem in it leaves no words
		out.Status, out.Detail = StatusFailed, p.Detail
	}
	return out
}

// serve is next, a panic answered as a failure: there is no server above a job
// to recover it.
func serve(w http.ResponseWriter, r *http.Request, next http.Handler, job Job) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("application job panicked", "job", job.ID, "kind", job.Kind, "stack", logsan.SanitizeForLog(string(debug.Stack())))
			httpjson.WriteError(w, http.StatusInternalServerError, "it stopped because of an error in the platform")
		}
	}()
	next.ServeHTTP(w, r)
}

// progress is the step a job is at. A step takes the place of one not recorded
// yet, so it never holds the work up.
type progress struct {
	at      atomic.Pointer[application.Step]
	changed chan struct{}
}

func (p *progress) set(s application.Step) {
	p.at.Store(&s)
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// tell records each step, and that the job still runs while it stays in one,
// until done is closed.
func (j *Runner) tell(ctx context.Context, id string, p *progress, done <-chan struct{}) {
	record := func(ctx context.Context) error {
		var at application.Step
		if s := p.at.Load(); s != nil {
			at = *s
		}
		err := j.Store.Step(ctx, id, at)
		if err != nil {
			slog.Warn("the step of an application job was not recorded", "job", id, "error", logsan.SanitizeForLog(err.Error()))
		}
		return err
	}
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameApplicationJob, Every: j.Beat, Wake: p.changed, Stop: done, Child: true, Body: record,
		Final: func(ctx context.Context) {
			select {
			case <-p.changed: // the last step, when the work ended right after it
				_ = record(ctx)
			default:
			}
		},
	})
}

// recorder keeps what the route answered.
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
	n, _ := r.body.Write(p) // a bytes.Buffer returns no error
	return n, nil
}
