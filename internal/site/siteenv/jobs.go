package siteenv

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/jobstore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// jobTimeout bounds one publish or copy.
	jobTimeout = time.Hour
	// jobStaleAfter is how long a job may go unreported before it reads as
	// failed: the replica running it stopped.
	jobStaleAfter = 15 * time.Minute
	// reportEvery paces the progress a job writes.
	reportEvery = time.Second

	jobLost  = "the replica running this stopped before it finished"
	jobBroke = "this could not be finished; try again"
)

// ErrStopped is what a copy returns when it was asked to stop.
var ErrStopped = errors.New("stopped")

// CopyStats is how far a copy has got.
type CopyStats struct {
	Pages     int
	Known     int
	Bytes     int64
	Redirects int
	Skipped   int
}

// CopyResult is what a copy of a site brought across.
type CopyResult struct {
	Files     []sitesvc.InputFile
	Pages     int
	Redirects int
	Skipped   []site.Skipped
	Forms     []site.FormPage
	LeftOver  int
}

// PublishJob is a publish to run in the background. Read supplies the files
// and runs as the caller: ctx carries who is asking.
type PublishJob struct {
	Site        string
	Environment string
	Source      string
	Note        string
	Read        func(ctx context.Context) ([]sitesvc.InputFile, error)
	// Published is told once the release is made; nil is told nothing.
	Published func(ctx context.Context, siteID string)
}

// CopyJob copies an existing site in the background. Copy reports progress and
// is told to stop when its Progress returns true.
type CopyJob struct {
	Site        string
	Environment string
	Source      string
	Note        string
	Copy        func(ctx context.Context, progress func(CopyStats) bool) (*CopyResult, error)
}

// reporter paces one job's writes.
type reporter struct {
	o    Ops
	id   string
	mu   sync.Mutex
	last time.Time
	p    site.JobProgress
	stop bool
}

// update merges a change into the job's state and writes it, at most once
// per reportEvery unless forced, and reports whether the job should stop.
func (r *reporter) update(ctx context.Context, change func(*site.JobProgress), force bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(&r.p)
	if !force && time.Since(r.last) < reportEvery {
		return r.stop
	}
	r.last = time.Now()
	stop, err := r.o.Store.ReportJob(ctx, r.id, r.p)
	if err != nil {
		slog.WarnContext(ctx, "sites: reporting a job failed", "error", logsan.SanitizeForLog(err.Error()))
		return r.stop
	}
	r.stop = stop
	return stop
}

// maxWaiting is how many publishes a replica takes on: each holds its list of
// files while it waits.
const maxWaiting = 20

// turn is held by the one publish of this replica whose files are in memory: a
// release can have gigabytes, and every other publish would add its own.
var (
	turn    = make(chan struct{}, 1)
	waiting atomic.Int64
)

// await takes the turn, and says so on the job while another publish has it.
// It answers false when the job was stopped, or took too long to begin.
func (r *reporter) await(ctx context.Context) bool {
	select {
	case turn <- struct{}{}:
		return true
	default:
	}
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.update(ctx, func(p *site.JobProgress) { p.Phase = site.PhaseWaiting }, true)
	go bgloop.Run(wctx, bgloop.Loop{
		Name: bgloop.NameSiteJob, Every: reportEvery, Child: true,
		Body: func(ctx context.Context) error {
			if r.update(ctx, func(*site.JobProgress) {}, true) {
				cancel()
			}
			return nil
		},
	})
	select {
	case turn <- struct{}{}:
		r.update(ctx, func(p *site.JobProgress) { p.Phase = site.PhaseReading }, true)
		return true
	case <-wctx.Done():
		return false
	}
}

// StartPublish checks the caller may publish, records the job, and runs it
// apart from the request: closing the dialog does not stop it.
func (o Ops) StartPublish(ctx context.Context, actor sitesvc.Actor, in PublishJob) (*site.Job, error) {
	st, env, err := o.PublishTarget(ctx, actor, in.Site, in.Environment)
	if err != nil {
		return nil, err
	}
	if waiting.Add(1) > maxWaiting {
		waiting.Add(-1)
		return nil, refused("%d publishes are waiting already. Try again in a few minutes.", maxWaiting)
	}
	job, err := o.newJob(ctx, &site.Job{SiteID: st.ID, Kind: site.JobPublish, Environment: env.Name, Source: in.Source, Phase: site.PhaseReading, CreatedBy: actor.Email})
	if err != nil {
		waiting.Add(-1)
		return nil, err
	}
	o.run(ctx, job, func(ctx context.Context, r *reporter) site.JobResult {
		defer waiting.Add(-1)
		if !r.await(ctx) {
			if ctx.Err() != nil {
				return failed(ctx, ctx.Err())
			}
			return site.JobResult{Status: site.JobStopped}
		}
		defer func() { <-turn }()
		files, err := in.Read(ctx)
		if err != nil {
			return failed(ctx, err)
		}
		out := o.publishFiles(ctx, actor, r, in.publishRequest(files), site.JobResult{})
		if in.Published != nil && out.Status == site.JobDone {
			in.Published(ctx, st.ID)
		}
		return out
	})
	return job, nil
}

