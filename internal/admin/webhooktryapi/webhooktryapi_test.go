package webhooktryapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtry"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	stored = "the-stored-secret"
	typed  = "the-typed-secret"
)

type service struct {
	sources []whsource.Source
	looked  []whsource.Source
	look    whimap.Look
	lookErr error
	tables  error
	check   error
}

func (s *service) List(context.Context) ([]whsource.Source, error) { return s.sources, nil }

func (s *service) Look(_ context.Context, src whsource.Source) (whimap.Look, error) {
	s.looked = append(s.looked, src)
	return s.look, s.lookErr
}

func (*service) CanStore(connection string) error {
	return map[string]error{"lake": whtable.ErrReadOnly, "archive": whtable.ErrNoScratchTarget}[connection]
}

func (s *service) CheckConnection(context.Context, string) error { return s.check }

func (s *service) DatabaseTables(context.Context, string) ([]whoutbox.Table, bool, error) {
	return []whoutbox.Table{{Name: "public.outbox", Outbox: true, Usable: true}}, false, s.tables
}

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

type rig struct {
	t     *testing.T
	mux   *http.ServeMux
	svc   *service
	audit *auditLog
}

func newRig(t *testing.T) *rig {
	t.Helper()
	mailbox := func(name, setter, secret string) whsource.Source {
		return whsource.Source{
			Name: name, Auth: whsource.Auth{Mode: whsource.AuthIMAP, Username: "invoices@example.com", Secret: secret, SecretSetter: setter},
			Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com"}},
		}
	}
	r := &rig{t: t, mux: http.NewServeMux(), audit: &auditLog{}, svc: &service{sources: []whsource.Source{
		{Name: "orders", Auth: whsource.Auth{Mode: whsource.AuthHeaderToken, Header: "X-Token", Secret: stored}},
		mailbox("inbox", "", stored), mailbox("waiting", "lee@example.com", ""),
	}}}
	Register(r.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: r.svc, Trail: adminchange.Trail{Audit: r.audit}, Author: func(*http.Request) string { return "admin@example.com" },
		Connections: func(context.Context) ([]Named, error) {
			return []Named{{Name: "archive"}, {Name: "lake"}, {Name: "warehouse", Description: "Sales"}}, nil
		},
	})
	return r
}

