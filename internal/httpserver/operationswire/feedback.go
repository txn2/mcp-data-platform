package operationswire

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/platformfeedbackapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/buildinfo"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// keepingRelease bounds the one write at the start.
const keepingRelease = 5 * time.Second

// feedback mounts the pages of Platform feedback (#3498 to #3501). Without a
// database they say that nothing is recorded.
func (of parts) feedback(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	if of.db == nil || of.steps == nil {
		platformfeedbackapi.Register(mux, auth, &platformfeedbackapi.Config{})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), keepingRelease)
	defer cancel()
	if err := platformfeedbackapi.Ran(ctx, of.db, buildinfo.Version); err != nil {
		slog.Warn("the release that runs was not kept", "error", logsan.SanitizeForLog(err.Error()))
	}
	posts := platformfeedbackwire.Service(of.p, nil)
	platformfeedbackapi.Register(mux, auth, &platformfeedbackapi.Config{
		DB: of.db, Admin: of.admin, Version: platformfeedbackapi.ReleaseName(buildinfo.Version),
		Settings:     func(ctx context.Context) platformfeedback.Settings { return posts.Settings(ctx).Value },
		PersonaTitle: func(name string) string { return personaTitle(of.p, name) },
		Trail:        adminchange.Trail{Audit: of.p.Audit().Logger(), Steps: of.steps, DB: of.db},
	})
}

func personaTitle(p *platform.Platform, name string) string {
	if found, ok := p.PersonaRegistry().Get(name); ok {
		return found.DisplayName
	}
	return ""
}