func (in PublishJob) publishRequest(files []sitesvc.InputFile) sitesvc.PublishRequest {
	return sitesvc.PublishRequest{Site: in.Site, Environment: in.Environment, Source: in.Source, Note: in.Note, Files: files}
}

// StartCopy checks the caller may publish, records the job, and copies the
// site apart from the request.
func (o Ops) StartCopy(ctx context.Context, actor sitesvc.Actor, in CopyJob) (*site.Job, error) {
	st, env, err := o.PublishTarget(ctx, actor, in.Site, in.Environment)
	if err != nil {
		return nil, err
	}
	job, err := o.newJob(ctx, &site.Job{SiteID: st.ID, Kind: site.JobCrawl, Environment: env.Name, Source: in.Source, Phase: site.PhaseCopying, CreatedBy: actor.Email})
	if err != nil {
		return nil, err
	}
	o.run(ctx, job, func(ctx context.Context, r *reporter) site.JobResult {
		got, err := in.Copy(ctx, func(c CopyStats) bool {
			return r.update(ctx, func(p *site.JobProgress) {
				p.Pages, p.Done, p.Total, p.Bytes, p.Redirects, p.Skipped = c.Pages, c.Pages, c.Known, c.Bytes, c.Redirects, c.Skipped
			}, false)
		})
		if errors.Is(err, ErrStopped) {
			return site.JobResult{Status: site.JobStopped}
		}
		if err != nil {
			return failed(ctx, err)
		}
		base := site.JobResult{Pages: got.Pages, Redirects: got.Redirects, Skipped: got.Skipped, Forms: got.Forms, LeftOver: got.LeftOver}
		return o.publishFiles(ctx, actor, r, sitesvc.PublishRequest{
			Site: in.Site, Environment: in.Environment, Source: in.Source, Note: in.Note, Files: got.Files,
		}, base)
	})
	return job, nil
}

func (o Ops) newJob(ctx context.Context, job *site.Job) (*site.Job, error) {
	job.ID = jobstore.NewID()
	if err := o.Store.CreateJob(ctx, job); err != nil {
		return nil, err
	}
	return job, nil
}