// call checks on every answer and audit entry that no secret is in it.
func (r *rig) call(method, path, body string, into any) (status int, answer string) {
	r.t.Helper()
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, httptest.NewRequestWithContext(r.t.Context(), method, "/api/v1/admin/webhooks/"+path, strings.NewReader(body)))
	if into != nil {
		require.NoError(r.t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	for _, text := range []string{rec.Body.String(), fmt.Sprintf("%+v", r.audit.events)} {
		assert.NotContains(r.t, text, stored)
		assert.NotContains(r.t, text, typed)
	}
	return rec.Code, rec.Body.String()
}

func TestTryARequest(t *testing.T) {
	r := newRig(t)
	auth := `"auth":{"mode":"header_token","header":"X-Token"`
	var out whtry.Result
	code, body := r.call(http.MethodPost, "try/request", `{"request":"X-Token: `+typed+`\n\n{\"a\":1}",`+auth+`,"secret":"`+typed+`"},"config":{}}`, &out)
	require.Equal(t, 200, code, body)
	assert.Equal(t, whtry.StateAccepted, out.State)
	assert.Len(t, out.Events, 1)

	r.call(http.MethodPost, "try/request", `{"source":"orders","request":"X-Token: `+stored+`\n\n{\"a\":1}",`+auth+`},"config":{}}`, &out)
	assert.Equal(t, whtry.StateAccepted, out.State, "a saved source is tried with its stored secret")
	require.Len(t, r.audit.events, 2)
	assert.Equal(t, "webhook_try_request", r.audit.events[1].ToolName)
	assert.Equal(t, "admin@example.com", r.audit.events[1].UserEmail)
	assert.NotContains(t, fmt.Sprintf("%+v", r.audit.events), `{"a":1}`, "the request is not kept")

	for body, want := range map[string]int{
		`{"request":" ",` + auth + `},"config":{}}`:                  400,
		`{"request":"{}","source":"nope",` + auth + `},"config":{}}`: 404,
		`{"request":"{}",` + auth + `},"config":{"key_path":"$[["}}`: 400,
		`{"request":"{}","body":"x"}`:                                400,
	} {
		code, got := r.call(http.MethodPost, "try/request", body, nil)
		assert.Equal(t, want, code, got)
	}
}

// TestTryAMailbox (#3492): a stored password goes only to the server and the
// account it was entered for.
func TestTryAMailbox(t *testing.T) {
	r := newRig(t)
	r.svc.look = whimap.Look{Folders: []imapmail.Folder{{Name: "INBOX"}}, Server: imapmail.NameSeen{Name: "mx.example.com", In: 5, Of: 5}}
	try := func(source, host, user, password string) MailboxResult {
		var out MailboxResult
		in := map[string]any{"source": source, "username": user, "password": password, "imap": whsource.IMAP{Host: host}}
		b, err := json.Marshal(in)
		require.NoError(t, err)
		code, body := r.call(http.MethodPost, "try/mailbox", string(b), &out)
		require.Equal(t, 200, code, body)
		assert.NotNil(t, out.Folders)
		return out
	}
	const user = "invoices@example.com"
	got := try("", "mail.example.com", user, typed)
	assert.Equal(t, "works", got.State)
	assert.True(t, got.ServerNameCertain)
	assert.Equal(t, typed, r.svc.looked[0].Auth.Secret)

	assert.Equal(t, "works", try("inbox", "MAIL.example.com", user, "").State)
	assert.Equal(t, stored, r.svc.looked[1].Auth.Secret)

	assert.Equal(t, "enter_again", try("inbox", "mail.evil.example", user, "").State)
	assert.Equal(t, "enter_again", try("inbox", "mail.example.com", "other@example.com", "").State)
	assert.Equal(t, "enter_again", try("", "mail.example.com", user, "").State)
	assert.Equal(t, "waiting", try("waiting", "mail.example.com", user, "").State)
	assert.Len(t, r.svc.looked, 2, "none of these signed in anywhere")

	r.svc.lookErr = whimap.ErrRefused
	assert.Equal(t, "refused", try("", "mail.example.com", user, typed).State)
	r.svc.lookErr = whimap.ErrDown
	assert.Equal(t, "down", try("", "mail.example.com", user, typed).State)
	r.svc.lookErr = errors.New("boom")
	code, _ := r.call(http.MethodPost, "try/mailbox", `{"username":"a@example.com","password":"`+typed+`","imap":{"host":"mail.example.com"}}`, nil)
	assert.Equal(t, 500, code)
	code, _ = r.call(http.MethodPost, "try/mailbox", `{"username":"a@example.com","password":"`+typed+`","imap":{"host":"mail.example.com","tls":"none"}}`, nil)
	assert.Equal(t, 400, code, "a password is never sent in the clear")
	code, _ = r.call(http.MethodPost, "try/mailbox", `{"source":"nope","username":"a@example.com","imap":{"host":"mail.example.com"}}`, nil)
	assert.Equal(t, 404, code)
}

func TestTheConnections(t *testing.T) {
	r := newRig(t)
	var list ConnectionList
	r.call(http.MethodGet, "connections", "", &list)
	require.Len(t, list.Items, 3)
	assert.Equal(t, Connection{Name: "warehouse", Description: "Sales", CanStore: true}, list.Items[0])
	assert.Contains(t, list.Items[1].Why, "No scratch catalog and schema are set")
	assert.Equal(t, "The connection is read-only.", list.Items[2].Why)

	var check ConnectionCheck
	r.call(http.MethodPost, "connections/warehouse/check", "", &check)
	assert.True(t, check.Works)
	r.svc.check = whtable.ErrReadOnly
	r.call(http.MethodPost, "connections/lake/check", "", &check)
	assert.False(t, check.Works)
	assert.Equal(t, "The connection is read-only.", check.Why)
	r.svc.check = fmt.Errorf("line 1: Access Denied: %w", whadmin.ErrUnusable)
	r.call(http.MethodPost, "connections/warehouse/check", "", &check)
	assert.Contains(t, check.Details, "Access Denied")
	code, _ := r.call(http.MethodPost, "connections/nope/check", "", nil)
	assert.Equal(t, 404, code)
	assert.Len(t, r.audit.events, 3)
}

func TestTheTables(t *testing.T) {
	r := newRig(t)
	var list TableList
	code, _ := r.call(http.MethodGet, "databases/shop/tables", "", &list)
	assert.Equal(t, 200, code)
	assert.Len(t, list.Items, 1)
	r.svc.tables = whadmin.ErrNoDatabases
	code, _ = r.call(http.MethodGet, "databases/shop/tables", "", nil)
	assert.Equal(t, 400, code)
	r.svc.tables = errors.New("dial tcp: refused")
	code, body := r.call(http.MethodGet, "databases/shop/tables", "", nil)
	assert.Equal(t, 503, code)
	assert.NotContains(t, body, "dial")
}
