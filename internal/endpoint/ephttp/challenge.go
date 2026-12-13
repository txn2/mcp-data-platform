package ephttp

import (
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// checkScope is what a bot check challenge and its answer are bound to: the
// endpoint, and the application environment it resolved in (#3031). An
// answer solved for one environment, which may have a weaker check or a
// lower rate, is refused in another. An endpoint outside an application has
// no environment and is bound to its name alone, as before.
func checkScope(t *eprun.Target) string {
	if t.Environment == "" {
		return t.Binding.Name
	}
	return t.Binding.Name + "@" + t.Environment
}

// challenge issues the challenge of the bot check a bot_check endpoint names,
// answering the cross-origin request a page on an allowed origin sends for
// it. /environments/{env}/botcheck/challenge resolves the endpoint in env, as
// /environments/{env}/endpoints/ does; /botcheck/challenge in the
// application's last environment.
func (h *Handler) challenge(w http.ResponseWriter, r *http.Request) {
	h.challengeIn(w, r, r.PathValue("env"), "")
}

// ServeChallenge answers /botcheck/challenge on a site environment's own
// address (#3031): the endpoint resolves where that address's /endpoints/
// calls resolve, the application environment route names, and an endpoint of
// another application answers as if it did not exist.
func (h *Handler) ServeChallenge(w http.ResponseWriter, r *http.Request, route PageRoute) {
	h.challengeIn(w, r, route.Environment, route.Application)
}

// challengeIn issues a challenge for the endpoint the query names, resolved
// in env. A non-empty application refuses an endpoint of any other.
func (h *Handler) challengeIn(w http.ResponseWriter, r *http.Request, env, application string) {
	t, ok := h.resolve(w, r, r.URL.Query().Get("endpoint"), env)
	if !ok {
		return
	}
	b := t.Binding
	if b.AuthMode != epbinding.AuthBotCheck || (application != "" && t.ApplicationID() != application) {
		httpjson.WriteError(w, http.StatusNotFound, "no bot_check endpoint has this name")
		return
	}
	if !cors(w, r, b, t.Form, h.siteOrigin(r, t)) {
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// A challenge is a bucket of its own at the endpoint's rate, so fetching
	// one does not spend the request it guards; each environment has its own.
	if !h.endpointLimits.allow(b.Name, b.RateLimit, challengeKey+"@"+t.Environment) {
		tooMany(w, r, b.RateLimit)
		return
	}
	ch, err := h.Checker.Issue(r.Context(), b.BotCheck, checkScope(t))
	if err != nil {
		slog.WarnContext(r.Context(), "endpoint: issuing a bot check challenge failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, "a bot check challenge could not be issued")
		return
	}
	w.Header().Set(headerCacheControl, "no-store")
	httpjson.WriteJSON(w, http.StatusOK, ch)
}

// ServeSolver serves the browser script a page answers a bot check with, on
// the platform's address and on a site environment's own (#3031).
func ServeSolver(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set(headerCacheControl, "public, max-age=3600")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(botcheck.SolverJS)
}
