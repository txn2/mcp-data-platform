// Package calendarwire assembles the calendar (#3657) from the work of projects
// and the schedules of automations.
package calendarwire

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/automation/calendar"
	"github.com/txn2/mcp-data-platform/internal/automation/schedlist"
	"github.com/txn2/mcp-data-platform/internal/httpserver/automationwire"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Mount serves the calendar behind wrap. actor is the signed-in caller.
func Mount(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, work *workitem.Service, actor func(context.Context) (project.Actor, bool)) {
	calendar.Mount(mux, wrap, calendar.Deps{
		Actor: func(r *http.Request) (project.Actor, bool) { return actor(r.Context()) },
		Work:  &worklist.Service{DB: p.DB(), Work: work, Now: time.Now},
		Runs:  schedlist.Deps{DB: p.DB(), Problems: automationwire.Problems(p), Now: time.Now},
		Automations: func(ctx context.Context) bool {
			return portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/scripts/list")
		},
	})
}
