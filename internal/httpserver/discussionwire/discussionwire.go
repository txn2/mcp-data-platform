// Package discussionwire assembles what a discussion holds beside its text
// (#3595, #3596) from the platform: the portal gives it who opens what, and the
// resource library, mounted after the portal, its files and the caller's claims
// on them.
package discussionwire

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/platform/iam"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/portal/topics"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Platform is what the assembly reads.
type Platform interface {
	DB() *sql.DB
	PersonaRegistry() *persona.Registry
	PortalThreadStore() threads.ThreadStore
	AddSweeps(sweeps ...retention.Sweep)
}

// Shared is what the discussions have in common with the rest of the portal.
type Shared struct {
	Reach *threadreach.Reach
	// Steps takes a change to a topic back, and People is everyone who signed in,
	// for the Leads a persona stands for.
	Steps   *undo.Steps
	People  roster.Read
	Scanner filescan.Config
	// Search is what finds the topics of projects, and PortalBase the address of
	// the portal in what it finds, "" for none.
	Search     *knowledge.Router
	PortalBase string
}

// Discussions is the discussions of one server, empty until Portal.
type Discussions struct{ svc *discussion.Service }

// Portal builds the service over who opens what, and hands it to the portal with
// the topics of projects (#3597). Without a database there are no discussions.
func (d *Discussions) Portal(deps *portal.Deps, p Platform, with Shared) {
	if d == nil || p.DB() == nil || p.PortalThreadStore() == nil {
		return
	}
	personas := iam.PersonasForRoles(p.PersonaRegistry())
	d.svc = discussion.New(discussion.Config{
		DB: p.DB(), Threads: p.PortalThreadStore(), Reach: with.Reach, Scanner: filescan.New(p.DB(), with.Scanner),
		Leads: func(ctx context.Context, u *access.User, projectID string) bool {
			return accessreqwire.Leads(ctx, u.Email, personas(u.Roles), projectID)
		},
	})
	deps.Discussion = d.svc
	projects := &project.Service{Repo: projectstore.New(p.DB())}
	topicsOf := topics.New(topics.Config{
		DB: p.DB(), Threads: p.PortalThreadStore(), Reach: with.Reach, Discussion: d.svc, Steps: with.Steps,
		Leads: func(ctx context.Context, projectID string) ([]string, error) {
			return leadsOf(ctx, projects, with.People, projectID)
		},
	})
	deps.Topics = topicsOf
	with.Search.AddTopics(finds(topicsOf, with.PortalBase))
}

// finds answers a search with the topics its caller finds.
func finds(from *topics.Service, base string) knowledge.TopicSearch {
	return func(ctx context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
		found, err := from.Find(ctx, &access.User{UserID: q.Caller.UserID, Email: q.Caller.Email, Roles: q.Caller.Roles}, strings.TrimSpace(q.Intent), q.Limit)
		if err != nil {
			return nil, fmt.Errorf("the topics of projects: %w", err)
		}
		out := make([]knowledge.Hit, 0, len(found))
		for i, f := range found {
			out = append(out, topicHit(f, i, base))
		}
		return out, nil
	}
}

// topicHit is a topic as search answers it at rank, 0 the first.
func topicHit(f topics.Found, rank int, base string) knowledge.Hit {
	h := knowledge.Hit{
		Text: f.Title + "\nTopic in " + f.Project, Source: knowledge.SourceFeedback, Ref: f.ID, Score: 1 / float64(rank+1),
		Match: knowledge.MatchText, Names: []string{f.Title}, Status: "open", CapturedBy: f.StartedBy,
	}
	if f.Excerpt != "" {
		h.Text += ": " + f.Excerpt
	}
	if f.Closed {
		h.Status = "closed"
	}
	if base != "" {
		h.PortalURL = strings.TrimRight(base, "/") + "/portal" + topics.PagePath(f.ProjectID, f.ID)
	}
	return h
}

// leadsOf is the addresses of a project's Leads, the people of a persona that
// leads it among them.
func leadsOf(ctx context.Context, projects *project.Service, people roster.Read, projectID string) ([]string, error) {
	lines, err := projects.LeadLines(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("the leads of a project: %w", err)
	}
	all, err := people(ctx)
	if err != nil {
		return nil, fmt.Errorf("the people who lead a project: %w", err)
	}
	var out []string
	for _, who := range roster.Of(all).On(lines) {
		out = append(out, who.Email)
	}
	return out, nil
}

// Service is the discussions, whose files the chats of projects are kept with
// (#3602), nil where there are none.
func (d *Discussions) Service() *discussion.Service {
	if d == nil {
		return nil
	}
	return d.svc
}

// Mount serves the routes behind wrap.
func (d *Discussions) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if d != nil && d.svc != nil {
		d.svc.Mount(mux, wrap)
	}
}

// Library gives the discussions the resource library their files are kept in,
// has its upload route ask them where such a file goes, and has the files nobody
// posts deleted.
func (d *Discussions) Library(p Platform, files *resource.Deps, claims resource.ClaimsExtractor) {
	if d == nil || d.svc == nil {
		return
	}
	d.svc.Keep(*files, claims)
	files.Discussion, files.AdmitRevision = d.svc.Place, d.svc.Scan()
	p.AddSweeps(retention.DiscussionUploads(d.svc.Sweep)...)
}
