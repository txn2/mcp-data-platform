// Package siterequests is the requests for approval of one site as its
// managers read them (#3380): what each asked for, who decided it, and
// carrying out an approved one from the request itself.
package siterequests

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// What a request asks for.
const (
	KindPromote  = "promote"
	KindRedirect = "redirect"
	KindFolder   = "folder"
	KindPublic   = "public_domain"
	KindSignIn   = "application_sign_in"
)

// declinedFor is how long a declined request is listed.
const declinedFor = 30 * 24 * time.Hour

// Request is one request about the site.
type Request struct {
	ID   string `json:"id" example:"apr_0f3c9d2e"`
	Kind string `json:"kind" enums:"promote,redirect,folder,public_domain,application_sign_in"`
	// Environment is the one it changes; Domain is set for a public_domain.
	Environment string `json:"environment,omitempty"`
	Domain      string `json:"domain,omitempty"`
	Release     int    `json:"release,omitempty"`
	RedirectTo  string `json:"redirect_to,omitempty"`
	KeepPath    bool   `json:"keep_path,omitempty"`
	// Folders are the changes of a folder request, one sentence each.
	Folders     []string  `json:"folders,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	RequestedBy string    `json:"requested_by"`
	RequestedAt time.Time `json:"requested_at"`
	// Status is pending, approved (and not carried out yet) or denied.
	Status    string     `json:"status" enums:"pending,approved,denied"`
	DecidedBy string     `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	Comment   string     `json:"comment,omitempty"`

	stamp string
}

// Approvals reads the queue.
type Approvals interface {
	List(ctx context.Context, f approval.Filter) ([]approval.Request, error)
}

// Domains reads a site's domains.
type Domains interface {
	SiteDomains(ctx context.Context, siteID string) ([]site.Domain, error)
}

// Service lists and carries out.
type Service struct {
	Approvals Approvals
	Domains   Domains
	DB        *sql.DB
	Ops       siteenv.Ops
}

