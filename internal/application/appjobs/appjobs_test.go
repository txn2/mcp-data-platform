package appjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

type memory struct {
	mu    sync.Mutex
	jobs  map[string]*Job
	order []string
	steps []application.Step
	fail  error
}

func (m *memory) Start(_ context.Context, j *Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := *j
	m.jobs[j.ID], m.order = &kept, append(m.order, j.ID)
	return m.fail
}

func (m *memory) Step(_ context.Context, id string, s application.Step) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steps = append(m.steps, s)
	m.jobs[id].Step, m.jobs[id].Done, m.jobs[id].Of = s.Name, s.Done, s.Of
	return m.fail
}

func (m *memory) Finish(ctx context.Context, id string, end Ended) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.jobs[id].Status, m.jobs[id].Detail, m.jobs[id].Answer, m.jobs[id].FinishedAt = end.Status, end.Detail, &end.Answer, &now
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("finishing a job: %w", err)
	}
	return nil
}

func (m *memory) Get(_ context.Context, id string) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	if j := m.jobs[id]; j != nil {
		out := *j
		return &out, nil
	}
	return nil, application.ErrNotFound
}

func (m *memory) Latest(_ context.Context, app string) (*Job, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.order {
		if j := *m.jobs[id]; j.Application == app {
			return &j, true, m.fail
		}
	}
	return nil, false, m.fail
}

func who(r *http.Request) string { return r.Header.Get("X-User") }

func mounted(next http.HandlerFunc) (*memory, *http.ServeMux) {
	store := &memory{jobs: map[string]*Job{}}
	j := New(store, who)
	mux := http.NewServeMux()
	mux.Handle("POST /apps/{app}/release", j.Async(next))
	mux.Handle("POST /apps/{app}/environments/{env}/promote", j.Async(next))
	mux.Handle("POST /apps/{app}/parts", j.Async(next))
	mux.Handle("POST /apps/import", j.Async(next))
	j.Mount(mux, func(h http.Handler) http.Handler { return h }, func(r *http.Request) bool { return who(r) == "admin" })
	return store, mux
}

// call asks for a route, "POST /apps/import", as user.
func call(ctx context.Context, mux http.Handler, route, user, body string) *httptest.ResponseRecorder {
	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	r.Header.Set("Prefer", "respond-async")
	r.Header.Set("X-User", user)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func jobIn(t *testing.T, w *httptest.ResponseRecorder) Job {
	t.Helper()
	var j Job
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &j), w.Body.String())
	return j
}

// A long request goes on after its connection ended, tells its steps and that
// it still runs, and keeps what its route answered for who started it.
func TestAsync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		_, mux := mounted(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			application.Enter(r.Context(), application.StepMigrations, 1, 2)
			<-gate
			if r.Context().Err() != nil {
				httpjson.WriteError(w, http.StatusInternalServerError, "canceled")
				return
			}
			httpjson.WriteJSON(w, http.StatusOK, map[string]string{"got": string(body)})
		})
		ctx, gone := context.WithCancel(context.Background())
		w := call(ctx, mux, "POST /apps/shop/environments/prod/promote", "dana", `{"x":1}`)
		gone()
		require.Equal(t, http.StatusAccepted, w.Code)
		job := jobIn(t, w)
		assert.Equal(t, "promote", job.Kind)
		assert.Equal(t, []string{"shop", "prod", StatusRunning}, []string{job.Application, job.Environment, job.Status})

		time.Sleep(25 * time.Second)
		read := func(user string) *httptest.ResponseRecorder {
			return call(context.Background(), mux, "GET /api/v1/portal/application-jobs/"+job.ID, user, "")
		}
		now := jobIn(t, read("dana"))
		assert.Equal(t, application.StepMigrations, now.Step)
		assert.Equal(t, []int{1, 2}, []int{now.Done, now.Of})

		close(gate)
		synctest.Wait()
		done := jobIn(t, read("dana"))
		assert.Equal(t, StatusDone, done.Status)
		require.NotNil(t, done.Answer)
		assert.JSONEq(t, `{"got":"{\"x\":1}"}`, string(done.Answer.Body))
		assert.Nil(t, jobIn(t, read("admin")).Answer, "the answer is for who started it")
		assert.Equal(t, http.StatusNotFound, read("joe").Code, "a member learns of no job of someone else")
		assert.Equal(t, http.StatusUnauthorized, read("").Code)
	})
}

// A route that fails or panics leaves a failed job that says why to who may
// know it.
func TestAsync_Failures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		panics := false
		store, mux := mounted(func(w http.ResponseWriter, _ *http.Request) {
			if panics {
				panic("no")
			}
			httpjson.WriteError(w, http.StatusUnprocessableEntity, "migration 4 failed")
		})
		require.Equal(t, http.StatusAccepted, call(context.Background(), mux, "POST /apps/import", "dana", `{"bundle":{"application":{"name":"gift-planner"}}}`).Code)
		synctest.Wait()
		last := func(user, app string) *Job {
			w := call(context.Background(), mux, "GET /api/v1/portal/applications/"+app+"/job", user, "")
			require.Equal(t, http.StatusOK, w.Code)
			var out lastJob
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
			return out.Job
		}
		assert.Equal(t, StatusFailed, last("dana", "gift-planner").Status)
		assert.Equal(t, "migration 4 failed", last("admin", "gift-planner").Detail)
		assert.Empty(t, last("joe", "gift-planner").Detail)
		assert.Nil(t, last("joe", "other"))

		panics = true
		job := jobIn(t, call(context.Background(), mux, "POST /apps/shop/release", "dana", ""))
		synctest.Wait()
		assert.Equal(t, "it stopped because of an error in the platform", store.jobs[job.ID].Detail)

		store.fail = errors.New("down")
		assert.Equal(t, http.StatusInternalServerError, call(context.Background(), mux, "POST /apps/shop/release", "dana", "").Code)
		assert.Equal(t, http.StatusInternalServerError, call(context.Background(), mux, "GET /api/v1/portal/application-jobs/x", "dana", "").Code)
		assert.Equal(t, http.StatusInternalServerError, call(context.Background(), mux, "GET /api/v1/portal/applications/shop/job", "dana", "").Code)
	})
}

// Everything else runs as it did, and one replica runs so many at once.
func TestAsync_OnlyLongRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		_, mux := mounted(func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("app") == "slow" {
				<-gate
			}
			httpjson.WriteJSON(w, http.StatusOK, "now")
		})
		assert.Equal(t, http.StatusOK, call(context.Background(), mux, "POST /apps/shop/parts", "dana", "").Code)
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/apps/shop/release", http.NoBody)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		assert.Equal(t, http.StatusOK, w.Code, "without the header")
		assert.Equal(t, http.StatusUnauthorized, call(context.Background(), mux, "POST /apps/shop/release", "", "").Code)
		for range atOnce {
			require.Equal(t, http.StatusAccepted, call(context.Background(), mux, "POST /apps/slow/release", "dana", "").Code)
		}
		assert.Equal(t, http.StatusServiceUnavailable, call(context.Background(), mux, "POST /apps/slow/release", "dana", "").Code)
		close(gate)
		synctest.Wait()
		assert.Equal(t, http.StatusAccepted, call(context.Background(), mux, "POST /apps/slow/release", "dana", "").Code)
		assert.Equal(t, http.StatusRequestEntityTooLarge, call(context.Background(), mux, "POST /apps/import", "dana", strings.Repeat(" ", maxBody+1)).Code)
	})
}
