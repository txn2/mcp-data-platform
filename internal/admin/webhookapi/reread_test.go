package webhookapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// fakeAudit keeps the events it is given.
type fakeAudit struct {
	events []middleware.AuditEvent
	err    error
}

func (f *fakeAudit) Log(_ context.Context, ev middleware.AuditEvent) error {
	f.events = append(f.events, ev)
	return f.err
}

const mailboxSecret = "S3cret-Mailbox-Pass!"

func auditedMux(svc Service, a middleware.AuditLogger) *http.ServeMux {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Author: func(*http.Request) string { return "admin@example.com" }, Audit: a,
	})
	return mux
}

// TestReread_AcceptsAndAudits (#3096): a re-read of a day is accepted as
// waiting, the service is told the day and who asked, and the audit row
// holds who, the source, the folder and the day, and nothing of the sign-in.
func TestReread_AcceptsAndAudits(t *testing.T) {
	started := time.Date(2026, 12, 15, 10, 42, 0, 0, time.UTC)
	svc := &fakeService{reread: whimap.Reread{
		Source: "inbox", Folder: "INBOX", Since: "2026-12-01", StartedBy: "admin@example.com",
		StartedAt: started, UpdatedAt: started, State: whimap.RereadWaiting,
	}}
	audit := &fakeAudit{}
	mux := auditedMux(svc, audit)

	rec := do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"INBOX","since":"2026-12-01"}`)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{
		"source":"inbox","folder":"INBOX","since":"2026-12-01","started_by":"admin@example.com",
		"started_at":"2026-12-15T10:42:00Z","state":"waiting","updated_at":"2026-12-15T10:42:00Z","read":0,
		"counts":{"filed":0,"already_filed":0,"not_allowed":0,"unauthenticated":0,"unreadable":0},"limited":false,"total":0
	}`, rec.Body.String())
	assert.Equal(t, "inbox", svc.source)
	assert.Equal(t, whadmin.RereadRequest{Folder: "INBOX", Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), By: "admin@example.com"}, svc.rereadReq)

	require.Len(t, audit.events, 1)
	ev := audit.events[0]
	assert.Equal(t, rereadTool, ev.ToolName)
	assert.Equal(t, "admin@example.com", ev.UserEmail)
	assert.True(t, ev.Success)
	assert.Equal(t, map[string]any{"source": "inbox", "folder": "INBOX", "since": "2026-12-01"}, ev.Parameters)

	rec = do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"INBOX","since":"2026-12-01T18:30:00-08:00"}`)
	require.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, time.Date(2026, 12, 2, 2, 30, 0, 0, time.UTC), svc.rereadReq.Since, "an RFC 3339 time is read in UTC")

	svc.rereadErr = whsource.Refusal("folder is one of the folders the source reads: INBOX")
	rec = do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"Archive","since":"2026-12-01"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "INBOX")
	last := audit.events[len(audit.events)-1]
	assert.False(t, last.Success, "a refused re-read is audited as refused")

	for _, ev := range audit.events {
		text, err := json.Marshal(ev)
		require.NoError(t, err)
		assert.NotContains(t, string(text), mailboxSecret)
	}
	audit.err = errors.New("audit down")
	svc.rereadErr = nil
	rec = do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"INBOX","since":"2026-12-01"}`)
	assert.Equal(t, http.StatusAccepted, rec.Code, "an audit write that fails does not undo the re-read")
}

// TestReread_Refusals: a body that is not a re-read, a since that is not a
// day, a source that does not exist and a re-read already under way.
func TestReread_Refusals(t *testing.T) {
	svc := &fakeService{}
	mux := auditedMux(svc, nil)
	for body, want := range map[string]string{
		`{"folder":"INBOX","since":"2026-12-01","password":"` + mailboxSecret + `"}`: "not a valid re-read",
		`{"folder":"INBOX","since":"last week"}`:                                     errSince,
		`{"folder":"INBOX","since":20261201}`:                                        "not a valid re-read",
		`{"folder":"INBOX"}`:                                                         errSince,
	} {
		rec := do(mux, http.MethodPost, base+"/inbox/reread", body)
		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
		assert.Contains(t, rec.Body.String(), want, body)
		assert.NotContains(t, rec.Body.String(), mailboxSecret, "a refusal never repeats what it was sent")
	}

	svc.rereadErr = whadmin.ErrNotFound
	rec := do(mux, http.MethodPost, base+"/nope/reread", `{"folder":"INBOX","since":"2026-12-01"}`)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	svc.rereadErr = whadmin.ErrRereadRunning
	svc.latest = &whimap.Reread{Folder: "INBOX", State: whimap.RereadRunning}
	rec = do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"INBOX","since":"2026-12-01"}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "A re-read of INBOX is already running. Wait for it to finish.")
	svc.latest, svc.latestErr = nil, errors.New("db down")
	rec = do(mux, http.MethodPost, base+"/inbox/reread", `{"folder":"INBOX","since":"2026-12-01"}`)
	assert.Contains(t, rec.Body.String(), "A re-read of this source is already running.")
}