// Open is what still waits on somebody at the site: requests nobody decided,
// approved ones nobody carried out, and those declined lately that email has
// not hidden. The newest of each change stands for the ones before it.
func (s *Service) Open(ctx context.Context, st *site.Site, email string) ([]Request, error) {
	var (
		all    []approval.Request
		hidden map[string]bool
		now    = standing{st: st}
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		all, err = s.Approvals.List(gctx, approval.Filter{Site: st.Name, Kind: approval.KindSite, Limit: approval.MaxLimit})
		return err
	})
	g.Go(func() (err error) {
		now.domains, err = s.Domains.SiteDomains(gctx, st.ID)
		return err
	})
	g.Go(func() (err error) {
		hidden, err = s.hidden(gctx, st.ID, email)
		return err
	})
	g.Go(func() (err error) {
		now.moved, err = s.moved(gctx, st.ID)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the requests of a site: %w", err)
	}
	slices.SortStableFunc(all, func(a, b approval.Request) int { return b.CreatedAt.Compare(a.CreatedAt) })
	out, seen := []Request{}, map[string]bool{}
	for i := range all {
		r, ok := requestOf(&all[i])
		key := r.Kind + " " + all[i].Target
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		if !hidden[r.ID] && now.open(&r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// requestOf is a request of the queue as the site shows it, false for one that
// is not about a site.
func requestOf(a *approval.Request) (Request, bool) {
	r := Request{
		ID: a.ID, Environment: a.Target, Reason: a.Reason, RequestedBy: a.RequesterEmail, RequestedAt: a.CreatedAt,
		Status: a.Status, DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt, Comment: a.DecisionComment, stamp: a.SourceSHA256,
	}
	switch a.Purpose {
	case approval.PurposeSitePromote:
		r.Kind, r.Release = KindPromote, a.Version
	case approval.PurposeSiteRedirect:
		r.Kind = KindRedirect
		r.RedirectTo, r.KeepPath = redirectOf(a.SourceSHA256)
	case approval.PurposeSiteFolder:
		r.Kind, r.Folders = KindFolder, strings.Split(a.Rendering, "\n")
	case approval.PurposeSitePublic:
		r.Kind, r.Domain, r.Environment = KindPublic, a.Target, ""
	case approval.PurposeSiteApplication:
		r.Kind = KindSignIn
	default:
		return r, false
	}
	return r, true
}

// redirectOf reads the target and path rule a redirect's stamp fixes
// (sitestatus.Stamp).
func redirectOf(stamp string) (target string, keepPath bool) {
	rest, _ := strings.CutPrefix(stamp, "redirect:")
	keep, target, _ := strings.Cut(rest, ":")
	keepPath, _ = strconv.ParseBool(keep)
	return target, keepPath
}

// standing is the site as it is now, which says whether a request still
// matters.
type standing struct {
	st      *site.Site
	domains []site.Domain
	// moved is when each environment last changed its release or status.
	moved map[string]time.Time
}

func (n standing) open(r *Request) bool {
	there := n.fill(r)
	switch r.Status {
	case approval.StatusPending:
		return there
	case approval.StatusDenied:
		return r.DecidedAt != nil && time.Since(*r.DecidedAt) < declinedFor
	case approval.StatusApproved:
		return there && n.toDo(r)
	default:
		return false
	}
}

// fill adds the environment a domain opens, and reports whether what the
// request is about is still there.
func (n standing) fill(r *Request) bool {
	if r.Kind != KindPublic {
		return n.st.Environment(r.Environment) != nil
	}
	d := n.domain(r.Domain)
	if d == nil {
		return false
	}
	r.Environment = d.Environment
	return true
}

func (n standing) domain(host string) *site.Domain {
	i := slices.IndexFunc(n.domains, func(d site.Domain) bool { return d.Hostname == host })
	if i < 0 {
		return nil
	}
	return &n.domains[i]
}

// releaseBefore is what the environment before env serves, 0 for nothing.
func (n standing) releaseBefore(env string) int {
	if prev := n.st.Previous(env); prev != nil {
		return prev.Release
	}
	return 0
}

// toDo reports whether an approved request can still be carried out: nothing
// it was asked against has changed, and it has not been carried out.
func (n standing) toDo(r *Request) bool {
	env := n.st.Environment(r.Environment)
	if env == nil || r.DecidedAt == nil {
		return false
	}
	still := !n.moved[env.Name].After(*r.DecidedAt)
	switch r.Kind {
	case KindPromote:
		return still && env.Release != r.Release && n.releaseBefore(env.Name) == r.Release
	case KindRedirect:
		return still
	case KindFolder:
		return r.stamp == siteenv.FoldersStamp(env.FoldersChangedAt, r.Folders)
	case KindSignIn:
		return env.Access != site.AccessApplication
	default:
		return n.toOpen(r)
	}
}

// toOpen reports whether the domain of a request is still to be opened, and is
// as it was when that was asked.
func (n standing) toOpen(r *Request) bool {
	d := n.domain(r.Domain)
	return !d.Public && d.PublicStamp() == r.stamp
}

// errNothingToDo refuses to carry out a request that waits, was declined, or
// no longer fits the site.
var errNothingToDo = &sitesvc.RefusedError{Msg: "This request can no longer be carried out. It is not approved, or the site was changed since. Ask again if the change is still wanted."}

// CarryOut makes the change an approved request asked for, by the rules the
// change itself has: the request says only what to do.
func (s *Service) CarryOut(ctx context.Context, actor sitesvc.Actor, ref, id string) (*Request, error) {
	st, err := s.Ops.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.Ops.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	list, err := s.Open(ctx, st, "")
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(r Request) bool { return r.ID == id })
	if i < 0 || list[i].Status != approval.StatusApproved {
		return nil, errNothingToDo
	}
	done, err := s.carry(ctx, actor, st, &list[i])
	if err != nil {
		return nil, err
	}
	if done != siteenv.StatusDone {
		return nil, errNothingToDo
	}
	return &list[i], nil
}

// carry makes the change and answers its status.
func (s *Service) carry(ctx context.Context, actor sitesvc.Actor, st *site.Site, r *Request) (string, error) {
	switch r.Kind {
	case KindPromote:
		out, err := s.Ops.Promote(ctx, actor, sitesvc.PromoteRequest{Site: st.ID, To: r.Environment, Release: r.Release, Reason: r.Reason})
		if err != nil {
			return "", err
		}
		return out.Status, nil
	case KindRedirect:
		out, err := s.Ops.SetStatus(ctx, actor, st.ID, r.Environment, siteenv.StatusChange{
			Status: site.StatusRedirect, RedirectTo: r.RedirectTo, KeepPath: r.KeepPath, Reason: r.Reason,
		})
		if err != nil {
			return "", err
		}
		return out.Status, nil
	case KindFolder:
		changes, err := folderChanges(st, r)
		if err != nil {
			return "", err
		}
		return s.set(ctx, actor, st, r, sitesvc.EnvironmentChange{Folders: changes, Reason: r.Reason})
	case KindSignIn:
		access := site.AccessApplication
		return s.set(ctx, actor, st, r, sitesvc.EnvironmentChange{Access: &access, Reason: r.Reason})
	default:
		out, err := s.Ops.SetDomainAccess(ctx, actor, r.Domain, true, r.Reason)
		if err != nil {
			return "", err
		}
		return out.Status, nil
	}
}

func (s *Service) set(ctx context.Context, actor sitesvc.Actor, st *site.Site, r *Request, c sitesvc.EnvironmentChange) (string, error) {
	out, err := s.Ops.SetEnvironment(ctx, actor, st.ID, r.Environment, c)
	if err != nil {
		return "", err
	}
	return out.Status, nil
}

// folderChanges reads a folder request's sentences back into the changes they
// say. Each begins with what the environment serves now, which is known: the
// request's stamp was compared with the environment before.
func folderChanges(st *site.Site, r *Request) ([]site.FolderChange, error) {
	out := make([]site.FolderChange, 0, len(r.Folders))
	for _, said := range r.Folders {
		c, ok := folderChange(st, r.Environment, said)
		if !ok {
			return nil, errNothingToDo
		}
		out = append(out, c)
	}
	return out, nil
}

func folderChange(st *site.Site, env, said string) (site.FolderChange, bool) {
	for _, f := range st.FoldersOf(env) {
		from := site.Mount{Scope: f.Scope, ScopeID: f.ScopeID, Folder: f.Folder}
		to, ok := strings.CutPrefix(said, fmt.Sprintf("%s from %s to ", f.Prefix, from.Library()))
		if !ok {
			continue
		}
		to, asPages := strings.CutSuffix(to, " as pages")
		to, asFiles := strings.CutSuffix(to, " as files")
		library, folder, ok := strings.Cut(to, ":")
		scope, scopeID, _ := strings.Cut(library, "/")
		c := site.FolderChange{Prefix: f.Prefix, Scope: scope, ScopeID: scopeID, Folder: folder}
		if asPages || asFiles {
			c.Content = &asPages
		}
		return c, ok
	}
	return site.FolderChange{}, false
}

// moved is when each environment last changed what it answers.
func (s *Service) moved(ctx context.Context, siteID string) (map[string]time.Time, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT environment, MAX(created_at) FROM site_deployments
		 WHERE site_id = $1 AND removed_at IS NULL AND action <> 'rename' GROUP BY environment`, siteID)
	if err != nil {
		return nil, fmt.Errorf("reading when environments changed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]time.Time{}
	for rows.Next() {
		var env string
		var at time.Time
		if err := rows.Scan(&env, &at); err != nil {
			return nil, fmt.Errorf("reading when an environment changed: %w", err)
		}
		out[env] = at
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading when environments changed: %w", err)
	}
	return out, nil
}

func (s *Service) hidden(ctx context.Context, siteID, email string) (map[string]bool, error) {
	out := map[string]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT request_id FROM site_requests_hidden WHERE site_id = $1 AND email = $2`, siteID, site.NormalizeEmail(email))
	if err != nil {
		return nil, fmt.Errorf("reading hidden requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading a hidden request: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading hidden requests: %w", err)
	}
	return out, nil
}

// Hide leaves a declined request out of email's list, or shows it again.
func (s *Service) Hide(ctx context.Context, st *site.Site, email, id string, hide bool) error {
	list, err := s.Open(ctx, st, "")
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(r Request) bool { return r.ID == id && r.Status == approval.StatusDenied }) {
		return &sitesvc.RefusedError{Msg: "Only a declined request can be hidden."}
	}
	q := `DELETE FROM site_requests_hidden WHERE site_id = $1 AND email = $2 AND request_id = $3`
	if hide {
		q = `INSERT INTO site_requests_hidden (site_id, email, request_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	}
	if _, err := s.DB.ExecContext(ctx, q, st.ID, site.NormalizeEmail(email), id); err != nil {
		return fmt.Errorf("hiding a request: %w", err)
	}
	return nil
}
