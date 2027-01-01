// Package plannedwire assembles what is planned in projects: their dates (#3592)
// and the planned work and dates of a Timeline (#3594, #3598).
package plannedwire

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/planhttp"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Plans is the dates and the planned work of projects.
type Plans struct {
	Dates *projectdate.Service
	work  *planned.Service
	actor func(context.Context) (project.Actor, bool)
}

// New is those of a deployment. What was changed can be taken back with steps.
func New(p *platform.Platform, projects *project.Service, steps *undo.Steps, actor func(context.Context) (project.Actor, bool)) *Plans {
	dates := &projectdate.Service{DB: p.DB(), Projects: projects, Steps: steps, Secrets: secretscan.Detector{Known: platformfeedbackwire.KnownValues(p)}}
	dates.Register(actor)
	return &Plans{Dates: dates, work: &planned.Service{DB: p.DB(), Projects: projects, Dates: dates}, actor: actor}
}

// Ahead has a project's history say how far it is planned, and is that history
// with what is planned before it, as an agent reads it.
func (p *Plans) Ahead(history *timeline.Service) *planned.History {
	history.NextDay = p.work.NextDay
	return &planned.History{Past: history, Planned: p.work}
}

// Mount serves the routes behind wrap.
func (p *Plans) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	(&planhttp.API{Dates: p.Dates, Planned: p.work, Actor: p.actor}).Register(mux, wrap)
	(&notifyhttp.MyTimeline{DB: p.work.DB, UserEmail: p.email, NextDay: p.nextDay}).Mount(mux, wrap)
}

// email is the address of the caller, "" for nobody or for one without.
func (p *Plans) email(r *http.Request) string {
	who, _ := p.actor(r.Context())
	return who.Email
}

// nextDay is how far ahead something of the caller's own is planned.
func (p *Plans) nextDay(ctx context.Context, today string) (string, error) {
	who, _ := p.actor(ctx)
	day, err := p.work.NextDay(ctx, who, "", false, today)
	if err != nil {
		return "", fmt.Errorf("read how far a person's work is planned: %w", err)
	}
	return day, nil
}
