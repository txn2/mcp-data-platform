package appjobs

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// The routes jobs are read from. The first is beside the applications, so no
// application's name is shadowed.
const (
	jobPath  = "GET /api/v1/portal/application-jobs/{id}"
	lastPath = "GET /api/v1/portal/applications/{app}/job"
)

// Mount serves the jobs. isAdmin tells an administrator's request.
func (j *Runner) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, isAdmin func(*http.Request) bool) {
	mux.Handle(jobPath, wrap(j.get(isAdmin)))
	mux.Handle(lastPath, wrap(j.latest(isAdmin)))
}

// get answers one job.
//
// @Summary      Read a long request of an application
// @Description  A release, promotion, rollback, preparation or import that was sent with the header "Prefer: respond-async": status is running, done, failed, or stopped when the platform stopped while it ran. step is what it does now, with done and of where a step counts. answer is what the route would have answered, with its status, and is told only to who started it; an administrator reads the rest; for anyone else there is no such job. A job is kept for a day.
// @Param        id  path  string  true  "The job's id"
// @Success      200  {object}  Job
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/application-jobs/{id} [get]
func (j *Runner) get(isAdmin func(*http.Request) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := j.Who(r)
		if who == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "sign in to use applications")
			return
		}
		job, err := j.Store.Get(r.Context(), r.PathValue("id"))
		if err != nil && !errors.Is(err, application.ErrNotFound) {
			failed(w, err)
			return
		}
		if err != nil || (job.StartedBy != who && !isAdmin(r)) {
			httpjson.WriteError(w, http.StatusNotFound, "no such job")
			return
		}
		if job.StartedBy != who {
			job.Answer = nil
		}
		httpjson.WriteJSON(w, http.StatusOK, job)
	}
}

// lastJob is an application's newest job.
type lastJob struct {
	Job *Job `json:"job"`
}

// latest answers an application's newest job.
//
// @Summary      Read the newest long request of an application
// @Description  The newest release, promotion, rollback, preparation or import of an application that was sent with "Prefer: respond-async" within the last day, running or ended; job is null when there is none. Readable by everyone who reads the application. detail, why it failed, is told to who started it and to administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  lastJob
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/job [get]
func (j *Runner) latest(isAdmin func(*http.Request) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := j.Who(r)
		if who == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "sign in to use applications")
			return
		}
		job, _, err := j.Store.Latest(r.Context(), r.PathValue("app"))
		if err != nil {
			failed(w, err)
			return
		}
		if job != nil && job.StartedBy != who && !isAdmin(r) {
			job.Detail = ""
		}
		httpjson.WriteJSON(w, http.StatusOK, lastJob{Job: job})
	}
}

func failed(w http.ResponseWriter, err error) {
	slog.Warn("application job was not read", "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "the job could not be read; try again")
}
