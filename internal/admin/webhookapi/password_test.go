package webhookapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

const mailboxBody = `{"name":"team-inbox","connection":"scratch","auth":{"mode":"imap","username":"lee@example.com","secret_setter":" Lee@Example.com "},` +
	`"config":{"input":"imap","imap":{"host":"imap.example.com","folders":["INBOX"]}}}`

// TestMailboxNamingItsPasswordSetter pins #3129 at the admin API: a source
// naming the person who sets its password starts off, its view says who set
// the password and when and never the password, and a password an
// administrator enters is recorded as theirs.
func TestMailboxNamingItsPasswordSetter(t *testing.T) {
	svc := &fakeService{sources: map[string]whsource.Source{}}
	mux := newMux(svc)
	rec := do(mux, http.MethodPost, base, mailboxBody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.False(t, svc.created.Enabled, "a mailbox waiting for its password starts off")
	assert.Equal(t, "lee@example.com", svc.created.Auth.SecretSetter)
	assert.Empty(t, svc.created.Auth.SecretSetBy)

	rec = do(mux, http.MethodPost, base, `{"name":"x","connection":"scratch","enabled":true,"auth":{"mode":"imap","username":"u","secret":"app-pass","secret_setter":"lee@example.com"}}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.True(t, svc.created.Enabled)
	assert.Equal(t, "admin@example.com", svc.created.Auth.SecretSetBy, "an administrator's password is recorded as theirs")
	assert.False(t, svc.created.Auth.SecretSetAt.IsZero())

	at := time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)
	svc.sources["team-inbox"] = whsource.Source{Name: "team-inbox", Auth: whsource.Auth{
		Mode: whsource.AuthIMAP, Secret: "app-pass",
		SecretSetter: "lee@example.com", SecretSetBy: "lee@example.com", SecretSetAt: at,
	}, Config: whsource.Config{Input: whsource.InputIMAP}}
	rec = do(mux, http.MethodGet, base+"/team-inbox", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "app-pass")
	rec = do(mux, http.MethodGet, base, "")
	assert.NotContains(t, rec.Body.String(), "app-pass")
	var list SourceList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Sources, 1)
	v := list.Sources[0]
	assert.True(t, v.Auth.SecretSet)
	assert.Equal(t, "lee@example.com", v.Auth.SecretSetter)
	assert.Equal(t, "lee@example.com", v.Auth.SecretSetBy)
	assert.Equal(t, at, *v.Auth.SecretSetAt)

	rec = do(mux, http.MethodPut, base+"/team-inbox", `{"auth":{"mode":"imap","username":"u","secret_setter":"lee@example.com"}}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, svc.updated.Auth.SecretSetBy, "an update without a password claims none")
}
