package webhookapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

type fakeService struct {
	sources   map[string]whsource.Source
	err       error
	created   whsource.Source
	updated   whadmin.Update
	overview  whadmin.Overview
	source    string
	span      time.Duration
	step      time.Duration
	asked     whadmin.Span
	marks     []whimap.Mark
	marksErr  error
	repair    *whimap.RepairRecord
	repairErr error
	listener  whpgstate.State
	listErr   error
	reread    whimap.Reread
	rereadReq whadmin.RereadRequest
	rereadErr error
	latest    *whimap.Reread
	latestErr error
	health    []whadmin.SourceOverview
}

func (f *fakeService) Reread(_ context.Context, name string, req whadmin.RereadRequest) (whimap.Reread, error) {
	f.source, f.rereadReq = name, req
	return f.reread, f.rereadErr
}

func (f *fakeService) LatestReread(context.Context, string) (*whimap.Reread, error) {
	return f.latest, f.latestErr
}

func (f *fakeService) SourcesHealth(_ context.Context, source string) ([]whadmin.SourceOverview, error) {
	f.source = source
	return f.health, f.err
}

func (f *fakeService) Listener(_ context.Context, _ string) (whpgstate.State, error) {
	return f.listener, f.listErr
}

func (f *fakeService) Marks(_ context.Context, _ string) ([]whimap.Mark, error) {
	return f.marks, f.marksErr
}

func (f *fakeService) AttachmentRepair(_ context.Context, _ string) (*whimap.RepairRecord, error) {
	return f.repair, f.repairErr
}

func (f *fakeService) Overview(_ context.Context, source string, span whadmin.Span) (whadmin.Overview, error) {
	f.source, f.span, f.step, f.asked = source, span.Back, span.Step, span
	return f.overview, f.err
}

func (f *fakeService) List(context.Context) ([]whsource.Source, error) {
	out := make([]whsource.Source, 0, len(f.sources))
	for _, s := range f.sources {
		out = append(out, s)
	}
	return out, f.err
}

func (f *fakeService) Get(_ context.Context, name string) (whsource.Source, whstore.Status, error) {
	if f.err != nil {
		return whsource.Source{}, whstore.Status{}, f.err
	}
	s, ok := f.sources[name]
	if !ok {
		return whsource.Source{}, whstore.Status{}, whadmin.ErrNotFound
	}
	return s, whstore.Status{Pending: 1, Rejections: []whstore.Rejection{}}, nil
}

func (f *fakeService) Create(_ context.Context, s whsource.Source) (whsource.Source, error) {
	f.created = s
	return s, f.err
}

func (f *fakeService) Update(_ context.Context, name string, u whadmin.Update) (whsource.Source, error) {
	f.updated = u
	return f.sources[name], f.err
}

func (f *fakeService) Delete(context.Context, string) error { return f.err }

func (*fakeService) Warnings(_ context.Context, src whsource.Source) []string {
	if src.Name == "slow" {
		return []string{"reading the partitions took 57 s"}
	}
	return []string{}
}

func (f *fakeService) SyncPartitions(_ context.Context, name string) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.sources[name]; !ok {
		return whadmin.ErrNotFound
	}
	f.source = name
	return nil
}

const base = sourcesPath

// wrapped counts the requests the admin authentication saw.
var wrapped int

func newMux(svc Service) *http.ServeMux {
	mux := http.NewServeMux()
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped++
			h.ServeHTTP(w, r)
		})
	}
	Register(mux, wrap, Config{Service: svc, Author: func(*http.Request) string { return "admin@example.com" }})
	return mux
}

func do(mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
	return rec
}

var stored = whsource.Source{
	Name: "esp", Enabled: true, Connection: "scratch",
	Auth: whsource.Auth{
		Mode: whsource.AuthHMAC, Secret: "s3cret", PreviousSecret: "old",
		PreviousUntil: time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC), SignatureHeader: "X-Sig",
	},
}

func TestListAndGetNeverCarrySecrets(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"esp": stored}}
	mux := newMux(svc)

	rec := do(mux, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "s3cret")
	assert.NotContains(t, rec.Body.String(), `"old"`)
	var list SourceList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Sources, 1)
	v := list.Sources[0]
	assert.True(t, v.Auth.SecretSet)
	require.NotNil(t, v.Auth.PreviousUntil)
	assert.Equal(t, "/hooks/esp", v.Path)
	assert.Equal(t, "webhook_esp", v.Table)

	rec = do(mux, http.MethodGet, base+"/esp", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "s3cret")
	var detail SourceDetail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	assert.Equal(t, 1, detail.Status.Pending)

	assert.Equal(t, http.StatusNotFound, do(mux, http.MethodGet, base+"/nope", "").Code)

	empty := newMux(&fakeService{sources: map[string]whsource.Source{}})
	rec = do(empty, http.MethodGet, base, "")
	assert.JSONEq(t, `{"sources":[]}`, rec.Body.String(), "no sources is an empty list, never null")

	failing := newMux(&fakeService{err: errors.New("db down")})
	assert.Equal(t, http.StatusInternalServerError, do(failing, http.MethodGet, base, "").Code)
}

