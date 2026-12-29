package memoryapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/memory"
)

// oneStore holds one record, and compares versions as the real store does.
type oneStore struct {
	fakeLister
	rec     memory.Record
	readErr error
	saveErr error
	// between is done after the record was read for a change.
	between func(*memory.Record)
	updates []memory.RecordUpdate
}

func (s *oneStore) Get(_ context.Context, id string) (*memory.Record, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	if id != s.rec.ID {
		return nil, memory.ErrRecordNotFound
	}
	rec := s.rec
	if s.between != nil {
		s.between(&s.rec)
	}
	return &rec, nil
}

func (s *oneStore) Update(ctx context.Context, _ string, u memory.RecordUpdate) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	by, at := s.rec.LastChange()
	if err := memory.CheckVersion(ctx, s.rec.Version(), by, at); u.Based && err != nil {
		return err
	}
	s.updates = append(s.updates, u)
	if u.Content != "" {
		s.rec.Content = u.Content
	}
	if u.Status != "" {
		s.rec.Status = u.Status
	}
	return nil
}

// ask sends what is "METHOD /path" of the records.
func ask(t *testing.T, s *oneStore, what, version, body string) *httptest.ResponseRecorder {
	t.Helper()
	method, path, _ := strings.Cut(what, " ")
	mux := http.NewServeMux()
	Register(mux, Config{Records: s, Changes: s, Actor: func(*http.Request) string { return "dana@example.com" }})
	r := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/memory/records"+path, strings.NewReader(body))
	if version != "" {
		r.Header.Set("If-Match", `"`+version+`"`)
	}
	w := httptest.NewRecorder()
	basedon.Guard("/api/v1/", mux).ServeHTTP(w, r)
	return w
}

func anns(meta map[string]any) *oneStore {
	return &oneStore{rec: memory.Record{ID: "m1", CreatedBy: "ann@example.com", Content: "Call the tool list_tables first.", Status: memory.StatusActive, Metadata: meta}}
}

func TestCorrectAndForget(t *testing.T) {
	s := anns(nil)
	version := s.rec.Version()
	w := ask(t, s, http.MethodGet+" /m1", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), version)

	w = ask(t, s, http.MethodPatch+" /m1", version, `{"content":"  Call the tool search first.\r\n"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Call the tool search first.", s.rec.Content)

	for path, method := range map[string]string{"/m1": http.MethodPatch, "/m1/forget": http.MethodPost} {
		w = ask(t, s, method+" "+path, version, `{"confidence":"low"}`)
		assert.Equal(t, http.StatusConflict, w.Code, path)
		assert.Contains(t, w.Body.String(), s.rec.Version(), "the refusal names the version there is")
	}
	assert.Len(t, s.updates, 1, "a refused change writes nothing")

	require.Equal(t, http.StatusOK, ask(t, s, http.MethodPost+" /m1/forget", s.rec.Version(), "").Code)
	assert.Equal(t, memory.StatusArchived, s.rec.Status)
	assert.Equal(t, http.StatusConflict, ask(t, s, http.MethodPost+" /m1/forget", "", "").Code, "one that is archived is not changed")
}

func TestCorrect_Refusals(t *testing.T) {
	for _, body := range []string{`{}`, `not json`, `{"content":"Short"}`, `{"category":"nonsense"}`, `{"confidence":"sure"}`} {
		s := anns(nil)
		assert.Equal(t, http.StatusBadRequest, ask(t, s, http.MethodPatch+" /m1", "", body).Code, body)
		assert.Empty(t, s.updates, body)
	}
	assert.Equal(t, http.StatusNotFound, ask(t, anns(nil), http.MethodPatch+" /other", "", `{"confidence":"low"}`).Code)

	const change = `{"content":"Call the tool search first."}`
	reviewed := anns(map[string]any{memory.MetaKeyInsightStatus: memory.InsightStatusApplied})
	w := ask(t, reviewed, http.MethodPatch+" /m1", "", change)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "memory_capture")

	// Approved after it was read, with no version sent: what was approved stays.
	raced := anns(nil)
	raced.between = func(r *memory.Record) {
		r.Metadata = map[string]any{memory.MetaKeyInsightStatus: memory.InsightStatusApproved}
	}
	assert.Equal(t, http.StatusConflict, ask(t, raced, http.MethodPatch+" /m1", "", change).Code)
	assert.Empty(t, raced.updates)

	for _, broken := range []*oneStore{{readErr: errors.New("db down")}, {rec: anns(nil).rec, saveErr: errors.New("db down")}} {
		w := ask(t, broken, http.MethodPatch+" /m1", "", change)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "db down")
	}
}

func TestRegister_NoChanger(t *testing.T) {
	assert.Equal(t, http.StatusNotFound, serve(t, Config{Records: twoAuthors()}, "/api/v1/admin/memory/records/m1").Code)
}