// run does the work on a context that outlives the request and keeps who
// asked, and records how it ended.
func (o Ops) run(ctx context.Context, job *site.Job, work func(context.Context, *reporter) site.JobResult) {
	r := &reporter{o: o, id: job.ID, p: site.JobProgress{Phase: job.Phase}}
	detached := context.WithoutCancel(ctx)
	go func() {
		bounded, cancel := context.WithTimeout(detached, jobTimeout)
		defer cancel()
		result := work(bounded, r)
		if err := o.Store.FinishJob(detached, job.ID, result); err != nil {
			slog.ErrorContext(detached, "sites: recording a job's end failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}()
}

func (o Ops) publishFiles(ctx context.Context, actor sitesvc.Actor, r *reporter, req sitesvc.PublishRequest, out site.JobResult) site.JobResult {
	// Asked to stop, the publish is canceled where it is: until its last step
	// nothing serves what it wrote.
	pctx, stop := context.WithCancel(ctx)
	defer stop()
	var stopped atomic.Bool
	tell := func(change func(*site.JobProgress), force bool) {
		if r.update(ctx, change, force) {
			stopped.Store(true)
			stop()
		}
	}
	tell(func(p *site.JobProgress) { p.Phase = site.PhaseWriting }, true)
	req.Progress = func(done, total int) {
		tell(func(p *site.JobProgress) { p.Done, p.Total = done, total }, done == total)
	}
	req.Phase = func(phase string) { tell(func(p *site.JobProgress) { p.Phase = phase }, true) }
	pub, err := o.Publish(pctx, actor, req)
	if err != nil && stopped.Load() {
		return site.JobResult{Status: site.JobStopped}
	}
	if err != nil {
		res := failed(ctx, err)
		res.Pages, res.Redirects, res.Skipped = out.Pages, out.Redirects, out.Skipped
		return res
	}
	out.Status, out.Release = site.JobDone, pub.Release.Number
	return out
}

// OwnJob is work one person asked for and only they see (#3385, #3386).
type OwnJob struct {
	Kind, Environment, Source string
	// Phase is the first step, and Total how many steps or items there are.
	Phase string
	Done  int
	Total int
	// Work answers what the person is shown at the end. tell reports how far
	// it is; ctx ends when the person stops it.
	Work func(ctx context.Context, tell func(phase string, done, total int)) (any, error)
}

// StartOwn runs an OwnJob on a site. Its caller has checked that the person may
// have what it finds.
func (o Ops) StartOwn(ctx context.Context, actor sitesvc.Actor, siteID string, in OwnJob) (*site.Job, error) {
	if actor.Email == "" {
		return nil, site.ErrNotAllowed
	}
	job, err := o.newJob(ctx, &site.Job{SiteID: siteID, Kind: in.Kind, Environment: in.Environment, Source: in.Source, Phase: in.Phase, CreatedBy: actor.Email})
	if err != nil {
		return nil, err
	}
	job.Done, job.Total = in.Done, in.Total
	*job = job.Placed()
	o.run(ctx, job, in.do)
	return job, nil
}

// do runs the work, and looks every second whether it was asked to stop: a
// page that takes long to open reports nothing meanwhile.
func (in OwnJob) do(ctx context.Context, r *reporter) site.JobResult {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.p.Done, r.p.Total = in.Done, in.Total
	var stopped atomic.Bool
	tell := func(change func(*site.JobProgress), force bool) {
		if r.update(ctx, change, force) {
			stopped.Store(true)
			cancel()
		}
	}
	go bgloop.Run(wctx, bgloop.Loop{
		Name: bgloop.NameSiteJob, Every: reportEvery, Child: true,
		Body: func(context.Context) error {
			tell(func(*site.JobProgress) {}, true)
			return nil
		},
	})
	tell(func(*site.JobProgress) {}, true) // how much there is to do
	got, err := in.Work(wctx, func(phase string, done, total int) {
		tell(func(p *site.JobProgress) { p.Phase, p.Done, p.Total = phase, done, total }, done == total)
	})
	switch {
	case stopped.Load():
		return site.JobResult{Status: site.JobStopped}
	case err != nil:
		return failed(ctx, err)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return failed(ctx, err)
	}
	return site.JobResult{Status: site.JobDone, Result: raw}
}

// failed is the end of a job that did not finish. A refusal names the file and
// the limit and is shown; anything else is logged and said in general terms.
func failed(ctx context.Context, err error) site.JobResult {
	if r, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		return site.JobResult{Status: site.JobFailed, Error: r.Msg}
	}
	slog.ErrorContext(ctx, "sites: a job failed", "error", logsan.SanitizeForLog(err.Error()))
	return site.JobResult{Status: site.JobFailed, Error: jobBroke}
}

// JobOf reads a job of the site, reading one nobody has reported on for a
// while as failed.
func (o Ops) JobOf(ctx context.Context, ref, id string) (*site.Job, error) {
	st, err := o.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	job, err := o.Store.Job(ctx, id)
	if err != nil {
		return nil, err
	}
	if job.SiteID != st.ID {
		return nil, site.ErrNoJob
	}
	markLost(job)
	return job, nil
}

func markLost(job *site.Job) {
	if job.Status == site.JobRunning && time.Since(job.UpdatedAt) > jobStaleAfter {
		job.Status, job.Error = site.JobFailed, jobLost
	}
}

// ActiveJobs lists the site's jobs still running.
func (o Ops) ActiveJobs(ctx context.Context, ref string) ([]site.Job, error) {
	st, err := o.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	jobs, err := o.Store.ActiveJobs(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	running := make([]site.Job, 0, len(jobs))
	for i := range jobs {
		markLost(&jobs[i])
		if jobs[i].Status == site.JobRunning {
			running = append(running, jobs[i])
		}
	}
	return running, nil
}

// StopJob asks a publish or a copy to stop.
func (o Ops) StopJob(ctx context.Context, actor sitesvc.Actor, ref, id string) error {
	st, err := o.Find(ctx, ref)
	if err != nil {
		return err
	}
	if _, err := o.See(ctx, actor, st); err != nil {
		return err
	}
	job, err := o.Store.Job(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case job.SiteID != st.ID, job.Own() && !job.For(actor.Email):
		return site.ErrNoJob
	case !job.Own():
		if err := o.MayEdit(ctx, actor, st); err != nil {
			return err
		}
	}
	return o.Store.StopJob(ctx, id)
}