func TestCreate(t *testing.T) {
	svc := &fakeService{}
	mux := newMux(svc)
	rec := do(mux, http.MethodPost, base,
		`{"name":"esp","connection":"scratch","auth":{"mode":"hmac","secret":"k","signature_header":"X-Sig"},"config":{"buffer_limit":100}}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.True(t, svc.created.Enabled, "a source is enabled unless the body says otherwise")
	assert.Equal(t, "k", svc.created.Auth.Secret)
	assert.Equal(t, 100, svc.created.Config.BufferLimit)
	assert.Equal(t, "admin@example.com", svc.created.CreatedBy)
	assert.NotContains(t, rec.Body.String(), `"k"`)

	rec = do(mux, http.MethodPost, base, `{"name":"x","enabled":false,"auth":{"mode":"hmac"}}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.False(t, svc.created.Enabled)

	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPost, base, `{"unknown":1}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPost, base, `{"name":"a"} {"name":"b"}`).Code)
	assert.NotZero(t, wrapped, "every route is behind the admin authentication")
}

func TestUpdateAndDelete(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"esp": stored}}
	mux := newMux(svc)
	rec := do(mux, http.MethodPut, base+"/esp",
		`{"enabled":false,"auth":{"mode":"hmac","secret":"new","signature_header":"X-Sig"},"rotation_overlap_seconds":3600}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, time.Hour, svc.updated.RotationOverlap)
	require.NotNil(t, svc.updated.Enabled)
	assert.False(t, *svc.updated.Enabled)
	assert.Equal(t, "new", svc.updated.Auth.Secret)
	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPut, base+"/esp", `nope`).Code)

	assert.Equal(t, http.StatusNoContent, do(mux, http.MethodDelete, base+"/esp", "").Code)
}

func TestErrorMapping(t *testing.T) {
	cases := map[error]int{
		whadmin.ErrNotFound:                         http.StatusNotFound,
		whadmin.ErrExists:                           http.StatusConflict,
		fmt.Errorf("x: %w", whadmin.ErrNameTaken):   http.StatusConflict,
		fmt.Errorf("x: %w", whsource.ErrInvalid):    http.StatusBadRequest,
		fmt.Errorf("x: %w", whadmin.ErrUnusable):    http.StatusBadRequest,
		whtable.ErrNoScratchTarget:                  http.StatusBadRequest,
		whtable.ErrReadOnly:                         http.StatusBadRequest,
		errors.New("pq: connection refused secret"): http.StatusInternalServerError,
	}
	for err, want := range cases {
		mux := newMux(&fakeService{err: err, sources: map[string]whsource.Source{"esp": stored}})
		rec := do(mux, http.MethodDelete, base+"/esp", "")
		assert.Equal(t, want, rec.Code, err.Error())
		if want == http.StatusInternalServerError {
			assert.NotContains(t, rec.Body.String(), "pq:", "an unexpected failure is not echoed")
		}
	}
	mux := newMux(&fakeService{err: whadmin.ErrExists})
	assert.Equal(t, http.StatusConflict, do(mux, http.MethodPost, base, `{"name":"esp"}`).Code)
	mux = newMux(&fakeService{err: whadmin.ErrNotFound})
	assert.Equal(t, http.StatusNotFound, do(mux, http.MethodPut, base+"/esp", `{}`).Code)
}

func TestRegisterWithoutService(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{})
	assert.Equal(t, http.StatusNotFound, do(mux, http.MethodGet, base, "").Code)
}

// TestSyncPartitionsRoute: the repair answers 204, a source that does not
// exist 404, a connection with no scratch target 400, and an engine failure
// 503 carrying what the engine said.
func TestSyncPartitionsRoute(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"esp": stored}}
	mux := newMux(svc)
	assert.Equal(t, http.StatusNoContent, do(mux, http.MethodPost, base+"/esp/sync-partitions", "").Code)
	assert.Equal(t, "esp", svc.source)
	assert.Equal(t, http.StatusNotFound, do(mux, http.MethodPost, base+"/nope/sync-partitions", "").Code)

	svc.err = whtable.ErrNoScratchTarget
	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPost, base+"/esp/sync-partitions", "").Code)

	svc.err = errors.New("listing timed out")
	rec := do(mux, http.MethodPost, base+"/esp/sync-partitions", "")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), "listing timed out")
}

