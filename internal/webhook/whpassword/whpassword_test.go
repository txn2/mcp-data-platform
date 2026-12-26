package whpassword

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/secretset"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const password = "Mailbox+Pass/word\"42"

var at = time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)

type fakeService struct {
	sources map[string]whsource.Source
	listErr error
	setErr  error
	tryErr  error
	last    whadmin.Entered
}

func (f *fakeService) PasswordsFor(_ context.Context, email string) ([]whsource.Source, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := []whsource.Source{}
	for _, s := range f.sources {
		if whadmin.Setter(s, email) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeService) SetPassword(_ context.Context, name string, in whadmin.Entered) (whsource.Source, error) {
	f.last = in
	if f.setErr != nil {
		return whsource.Source{}, f.setErr
	}
	s, ok := f.sources[name]
	if !ok {
		return whsource.Source{}, whadmin.ErrNotFound
	}
	if !whadmin.Setter(s, in.By) {
		return whsource.Source{}, whadmin.ErrNotSetter
	}
	s.Auth.Secret, s.Auth.SecretSetBy, s.Auth.SecretSetAt = in.Value, in.By, in.At
	f.sources[name] = s
	return s, nil
}

func (f *fakeService) TryPassword(_ context.Context, name, actor string) error {
	if !whadmin.Setter(f.sources[name], actor) {
		return whadmin.ErrNotSetter
	}
	return f.tryErr
}

type memAudit struct{ events []middleware.AuditEvent }

func (m *memAudit) Log(_ context.Context, e middleware.AuditEvent) error {
	m.events = append(m.events, e)
	return nil
}

func source() whsource.Source {
	return whsource.Source{
		Name: "team-inbox", Auth: whsource.Auth{Mode: whsource.AuthIMAP, Username: "lee@example.com", SecretSetter: "lee@example.com"},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "imap.example.com"}},
	}
}

func serve(svc Service, audit *memAudit) *http.ServeMux {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Setter: secretset.Setter{Audit: audit, Source: "portal", Now: func() time.Time { return at }},
		Email: func(r *http.Request) string { return r.Header.Get("X-Email") },
	})
	return mux
}

func do(mux *http.ServeMux, method, path, email, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if email != "" {
		req.Header.Set("X-Email", email)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// forms is every way the password could be written into a sink.
func forms(v string) []string {
	j, _ := json.Marshal(v)
	return []string{v, base64.StdEncoding.EncodeToString([]byte(v)), hex.EncodeToString([]byte(v)), url.QueryEscape(v), url.PathEscape(v), strings.Trim(string(j), `"`)}
}

func assertNoPassword(t *testing.T, text string) {
	t.Helper()
	for _, f := range forms(password) {
		assert.NotContains(t, text, f)
	}
}

func body(v string) string {
	b, _ := json.Marshal(map[string]string{"password": v})
	return string(b)
}

func TestCardsAreTheNamedPersonsOnly(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"team-inbox": source()}}
	mux := serve(svc, &memAudit{})
	rec := do(mux, http.MethodGet, Prefix, "lee@example.com", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var got cardsResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, []Card{{Source: "team-inbox", Username: "lee@example.com", Host: "imap.example.com"}}, got.Cards)

	rec = do(mux, http.MethodGet, Prefix, "pat@example.com", "")
	assert.JSONEq(t, `{"cards":[]}`, rec.Body.String(), "no card for anyone else")
	assert.Equal(t, http.StatusUnauthorized, do(mux, http.MethodGet, Prefix, "", "").Code)

	svc.listErr = errors.New("db down")
	assert.Equal(t, http.StatusInternalServerError, do(mux, http.MethodGet, Prefix, "lee@example.com", "").Code)
}