// TestGet_CarriesTheLatestReread: a mailbox source's detail holds its latest
// re-read, and a failure to read it fails the request.
func TestGet_CarriesTheLatestReread(t *testing.T) {
	inbox := whsource.Source{
		Name: "inbox", Enabled: true, Connection: "scratch",
		Auth:   whsource.Auth{Mode: whsource.AuthIMAP, Username: "platform", Secret: mailboxSecret},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com", Folders: []string{"INBOX"}}},
	}
	svc := &fakeService{
		sources: map[string]whsource.Source{"inbox": inbox},
		latest:  &whimap.Reread{Folder: "INBOX", State: whimap.RereadFinished, Read: 146, Counts: whimap.RereadCounts{Filed: 9, AlreadyFiled: 131}},
	}
	mux := newMux(svc)
	rec := do(mux, http.MethodGet, base+"/inbox", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var detail struct {
		Reread *whimap.Reread `json:"reread"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	require.NotNil(t, detail.Reread)
	assert.EqualValues(t, 131, detail.Reread.Counts.AlreadyFiled)
	assert.NotContains(t, rec.Body.String(), mailboxSecret)

	svc.latestErr = errors.New("db down")
	rec = do(mux, http.MethodGet, base+"/inbox", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

// TestGet_RereadNullUntilOneRan (#3122): a mailbox source never re-read
// answers "reread": null, present, rather than leaving the key out; a source
// that is not a mailbox has no reread key at all.
func TestGet_RereadNullUntilOneRan(t *testing.T) {
	inbox := whsource.Source{
		Name: "inbox", Enabled: true, Connection: "scratch",
		Auth:   whsource.Auth{Mode: whsource.AuthIMAP, Username: "platform", Secret: mailboxSecret},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com", Folders: []string{"INBOX"}}},
	}
	form := whsource.Source{Name: "form-contact", Enabled: true, Connection: "scratch", Config: whsource.Config{Input: whsource.InputForm}}
	mux := newMux(&fakeService{sources: map[string]whsource.Source{"inbox": inbox, "form-contact": form}})

	rec := do(mux, http.MethodGet, base+"/inbox", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var keys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &keys))
	require.Contains(t, keys, "reread", "a mailbox source always carries reread")
	assert.Equal(t, "null", string(keys["reread"]))
	assert.Contains(t, keys, "source", "the rest of the detail is written as before")
	assert.Contains(t, keys, "status")
	assert.NotContains(t, rec.Body.String(), mailboxSecret)

	rec = do(mux, http.MethodGet, base+"/form-contact", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	keys = nil
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &keys))
	assert.NotContains(t, keys, "reread", "a source that is not a mailbox leaves reread out")
}

// TestStatusViewSources (#3098): view=sources answers the sources alone,
// each with its name, enabled, health, failing and last event; source=
// narrows it; an unknown view is refused naming both values.
func TestStatusViewSources(t *testing.T) {
	seen := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	svc := &fakeService{health: []whadmin.SourceOverview{
		{Source: whsource.Source{Name: "esp", Enabled: true}, Health: whadmin.HealthReceiving, Summary: whstore.Summary{LastSegmentAt: &seen}},
		{Source: whsource.Source{Name: "off"}, Health: whadmin.HealthDisabled},
	}}
	mux := newMux(svc)
	rec := do(mux, http.MethodGet, statusPath+"?view=sources&range=week", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"sources":[
		{"name":"esp","enabled":true,"health":"receiving","failing":0,"last_event_at":"2026-12-15T11:00:00Z"},
		{"name":"off","enabled":false,"health":"disabled","failing":0,"last_event_at":null}
	]}`, rec.Body.String())
	assert.Empty(t, svc.source)

	rec = do(mux, http.MethodGet, statusPath+"?view=sources&source=esp", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "esp", svc.source)

	svc.health = nil
	rec = do(mux, http.MethodGet, statusPath+"?view=sources", "")
	assert.JSONEq(t, `{"sources":[]}`, rec.Body.String(), "no source is an empty list, never null")

	rec = do(mux, http.MethodGet, statusPath+"?view=everything", "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `\"sources\"`)
	assert.Contains(t, rec.Body.String(), "left out for the full answer")

	svc.err = whadmin.ErrNotFound
	rec = do(mux, http.MethodGet, statusPath+"?view=sources&source=nope", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	svc.err = errors.New("pq: down")
	rec = do(mux, http.MethodGet, statusPath+"?view=sources", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.False(t, strings.Contains(rec.Body.String(), "pq:"), "a store's error is not answered")
}
