package ephttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
)

// lastProd resolves each endpoint in the environments it knows, "" naming the
// last, prod, as an application's endpoints resolve (#2696).
type lastProd struct {
	*runner
	envs map[string]bool
}

// Resolve is the last environment, as eprun.Runner's is.
func (l *lastProd) Resolve(ctx context.Context, name string) (*eprun.Target, error) {
	return l.ResolveIn(ctx, name, "")
}

func (l *lastProd) ResolveIn(ctx context.Context, name, env string) (*eprun.Target, error) {
	if env == "" {
		env = "prod"
	}
	if !l.envs[env] {
		return nil, eprun.ErrNoEnvironment
	}
	t, err := l.runner.Resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	cp := *t
	cp.Environment = env
	return &cp, nil
}

func challengeFixture(envs ...string) (*fixture, *Handler) {
	f := newFixture()
	known := map[string]bool{}
	for _, e := range envs {
		known[e] = true
	}
	h := &Handler{Runner: &lastProd{runner: f.runner, envs: known}, Checker: f.checker}
	f.mux = http.NewServeMux()
	h.Mount(f.mux)
	return f, h
}

// A challenge is issued for the environment the submission will run in, and
// an answer is checked against the environment the request runs in (#3031).
func TestChallenge_InTheEnvironment(t *testing.T) {
	f, _ := challengeFixture("dev")

	rec := f.do("GET", "/environments/dev/botcheck/challenge?endpoint=contact", nil, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"default/contact@dev"}, f.checker.issued, "the challenge is bound to dev")

	assert.Equal(t, http.StatusNotFound, f.do("GET", "/environments/qa/botcheck/challenge?endpoint=contact", nil, "").Code,
		"an environment the application lacks has no challenge")
	assert.Equal(t, http.StatusNotFound, f.do("GET", "/botcheck/challenge?endpoint=contact", nil, "").Code,
		"the last environment, prod, holds no release with the script")

	pre := http.Header{"Origin": {"https://forms.example.com"}, "Access-Control-Request-Method": {"GET"}}
	assert.Equal(t, http.StatusNoContent, f.do("OPTIONS", "/environments/dev/botcheck/challenge?endpoint=contact", pre, "").Code)

	rec = f.do("POST", "/environments/dev/endpoints/contact/1", http.Header{HeaderBotCheck: {"good"}}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"default/contact@dev"}, f.checker.verified, "the answer is checked against dev")
}

// Without an environment the platform address resolves the last, as before.
func TestChallenge_LastEnvironmentByDefault(t *testing.T) {
	f, _ := challengeFixture("dev", "prod")
	require.Equal(t, http.StatusOK, f.do("GET", "/botcheck/challenge?endpoint=contact", nil, "").Code)
	assert.Equal(t, []string{"default/contact@prod"}, f.checker.issued)
	require.Equal(t, http.StatusOK, f.do("POST", "/endpoints/contact/1", http.Header{HeaderBotCheck: {"good"}}, "").Code)
	assert.Equal(t, []string{"default/contact@prod"}, f.checker.verified)
}

// Each environment's challenges are counted in a bucket of their own.
func TestChallenge_RateIsPerEnvironment(t *testing.T) {
	f, _ := challengeFixture("dev", "prod")
	f.runner.bindings["contact"].RateLimit = 1
	assert.Equal(t, http.StatusOK, f.do("GET", "/environments/dev/botcheck/challenge?endpoint=contact", nil, "").Code)
	assert.Equal(t, http.StatusTooManyRequests, f.do("GET", "/environments/dev/botcheck/challenge?endpoint=contact", nil, "").Code)
	assert.Equal(t, http.StatusOK, f.do("GET", "/environments/prod/botcheck/challenge?endpoint=contact", nil, "").Code,
		"prod's challenges are not spent by dev's")
}

// A site environment's address resolves the challenge in the application
// environment its route names, and refuses an endpoint of another
// application.
func TestServeChallenge(t *testing.T) {
	f, h := challengeFixture("dev")
	serve := func(route PageRoute) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet,
			"http://my-site--dev.pages.example.com/botcheck/challenge?endpoint=contact", http.NoBody)
		rec := httptest.NewRecorder()
		h.ServeChallenge(rec, req, route)
		return rec
	}
	rec := serve(PageRoute{Environment: "dev"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"default/contact@dev"}, f.checker.issued)
	assert.Equal(t, http.StatusNotFound, serve(PageRoute{Application: "app_other", Environment: "dev"}).Code,
		"an endpoint of another application answers as if it did not exist")
	assert.Equal(t, http.StatusNotFound, serve(PageRoute{Environment: "qa"}).Code)
}

func TestCheckScope(t *testing.T) {
	b := binding("contact", "bot_check")
	assert.Equal(t, "contact", checkScope(&eprun.Target{Binding: b}), "outside an application, the name alone")
	assert.Equal(t, "contact@dev", checkScope(&eprun.Target{Binding: b, Environment: "dev"}))
}

func TestServeSolver(t *testing.T) {
	rec := httptest.NewRecorder()
	ServeSolver(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/botcheck/solver.js", http.NoBody))
	assert.Equal(t, "text/javascript; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Body.String(), "/environments/")
}