func TestSetPasswordAnswersOnlyThatItIsSet(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"team-inbox": source()}}
	audit := &memAudit{}
	mux := serve(svc, audit)
	rec := do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", body(password))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var card Card
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &card))
	assert.True(t, card.Set)
	assert.Equal(t, "lee@example.com", card.SetBy)
	assert.Equal(t, at, *card.SetAt)
	assert.Equal(t, password, svc.sources["team-inbox"].Auth.Secret)
	assertNoPassword(t, rec.Body.String())
	require.Len(t, audit.events, 1)
	assert.Equal(t, map[string]any{"kind": "mailbox_password", "name": "team-inbox"}, audit.events[0].Parameters)
	assertNoPassword(t, fmt.Sprintf("%+v", audit.events[0]))

	rec = do(mux, http.MethodGet, Prefix, "lee@example.com", "")
	assertNoPassword(t, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"set":true`)
}

func TestSetPasswordRefusals(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"team-inbox": source()}}
	audit := &memAudit{}
	mux := serve(svc, audit)

	rec := do(mux, http.MethodPut, Prefix+"/team-inbox", "pat@example.com", body(password))
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), notYours)
	assertNoPassword(t, rec.Body.String())
	assertNoPassword(t, fmt.Sprintf("%+v", audit.events))
	assert.Equal(t, http.StatusForbidden, do(mux, http.MethodPut, Prefix+"/none", "lee@example.com", body(password)).Code)

	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", body("")).Code)
	assert.Equal(t, http.StatusBadRequest, do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", "{").Code)
	assert.Equal(t, http.StatusUnauthorized, do(mux, http.MethodPut, Prefix+"/team-inbox", "", body(password)).Code)

	svc.setErr = whadmin.ErrCannotEncrypt
	rec = do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", body(password))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	svc.setErr = errors.New("db down")
	rec = do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", body(password))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assertNoPassword(t, rec.Body.String())
}

func TestRegisterNeedsItsParts(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, Prefix, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestTry says if the password works, to the person it is asked of only, and
// not without end (#3434).
func TestTry(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"team-inbox": source()}}
	mux := serve(svc, &memAudit{})
	path := Prefix + "/team-inbox/try"
	assert.Equal(t, http.StatusUnauthorized, do(mux, http.MethodPost, path, "", "").Code)
	other := do(mux, http.MethodPost, path, "kim@example.com", "")
	assert.Equal(t, http.StatusForbidden, other.Code)
	assert.Equal(t, other.Body.String(), do(mux, http.MethodPost, Prefix+"/nothing/try", "kim@example.com", "").Body.String(), "a mailbox that is not there reads the same")
	for outcome, err := range map[string]error{
		"works": nil, "refused": fmt.Errorf("x: %w", imapmail.ErrLogin), "unreachable": errors.New("dial tcp 10.0.0.4"),
	} {
		svc.tryErr = err
		w := do(mux, http.MethodPost, path, "lee@example.com", "")
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"outcome":"`+outcome+`"`)
		assert.NotContains(t, w.Body.String(), "10.0.0.4")
	}
	svc.tryErr = whadmin.ErrNoPassword
	assert.Equal(t, http.StatusConflict, do(mux, http.MethodPost, path, "lee@example.com", "").Code)
	do(mux, http.MethodPost, path, "lee@example.com", "")
	assert.Equal(t, http.StatusTooManyRequests, do(mux, http.MethodPost, path, "lee@example.com", "").Code)
}

// TestAPasswordIsForTheMailboxThatWasShown: what the person was shown goes
// with the password, and a mailbox that changed meanwhile is said as such.
func TestAPasswordIsForTheMailboxThatWasShown(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{"team-inbox": source()}}
	mux := serve(svc, &memAudit{})
	sent := `{"password":"p-1","host":"imap.example.com","username":"lee@example.com"}`
	require.Equal(t, http.StatusOK, do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", sent).Code)
	assert.Equal(t, []string{"imap.example.com", "lee@example.com"}, []string{svc.last.Host, svc.last.Username})

	for _, err := range []error{whadmin.ErrMovedMailbox, &basedon.StaleError{}} {
		svc.setErr = err
		rec := do(mux, http.MethodPut, Prefix+"/team-inbox", "lee@example.com", sent)
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Contains(t, rec.Body.String(), "so the password was not saved")
	}
}
