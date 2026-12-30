package sitehttp

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteaccount"
	"github.com/txn2/mcp-data-platform/internal/site/sitecrawl"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// maxSourceLabel bounds what a release records it came from.
const maxSourceLabel = 512

// publish handles POST /api/v1/portal/sites/{site}/publish.
//
// @Summary      Publish a release
// @Description  Publishes a managed-resource archive or folder, or the objects under a prefix of a bucket on an S3 connection (from_bucket: connection, bucket, prefix; the connection must be one the caller's persona may use and the bucket inside its bucket_prefix, refused here before a job starts), as a new release, in the background. Each object is a file at its path under the prefix, and the release limits apply. The answer is the job to follow; it continues if the caller goes away.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string       true  "Site name or id"
// @Param        body  body      PublishBody  true  "What to publish"
// @Success      202   {object}  site.Job
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/publish [post]
func (a *portalAPI) publish(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in PublishBody
	if !decode(w, r, &in) {
		return
	}
	src := a.d.Runtime.Sources
	if src == nil {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "this deployment has no managed resources to publish from")
		return
	}
	if publishSources(in) != 1 {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "publish names one source: an archive, a folder or from_bucket")
		return
	}
	if len(in.Source) > maxSourceLabel {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "source: too long")
		return
	}
	// Someone who may not publish here learns nothing of a source's
	// connection or bucket: the site is checked before the source is.
	if err := a.svc().MayPublish(r.Context(), c.actor, r.PathValue(paramSite), in.Environment); err != nil {
		fail(w, r, err)
		return
	}
	read, label, err := publishReader(r.Context(), src, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	job, err := a.ops().StartPublish(r.Context(), c.actor, siteenv.PublishJob{
		Site: r.PathValue(paramSite), Environment: in.Environment, Note: in.Note, Source: cmp.Or(in.Source, label), Read: read,
	})
	a.record(r.Context(), c, sitetool.CmdPublish, map[string]any{paramSite: r.PathValue(paramSite), paramEnv: in.Environment}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

// publishSources counts the sources a publish names.
func publishSources(in PublishBody) int {
	n := 0
	for _, set := range []bool{in.Archive != "", in.Folder != "", in.FromBucket != nil} {
		if set {
			n++
		}
	}
	return n
}

// publishReader is what the publish job reads its files with, and what the
// release says it came from. A bucket the caller cannot read is refused here,
// before a job is started for it.
func publishReader(ctx context.Context, src sitetool.Sources, in PublishBody) (read func(context.Context) ([]sitesvc.InputFile, error), source string, err error) {
	switch {
	case in.FromBucket != nil:
		bs, ok := src.(sitetool.BucketSources)
		if !ok {
			return nil, "", &sitesvc.RefusedError{Msg: "this deployment cannot publish from a bucket"}
		}
		from := *in.FromBucket
		if err := bs.CheckBucket(ctx, from); err != nil {
			return nil, "", err
		}
		return func(ctx context.Context) ([]sitesvc.InputFile, error) {
			return bs.Bucket(ctx, from)
		}, from.String(), nil
	case in.Archive != "":
		return func(ctx context.Context) ([]sitesvc.InputFile, error) {
			return src.Archive(ctx, in.Archive)
		}, in.Archive, nil
	}
	return func(ctx context.Context) ([]sitesvc.InputFile, error) {
		return src.Folder(ctx, in.Scope, in.ScopeID, in.Folder)
	}, in.Folder, nil
}

// copySite handles POST /api/v1/portal/sites/{site}/copy.
//
// @Summary      Copy an existing site
// @Description  Copies a site into a new release, in the background, keeping its URLs. The destination is held to the egress guard, so a private address is refused. Bounds may be lowered, never raised past the deployment's.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string    true  "Site name or id"
// @Param        body  body      CopyBody  true  "What to copy"
// @Success      202   {object}  site.Job
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/copy [post]
func (a *portalAPI) copySite(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in CopyBody
	if !decode(w, r, &in) {
		return
	}
	crawler := a.d.Runtime.Crawler
	if crawler == nil {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "this deployment cannot copy a site")
		return
	}
	limits := a.limits()
	job, err := a.ops().StartCopy(r.Context(), c.actor, siteenv.CopyJob{
		Site: r.PathValue(paramSite), Environment: in.Environment, Note: in.Note, Source: "crawl " + sitecrawl.SourceOf(in.URL),
		Copy: func(ctx context.Context, progress func(siteenv.CopyStats) bool) (*siteenv.CopyResult, error) {
			got, err := crawler.Crawl(ctx, sitecrawl.Request{
				Start: in.URL, FormMap: in.FormMap, PortalURL: a.d.Runtime.PortalURL, Progress: progress,
				MaxPages: lowered(in.MaxPages, limits.CrawlMaxPages), MaxBytes: lowered(in.MaxBytes, limits.CrawlMaxBytes),
			})
			if err != nil {
				return nil, err
			}
			return &siteenv.CopyResult{Files: got.Files, Pages: got.Pages, Redirects: got.Redirects, Skipped: got.Skipped, Forms: got.Forms, LeftOver: got.LeftOver}, nil
		},
	})
	a.record(r.Context(), c, sitetool.CmdCrawl, map[string]any{paramSite: r.PathValue(paramSite), paramEnv: in.Environment, "source": sitecrawl.SourceOf(in.URL)}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

// lowered is asked when it is a positive bound under limit, otherwise limit.
func lowered[T cmp.Ordered](asked, limit T) T {
	var zero T
	if asked > zero && asked < limit {
		return asked
	}
	return limit
}

// forms handles GET /api/v1/portal/sites/{site}/forms.
//
// @Summary      Forms a copied site can post to
// @Description  The endpoints of this deployment that are forms, for someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  FormList
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/forms [get]
func (a *portalAPI) forms(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	if err := a.svc().MayPublish(r.Context(), c.actor, r.PathValue(paramSite), ""); err != nil {
		fail(w, r, err)
		return
	}
	out := FormList{Forms: []string{}}
	if a.d.Forms != nil {
		names, err := a.d.Forms(r.Context())
		if err != nil {
			fail(w, r, err)
			return
		}
		out.Forms = names
	}
	writeJSON(w, http.StatusOK, out)
}

// jobs handles GET /api/v1/portal/sites/{site}/jobs.
//
// @Summary      A site's running jobs
// @Description  The publishes and copies still running on the site. Someone who does not manage the site sees those to the environments they can open, without their source.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  JobList
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/jobs [get]
func (a *portalAPI) jobs(w http.ResponseWriter, r *http.Request) {
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	list, err := a.ops().ActiveJobs(r.Context(), r.PathValue(paramSite))
	if err != nil {
		fail(w, r, err)
		return
	}
	list = slices.DeleteFunc(list, func(j site.Job) bool { return !ss.scope.sees(j.Environment) })
	if list == nil {
		list = []site.Job{}
	}
	for i := range list {
		list[i] = ss.scope.jobView(list[i])
	}
	writeJSON(w, http.StatusOK, JobList{Jobs: list})
}

// job handles GET /api/v1/portal/sites/{site}/jobs/{id}.
//
// @Summary      A publish or copy
// @Description  Its phase and counts while it runs; its release, what it could not copy and why, or its error once it ends.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Param        id    path      string  true  "Job id"
// @Success      200   {object}  site.Job
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/jobs/{id} [get]
func (a *portalAPI) job(w http.ResponseWriter, r *http.Request) {
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	j, err := a.ops().JobOf(r.Context(), r.PathValue(paramSite), r.PathValue("id"))
	if err == nil && (!ss.scope.sees(j.Environment) || !j.For(ss.email)) {
		err = site.ErrNoJob
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ss.scope.jobView(*j))
}

// jobView is a job as the caller may see it: its source, like a release's, is
// for the managers.
func (s envScope) jobView(j site.Job) site.Job {
	if !s.manage {
		j.Source = ""
	}
	return j
}

// stopJob handles POST /api/v1/portal/sites/{site}/jobs/{id}/stop.
//
// @Summary      Stop a copy
// @Description  Asks a running copy to stop; it stops at its next address.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        id    path  string  true  "Job id"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/jobs/{id}/stop [post]
func (a *portalAPI) stopJob(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	if err := a.ops().StopJob(r.Context(), c.actor, r.PathValue(paramSite), r.PathValue("id")); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// promote handles POST /api/v1/portal/sites/{site}/promote.
//
// @Summary      Promote a release
// @Description  Points an environment at the release the one before it serves. With release, the one that was looked at, nothing is promoted when that environment serves another one now: 409 with both. Without it, what it serves now is promoted. Where the environment requires approval, a non-administrator's promote files a request and is finished by promoting again once it is approved.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string       true  "Site name or id"
// @Param        body  body      PromoteBody  true  "The move"
// @Success      200   {object}  MovedRelease
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Newer
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/promote [post]
func (a *portalAPI) promote(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in PromoteBody
	if !decode(w, r, &in) {
		return
	}
	before := a.before(r)
	out, err := a.ops().Promote(r.Context(), c.actor, sitesvc.PromoteRequest{
		Site: r.PathValue(paramSite), From: in.From, To: in.To, Release: in.Release, Reason: in.Reason,
	})
	a.record(r.Context(), c, sitetool.CmdPromote, map[string]any{paramSite: r.PathValue(paramSite), "to": in.To}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, MovedRelease{Promoted: out, Undo: a.wayBack(r.Context(), c, before, siteundo.Touched{Releases: []string{out.Environment}})})
}

// rollback handles POST /api/v1/portal/sites/{site}/rollback.
//
// @Summary      Roll back an environment
// @Description  Points an environment at a release it served before, the one before the current when none is named.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string        true  "Site name or id"
// @Param        body  body      RollbackBody  true  "The move"
// @Success      200   {object}  MovedRelease
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/rollback [post]
func (a *portalAPI) rollback(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in RollbackBody
	if !decode(w, r, &in) {
		return
	}
	before := a.before(r)
	out, err := a.ops().Rollback(r.Context(), c.actor, r.PathValue(paramSite), in.Environment, in.Release)
	a.record(r.Context(), c, sitetool.CmdRollback, map[string]any{paramSite: r.PathValue(paramSite), paramEnv: in.Environment}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, MovedRelease{Promoted: out, Undo: a.wayBack(r.Context(), c, before, siteundo.Touched{Releases: []string{out.Environment}})})
}

// setEnvironment handles PUT /api/v1/portal/sites/{site}/environments/{name}.
//
// @Summary      Create or change an environment
// @Description  Creates the environment, or changes whether everyone internal may open it, who may release into it (who_may_release: anyone who manages the site, agents and scripts included, or people; only an administrator sets anyone), how many releases it keeps (keep_releases: a whole number, 0 for every release, or "default"; the owner and administrators only, since a lower limit removes rollback history at the next sweep). requires_approval, kept by environments that had it before who_may_release, is turned off here by an administrator and never on. status takes it offline (message, back_at: every address answers 503), redirects it (redirect_to, keep_path: every address answers 302) or brings it online; never dev, and the release pointer is untouched. A redirect on an environment that requires approval, by someone who is not an administrator, waits in Approvals (status awaiting_approval) until approved, after which the same request succeeds. rename_to renames an environment between dev and prod, alone, moving every reference to its name.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string           true  "Site name or id"
// @Param        name  path      string           true  "Environment"
// @Param        body  body      EnvironmentBody  true  "The change"
// @Success      200   {object}  EnvironmentResponse
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name} [put]
func (a *portalAPI) setEnvironment(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in EnvironmentBody
	if !decode(w, r, &in) {
		return
	}
	keep, err := site.ParseKeep(in.KeepReleases)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	before := a.before(r)
	out, err := a.changeEnvironment(r, c, in, keep)
	args := map[string]any{paramSite: r.PathValue(paramSite), paramEnv: r.PathValue("name")}
	for k, v := range map[string]string{"status": in.Status, "rename_to": in.RenameTo, "redirect_to": in.RedirectTo, releasepolicy.Key: in.WhoMayRelease} {
		if v != "" {
			args[k] = v
		}
	}
	a.record(r.Context(), c, sitetool.CmdEnvironment, args, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	a.ops().Mark(r.Context(), c.actor, out.Site)
	view, err := a.fullView(r.Context(), c, out.Site)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer := out.response(view)
	name, _ := site.CanonicalEnvironment(cmp.Or(in.RenameTo, r.PathValue("name")))
	answer.Undo, answer.SiteVersion = a.wayBack(r.Context(), c, before, siteundo.Touched{Environments: []string{name}}), out.Site.Version()
	if e := out.Site.Environment(name); e != nil {
		answer.Version = e.Version()
	}
	writeJSON(w, http.StatusOK, answer)
}

// environmentOutcome is what a change to an environment did.
type environmentOutcome struct {
	Site     *site.Site
	Status   string
	Note     string
	Approval *sitesvc.ApprovalRequest
}

// withStatus adds what the change of the status did. Settings that wait for an
// approval still do when the status was changed at once.
func (o *environmentOutcome) withStatus(res *siteenv.StatusResult) {
	o.Site = res.Site
	switch {
	case o.Approval == nil:
		o.Status, o.Approval = res.Status, res.Approval
	case res.Approval != nil:
		o.Note, o.Approval = "Two changes are waiting for approval: the settings and the redirect.", res.Approval
	}
}

func (o *environmentOutcome) response(view SiteView) EnvironmentResponse {
	return EnvironmentResponse{Site: view, Status: o.Status, Note: o.Note, Approval: o.Approval}
}

// changeEnvironment carries out a PUT: a rename alone, or the settings and
// then the status.
func (a *portalAPI) changeEnvironment(r *http.Request, c *caller, in EnvironmentBody, keep site.KeepSetting) (*environmentOutcome, error) {
	ctx, ref, name := r.Context(), r.PathValue(paramSite), r.PathValue("name")
	if err := a.unchangedEnvironment(ctx, c, ref, name); err != nil {
		return nil, err
	}
	if in.RenameTo != "" {
		return a.renameEnvironment(ctx, c, ref, name, in)
	}
	ctx = site.Comparing(ctx, site.OfEnvironment)
	out := &environmentOutcome{Status: sitesvc.StatusDone}
	if in.settings() || in.Status == "" {
		res, err := a.ops().SetEnvironment(ctx, c.actor, ref, name, sitesvc.EnvironmentChange{
			RequiresApproval: in.RequiresApproval, Public: in.Public, InternalView: in.InternalView, SharedCacheSeconds: in.SharedCacheSeconds, Folders: in.Media, Reason: in.Reason, WhoMayRelease: optionalText(in.WhoMayRelease),
			Keep: keep.Keep, KeepDefault: keep.Default, Place: placeOf(in.After), Access: optionalText(in.Access),
		})
		if err != nil {
			return nil, err
		}
		out.Site, out.Status, out.Note, out.Approval = res.Site, res.Status, res.Note, res.Approval
	}
	if in.Status == "" {
		return out, nil
	}
	if out.Site != nil && out.Status == sitesvc.StatusDone {
		ctx = basedon.Without(ctx) // the settings are a newer version
	}
	res, err := a.ops().SetStatus(ctx, c.actor, ref, name, siteenv.StatusChange{
		Status: in.Status, Message: in.Message, BackAt: in.BackAt, RedirectTo: in.RedirectTo, KeepPath: in.KeepPath, Reason: in.Reason,
	})
	if err != nil {
		return nil, err
	}
	out.withStatus(res)
	return out, nil
}

func (a *portalAPI) renameEnvironment(ctx context.Context, c *caller, ref, name string, in EnvironmentBody) (*environmentOutcome, error) {
	if in.settings() || in.Status != "" {
		return nil, &sitesvc.RefusedError{Msg: "rename_to renames the environment and nothing else: change its settings or status in another request"}
	}
	st, err := a.ops().RenameEnvironment(ctx, c.actor, ref, name, in.RenameTo)
	if err != nil {
		return nil, err
	}
	return &environmentOutcome{Site: st, Status: sitesvc.StatusDone}, nil
}

// removeEnvironment handles DELETE /api/v1/portal/sites/{site}/environments/{name}.
//
// @Summary      Remove an environment
// @Description  Removes an environment between dev and prod (#2630). Refused while it has a domain, holds the main address, is a part of an application or has a job running, each naming what to do first; an environment that requires approval is removed only by an administrator. Pending approvals that target it are withdrawn, it is dropped from every share, a share that named only it is deleted, its history is kept marked removed and stops counting toward its release limit, and its address stops answering.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Param        name  path      string  true  "Environment"
// @Success      200   {object}  SiteView
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name} [delete]
func (a *portalAPI) removeEnvironment(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	st, err := a.ops().RemoveEnvironment(r.Context(), c.actor, r.PathValue(paramSite), r.PathValue("name"))
	a.record(r.Context(), c, sitetool.CmdRemoveEnvironment, map[string]any{paramSite: r.PathValue(paramSite), paramEnv: r.PathValue("name")}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := a.fullView(r.Context(), c, st)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// setMainEnvironment handles PUT /api/v1/portal/sites/{site}/main-environment.
//
// @Summary      Move the main address
// @Description  Gives the site's main address, <site>.<pages domain>, to one of its environments, or to none with environment "" (it then answers not found). Every environment keeps its <site>--<env> address. The owner and administrators only.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string               true  "Site name or id"
// @Param        body  body      MainEnvironmentBody  true  "The environment"
// @Success      200   {object}  SiteView
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/main-environment [put]
func (a *portalAPI) setMainEnvironment(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in MainEnvironmentBody
	if !decode(w, r, &in) {
		return
	}
	st, err := a.svc().SetMainEnvironment(r.Context(), c.actor, r.PathValue(paramSite), in.Environment)
	a.record(r.Context(), c, sitetool.CmdUpdate, map[string]any{paramSite: r.PathValue(paramSite), "main_environment": in.Environment}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := a.fullView(r.Context(), c, st)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// fullView is a site as the portal shows it, with its domains read: its name
// and owner alone to someone who can open nothing of it.
func (a *portalAPI) fullView(ctx context.Context, c *caller, st *site.Site) (SiteView, error) {
	seen, err := a.svc().See(ctx, c.actor, st)
	if errors.Is(err, site.ErrNotFound) {
		return named(st), nil
	}
	if err != nil {
		return SiteView{}, err
	}
	domains, err := a.svc().Store.SiteDomains(ctx, st.ID)
	if err != nil {
		return SiteView{}, err
	}
	return a.withRouting(ctx, c, a.view(ctx, seen, domains)), nil
}

// addDomain handles POST /api/v1/portal/sites/{site}/domains.
//
// @Summary      Add a domain
// @Description  Maps a hostname to one of the site's environments, creating the environment when it does not exist (placed by after, #2617). It routes as soon as it is added, private unless public is asked for (#2619); making it public is the owner's or an administrator's, and where the environment requires approval someone who is not an administrator adds it private and a request goes to Approvals. The deployment's administrator adds the ingress.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string      true  "Site name or id"
// @Param        body  body      DomainBody  true  "The domain"
// @Success      201   {object}  siteenv.DomainResult
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains [post]
func (a *portalAPI) addDomain(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in DomainBody
	if !decode(w, r, &in) {
		return
	}
	d, err := a.ops().AddDomainWithRole(r.Context(), c.actor, sitesvc.DomainRequest{
		Hostname: in.Hostname, Site: r.PathValue(paramSite), Environment: in.Environment,
		Public: in.Public, Reason: in.Reason, Place: placeOf(in.After),
	}, siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode})
	a.record(r.Context(), c, sitetool.CmdAddDomain, map[string]any{paramSite: r.PathValue(paramSite), "hostname": in.Hostname}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// setDomainAccess handles PUT /api/v1/portal/sites/{site}/domains/{hostname}.
//
// @Summary      Change a domain's access or role
// @Description  Public opens this one domain to anyone (#2619); every address of the environment on the pages domain keeps asking for a sign-in. Making it public is the owner's or an administrator's, and where the environment requires approval someone who is not an administrator files a request in Approvals and asks again once it is approved. Anyone who manages the site makes a domain private. Primary makes the domain its environment's canonical hostname and mode redirect answers it with a permanent redirect to that primary, path and query kept (#2687); a redirect needs a primary, a primary never redirects, and a primary others redirect to is not given up. Each field left out is left alone.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path      string            true  "Site name or id"
// @Param        hostname  path      string            true  "Hostname"
// @Param        body      body      DomainAccessBody  true  "The access"
// @Success      200       {object}  siteenv.DomainResult
// @Failure      403       {object}  httpjson.ProblemDetail
// @Failure      404       {object}  httpjson.ProblemDetail
// @Failure      422       {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname} [put]
func (a *portalAPI) setDomainAccess(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in DomainAccessBody
	if !decode(w, r, &in) {
		return
	}
	host := r.PathValue("hostname")
	err := a.belongs(r.Context(), c.actor, r.PathValue(paramSite), host)
	var out *siteenv.DomainResult
	if err == nil {
		out, err = a.ops().SetDomain(r.Context(), c.actor, host, siteenv.DomainChange{
			Public: in.Public, Reason: in.Reason, Role: siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode},
		})
	}
	a.record(r.Context(), c, sitetool.CmdSetDomain, map[string]any{paramSite: r.PathValue(paramSite), "hostname": host, "public": in.Public, "primary": in.Primary, "mode": in.Mode}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// placeOf is the place a request names, nil for none.
func placeOf(after string) *site.Place {
	if after == "" {
		return nil
	}
	return &site.Place{After: after}
}

// removeDomain handles DELETE /api/v1/portal/sites/{site}/domains/{hostname}.
//
// @Summary      Remove a domain
// @Description  Stops routing a hostname. The environment and its release do not change. The domains that redirect to a removed primary serve the site themselves (#3453).
// @Tags         Sites
// @Param        site      path  string  true  "Site name or id"
// @Param        hostname  path  string  true  "Hostname"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname} [delete]
func (a *portalAPI) removeDomain(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	host := r.PathValue("hostname")
	err := a.belongs(r.Context(), c.actor, r.PathValue(paramSite), host)
	if err == nil {
		err = a.ops().RemoveDomain(r.Context(), c.actor, host)
	}
	a.record(r.Context(), c, sitetool.CmdRemoveDomain, map[string]any{paramSite: r.PathValue(paramSite), "hostname": host}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// belongs refuses a hostname that is not this site's, so a route naming one
// site cannot act on another's domain, and a site of which the caller can open
// nothing.
func (a *portalAPI) belongs(ctx context.Context, actor sitesvc.Actor, ref, hostname string) error {
	st, err := a.svc().Find(ctx, ref)
	if err != nil {
		return err
	}
	if _, err := a.svc().See(ctx, actor, st); err != nil {
		return err
	}
	d, err := a.svc().Store.Domain(ctx, site.NormalizeHost(hostname))
	if err != nil {
		return err
	}
	if d.SiteID != st.ID {
		return site.ErrNoDomain
	}
	return nil
}

// access handles GET /api/v1/portal/sites/{site}/access.
//
// @Summary      Who has access to a site
// @Description  The owner, the people who can manage the site and the people who can view it. Open to those who manage it.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  AccessList
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access [get]
func (a *portalAPI) access(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	grants, err := a.svc().Grants(r.Context(), c.actor, r.PathValue(paramSite))
	if err != nil {
		fail(w, r, err)
		return
	}
	st, err := a.svc().Find(r.Context(), r.PathValue(paramSite))
	if err != nil {
		fail(w, r, err)
		return
	}
	personas := []string{}
	if a.d.Personas != nil {
		personas = append(personas, a.d.Personas()...)
	}
	writeJSON(w, http.StatusOK, AccessList{Owner: st.OwnerEmail, Grants: grants, Personas: personas, NotSignedIn: siteaccount.NotSignedIn(r.Context(), a.svc().SignedIn, grants)})
}

// grant handles PUT /api/v1/portal/sites/{site}/access. The email is in the
// body, not the path: the API gateway refuses a path holding "@" (#2578).
//
// @Summary      Give someone access
// @Description  Adds a person (email) or a persona, or changes their grant. A view grant names the private environments it opens (none is every one); a persona is always view and is matched against the viewer's persona on every request. Anyone who manages the site shares view access; only its owner and administrators add or change someone who manages it, and that person must be internal. A grant to a person answers account_exists, and a note when no one has signed in at the address yet (#3139); it is never refused for that.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string     true  "Site name or id"
// @Param        body  body      GrantBody  true  "Who, and at what level"
// @Success      200   {object}  GrantAnswer
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access [put]
func (a *portalAPI) grant(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in GrantBody
	if !decode(w, r, &in) {
		return
	}
	before := a.before(r)
	g, err := a.svc().Grant(r.Context(), c.actor, r.PathValue(paramSite), sitesvc.GrantRequest{
		Email: in.Email, Persona: in.Persona, Level: in.Level, Environments: in.Environments,
	})
	a.record(r.Context(), c, sitetool.CmdGrant, map[string]any{
		paramSite: r.PathValue(paramSite), paramEmail: in.Email, "persona": in.Persona, "level": in.Level, "environments": in.Environments,
	}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	if in.Notify && g.Email != "" {
		a.share(r.Context(), c, r.PathValue(paramSite), g)
	}
	writeJSON(w, http.StatusOK, GrantAnswer{Result: siteaccount.Answer(r.Context(), a.svc().SignedIn, g), Undo: a.wayBack(r.Context(), c, before, siteundo.Touched{People: []string{g.Email}, Personas: []string{g.Persona}})})
}

// share emails someone the site's address. It is a courtesy on top of the
// grant: a failure is logged and the grant stands.
func (a *portalAPI) share(ctx context.Context, c *caller, ref string, g *site.Grant) {
	if a.d.Sharer == nil {
		return
	}
	st, err := a.svc().Find(ctx, ref)
	if err != nil {
		return
	}
	err = a.tell(ctx, c.actor, st, g, "")
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(ctx, "sites: emailing a shared site failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// tell emails a person the address of a site they were given access to, with
// what the person who shared it wrote.
func (a *portalAPI) tell(ctx context.Context, actor sitesvc.Actor, st *site.Site, g *site.Grant, message string) error {
	if a.d.Sharer == nil {
		return errNoEmail
	}
	queued, err := a.d.Sharer.Notify(ctx, g.Email, notification.CategoryShare, notification.Payload{
		Kind: notification.KindSite, ItemID: st.ID, ItemTitle: st.Name, Actor: actor.Email, Message: message,
		Link:  shareLink(ctx, a.svc(), st, g),
		About: &notification.About{Kind: notification.KindSite, ID: st.ID}, Access: siteAccess(g.Level),
	})
	if err == nil && !queued {
		return errNotTold
	}
	return err
}

// siteAccess is what an access level is called in an email.
func siteAccess(level string) string {
	if level == site.LevelManage {
		return "editor"
	}
	return "viewer"
}

// errNoEmail is a deployment that sends no notifications, errNotTold a person
// who is not told, as by somebody who told too many people just now.
var (
	errNoEmail = errors.New("this deployment sends no email")
	errNotTold = errors.New("the person was not told")
)

// revoke handles DELETE /api/v1/portal/sites/{site}/access?email=. The email is
// in the query, not the path: the API gateway refuses a path holding "@" (#2578).
//
// @Summary      Remove someone's access
// @Description  Takes effect on their next request. Anyone who manages the site removes someone who can view it; only its owner and administrators remove someone who manages it.
// @Tags         Sites
// @Param        site   path   string  true  "Site name or id"
// @Param        email    query  string  false  "Their email"
// @Param        persona  query  string  false  "A persona, in place of email"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access [delete]
func (a *portalAPI) revoke(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	email, persona := r.URL.Query().Get(paramEmail), r.URL.Query().Get("persona")
	if email == "" && persona == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "email or persona is required")
		return
	}
	err := a.svc().Revoke(r.Context(), c.actor, r.PathValue(paramSite), email, persona)
	a.record(r.Context(), c, sitetool.CmdRevoke, map[string]any{paramSite: r.PathValue(paramSite), paramEmail: email, "persona": persona}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shareLink is the address a share email points at: the first environment
// the grant opens, by its address on the pages domain, where a share applies
// to every environment (#2619).
func shareLink(_ context.Context, svc *sitesvc.Service, st *site.Site, g *site.Grant) string {
	for _, e := range st.Environments {
		if g.Opens(e.Name) {
			if at := svc.Addressing().PagesAddress(st, e.Name); at != "" {
				return at
			}
		}
	}
	return svc.Addressing().OwnAddress(st)
}

// optionalText is a body's text as a change, nil when unset.
func optionalText(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