// TestSaveAnswersWithWarnings: a create and a change carry the service's
// warnings beside the source; a list and a read carry none.
func TestSaveAnswersWithWarnings(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"slow": {Name: "slow", Connection: "scratch"}}}
	mux := newMux(svc)
	body := `{"name":"slow","connection":"scratch","auth":{"mode":"hmac","secret":"k","signature_header":"X-Sig"}}`
	rec := do(mux, http.MethodPost, base, body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"warnings":["reading the partitions took 57 s"]`)

	rec = do(mux, http.MethodPut, base+"/slow", `{"auth":{"mode":"hmac","signature_header":"X-Sig"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"warnings":["reading the partitions took 57 s"]`)

	rec = do(mux, http.MethodGet, base, "")
	assert.NotContains(t, rec.Body.String(), "warnings")
}

func TestGet_IMAPSourceCarriesItsFolders(t *testing.T) {
	inbox := whsource.Source{
		Name: "inbox", Enabled: true, Connection: "scratch",
		Auth:   whsource.Auth{Mode: whsource.AuthIMAP, Username: "platform", Secret: "pw"},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com", Folders: []string{"INBOX"}}},
	}
	svc := &fakeService{
		sources: map[string]whsource.Source{"inbox": inbox, "esp": stored},
		marks:   []whimap.Mark{{Folder: "INBOX", LastUID: 7, Stored: 5, HiddenNotAllowed: 2}},
	}
	mux := newMux(svc)

	rec := do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/inbox", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var detail map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	assert.Empty(t, detail["path"], "a polled mailbox has no receiving path")
	folders, ok := detail["imap"].([]any)
	require.True(t, ok, rec.Body.String())
	require.Len(t, folders, 1)
	assert.Equal(t, map[string]any{
		"folder": "INBOX", "uid_validity": float64(0), "last_uid": float64(7), "stored": float64(5),
		"hidden_not_allowed": float64(2), "hidden_unauthenticated": float64(0),
	}, folders[0])
	assert.NotContains(t, rec.Body.String(), `"pw"`, "the mailbox password is never read back")
	assert.NotContains(t, rec.Body.String(), `"attachment_repair"`, "absent until the repair has run")

	// #2836: once the repair has run, the page reads what it did.
	svc.repair = &whimap.RepairRecord{
		RepairedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC), Moved: 1, Removed: 1, RemovedFiles: 2,
		Report: whimap.RepairReport{
			Moved:   []whimap.FolderMove{{From: "a/inbox-7-3", To: "a/0123456789abcdef"}},
			Removed: []whimap.RemovedFolder{{Folder: "a/inbox-9-3", Files: 2}}, Kept: []string{},
		},
	}
	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/inbox", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	repair, ok := detail["attachment_repair"].(map[string]any)
	require.True(t, ok, rec.Body.String())
	assert.Equal(t, float64(2), repair["removed_files"])
	svc.repairErr = errors.New("db down")
	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/inbox", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	svc.repairErr = nil

	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/esp", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), `"imap"`, "an http source has no folders")
	assert.Contains(t, rec.Body.String(), `"/hooks/esp"`)

	svc.marksErr = errors.New("db down")
	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/inbox", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestGet_PostgresSourceCarriesItsListener(t *testing.T) {
	outbox := whsource.Source{
		Name: "orders-outbox", Enabled: true, Connection: "scratch",
		Config: whsource.Config{Input: whsource.InputPostgres, Postgres: &whsource.Postgres{Connection: "orders", Mode: whsource.PostgresOutbox, Table: "public.outbox"}},
	}
	svc := &fakeService{
		sources:  map[string]whsource.Source{"orders-outbox": outbox, "esp": stored},
		listener: whpgstate.State{Replica: "platform-0", Delivered: 12, Rejected: 1},
	}
	mux := newMux(svc)

	rec := do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/orders-outbox", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var detail map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	assert.Equal(t, map[string]any{"replica": "platform-0", "delivered": float64(12), "rejected": float64(1)}, detail["postgres"])
	source, _ := detail["source"].(map[string]any)
	assert.Empty(t, source["path"], "a database is not posted to")

	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/esp", "")
	assert.NotContains(t, rec.Body.String(), `"postgres"`, "an http source has no listener")

	svc.listErr = errors.New("db down")
	rec = do(mux, http.MethodGet, "/api/v1/admin/webhooks/sources/orders-outbox", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

// The answer to an unexpected failure says to read the server log, so the log
// holds the cause, on one line whatever the cause repeats.
func TestUnexpectedFailureIsLogged(t *testing.T) {
	var buf bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	mux := newMux(&fakeService{err: errors.New("deleting the source's folders\nforged"), sources: map[string]whsource.Source{"esp": stored}})
	require.Equal(t, http.StatusInternalServerError, do(mux, http.MethodDelete, base+"/esp", "").Code)
	assert.Contains(t, buf.String(), "deleting the source's folders")
	assert.Equal(t, 1, strings.Count(buf.String(), "\n"))
}
