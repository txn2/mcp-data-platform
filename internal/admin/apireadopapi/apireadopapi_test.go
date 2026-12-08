package apireadopapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type marks struct {
	ops []apireadop.Operation
	err error
}

func (m *marks) List(context.Context, string) ([]apireadop.Operation, error) {
	return append([]apireadop.Operation{}, m.ops...), m.err
}

func (m *marks) Add(_ context.Context, _, method, path, by string) error {
	m.ops = append(m.ops, apireadop.Operation{Method: method, Path: path, AddedBy: by})
	return m.err
}

func (m *marks) Remove(_ context.Context, _, method, path string) (bool, error) {
	for i, o := range m.ops {
		if o.Method == method && o.Path == path {
			m.ops = append(m.ops[:i], m.ops[i+1:]...)
			return true, m.err
		}
	}
	return false, m.err
}

type rows struct {
	seen []middleware.AuditEvent
	err  error
}

func (a *rows) Log(_ context.Context, e middleware.AuditEvent) error {
	a.seen = append(a.seen, e)
	return a.err
}

const base = "/api/v1/admin/connection-instances/api/crm/read-operations"

func do(mux http.Handler, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, strings.NewReader(body)))
	return rec
}

func mount(cfg Config) *http.ServeMux {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, cfg)
	return mux
}

func TestMarks(t *testing.T) {
	m, a := &marks{}, &rows{err: errors.New("audit down")}
	mux := mount(Config{Marks: m, Audit: a, Mutable: true, Author: func(*http.Request) string { return "sam@example.com" }})
	assert.JSONEq(t, `{"operations":[]}`, do(mux, "GET", base, "").Body.String())

	rec := do(mux, "POST", base, `{"method":"post","path":"/reports/search"}`)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body)
	assert.Contains(t, rec.Body.String(), "sam@example.com")
	for _, bad := range []string{`{`, `{"method":"GET","path":"/x"}`, `{"nope":1}`} {
		assert.Equal(t, http.StatusBadRequest, do(mux, "POST", base, bad).Code)
	}
	assert.Equal(t, http.StatusNotFound, do(mux, "DELETE", base+"?method=POST&path=/other", "").Code)
	assert.Equal(t, http.StatusOK, do(mux, "DELETE", base+"?method=POST&path=/reports/search", "").Code)
	assert.Len(t, a.seen, 2, "each change is audited")
	assert.Equal(t, toolAdd, a.seen[0].ToolName)
	assert.Equal(t, "crm", a.seen[0].Connection)

	m.err = errors.New("db down")
	assert.Equal(t, http.StatusInternalServerError, do(mux, "GET", base, "").Code)
	assert.Equal(t, http.StatusInternalServerError, do(mux, "POST", base, `{"method":"POST","path":"/x"}`).Code)
	assert.Equal(t, http.StatusInternalServerError, do(mux, "DELETE", base+"?method=POST&path=/x", "").Code)
	assert.Equal(t, "db down", a.seen[len(a.seen)-1].ErrorMessage)
}

func TestAReadOnlyAdminAPIChangesNoMark(t *testing.T) {
	mux := mount(Config{Marks: &marks{}})
	assert.Equal(t, http.StatusOK, do(mux, "GET", base, "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, do(mux, "POST", base, "{}").Code)
	assert.Equal(t, http.StatusNotFound, do(mount(Config{}), "GET", base, "").Code)
}
