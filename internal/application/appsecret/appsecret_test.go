package appsecret

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretset"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const value = "zd-token-123456"

type fakeApps struct {
	apps    map[string]*application.Application
	owning  map[string]string
	setErr  error
	readErr error
}

func (f *fakeApps) Get(_ context.Context, id string) (*application.Application, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	if a, ok := f.apps[id]; ok {
		cp := *a
		return &cp, nil
	}
	return nil, application.ErrNotFound
}

func (f *fakeApps) GetByName(ctx context.Context, name string) (*application.Application, error) {
	for _, a := range f.apps {
		if a.Name == name {
			return f.Get(ctx, a.ID)
		}
	}
	return nil, application.ErrNotFound
}

func (f *fakeApps) Owning(ctx context.Context, _, id string) (*application.Application, error) {
	if appID, ok := f.owning[id]; ok {
		return f.Get(ctx, appID)
	}
	return nil, application.ErrNotFound
}

func (f *fakeApps) SetSecretConnections(_ context.Context, id string, conns []string, _ string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.apps[id].SecretConnections = conns
	return nil
}

type fakeStore struct {
	rows      map[string]secretstore.AppSecret
	values    map[string]string
	putErr    error
	deleteErr error
	listErr   error
}

func key(app, secret, person string) string { return app + "/" + secret + "#" + person }

func (f *fakeStore) PutApp(_ context.Context, w secretstore.AppWrite) (secretstore.AppSecret, error) {
	if f.putErr != nil {
		return secretstore.AppSecret{}, f.putErr
	}
	s := secretstore.AppSecret{Name: secretstore.AppName(w.AppName, w.Secret), Secret: w.Secret, Person: w.Person, Kind: "value", SetBy: w.Actor, SetAt: time.Now()}
	f.rows[key(w.Application, w.Secret, w.Person)] = s
	f.values[key(w.Application, w.Secret, w.Person)] = w.Value
	return s, nil
}

func (f *fakeStore) AppSecretOf(_ context.Context, appID, _, secret, person string) (secretstore.AppSecret, error) {
	if s, ok := f.rows[key(appID, secret, person)]; ok {
		return s, nil
	}
	return secretstore.AppSecret{}, secretstore.ErrNotFound
}

func (f *fakeStore) ListApp(context.Context, string, string) ([]secretstore.AppSecret, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]secretstore.AppSecret, 0, len(f.rows))
	for _, s := range f.rows {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeStore) DeleteApp(_ context.Context, appID, secret, person string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.rows[key(appID, secret, person)]; !ok {
		return secretstore.ErrNotFound
	}
	delete(f.rows, key(appID, secret, person))
	return nil
}

type memAudit struct{ events []middleware.AuditEvent }

func (m *memAudit) Log(_ context.Context, e middleware.AuditEvent) error {
	m.events = append(m.events, e)
	return nil
}

// fixed is a service over fakes, with the fakes a test reads back.
type fixed struct {
	svc   *Service
	apps  *fakeApps
	store *fakeStore
	audit *memAudit
}

func fixture() fixed {
	apps := &fakeApps{
		apps: map[string]*application.Application{
			"app-1": {ID: "app-1", Name: "support", OwnerEmail: "owner@example.com", SecretConnections: []string{"zendesk-api"}},
			"app-2": {ID: "app-2", Name: "billing", OwnerEmail: "owner@example.com"},
		},
		owning: map[string]string{"script-1": "app-1", "script-2": "app-2"},
	}
	store := &fakeStore{rows: map[string]secretstore.AppSecret{}, values: map[string]string{}}
	audit := &memAudit{}
	return fixed{svc: &Service{Apps: apps, Secrets: store, Setter: secretset.Setter{Audit: audit, Source: "script"}}, apps: apps, store: store, audit: audit}
}

var leeRun = scripttoken.Binding{Script: "script-1", Person: "lee@example.com", Actor: "author@example.com"}

func TestPutStoresForThePersonAndNeverAnswersTheValue(t *testing.T) {
	fx := fixture()
	s, store, audit := fx.svc, fx.store, fx.audit
	ctx, red := secretref.WithRedactor(context.Background())
	got, err := s.Put(ctx, leeRun, scripttoken.SecretRequest{Name: "ticket-key", Value: value, ForPerson: true})
	require.NoError(t, err)
	assert.Equal(t, "app/support/ticket-key", got["name"])
	assert.Equal(t, true, got["set"])
	assert.Equal(t, "lee@example.com", got["set_by"])
	assert.Equal(t, true, got["for_person"])
	assert.Equal(t, value, store.values[key("app-1", "ticket-key", "lee@example.com")])
	assert.NotContains(t, fmt.Sprint(got), value)
	require.Len(t, audit.events, 1)
	assert.NotContains(t, fmt.Sprintf("%+v", audit.events[0]), value)
	assert.Equal(t, "app/support/ticket-key", audit.events[0].Parameters["name"])
	assert.Equal(t, "said "+secretref.Redaction("app/support/ticket-key"), red.String("said "+value), "the rest of the run never repeats it")

	got, err = s.Put(context.Background(), leeRun, scripttoken.SecretRequest{Name: "app/support/shared", Value: value})
	require.NoError(t, err)
	assert.Equal(t, false, got["for_person"])
	assert.Equal(t, "lee@example.com", got["set_by"], "the person the request came from set it")
}

func TestPutRefusals(t *testing.T) {
	fx := fixture()
	s, store := fx.svc, fx.store
	ctx := context.Background()
	cases := map[string]struct {
		at   scripttoken.Binding
		req  scripttoken.SecretRequest
		want string
	}{
		"other prefix":  {leeRun, scripttoken.SecretRequest{Name: "app/billing/key", Value: value}, "names its secrets app/support/"},
		"bad prefix":    {leeRun, scripttoken.SecretRequest{Name: "app/x", Value: value}, "names its secrets"},
		"bad name":      {leeRun, scripttoken.SecretRequest{Name: "Bad Name", Value: value}, "lower case"},
		"nobody":        {scripttoken.Binding{Script: "script-1"}, scripttoken.SecretRequest{Name: "k", Value: value, ForPerson: true}, "on nobody's behalf"},
		"no app":        {scripttoken.Binding{Script: "loose"}, scripttoken.SecretRequest{Name: "k", Value: value}, "not a part of an application"},
		"unbound":       {scripttoken.Binding{}, scripttoken.SecretRequest{Name: "k", Value: value}, "not a part of an application"},
		"no connection": {scripttoken.Binding{Script: "script-2"}, scripttoken.SecretRequest{Name: "k", Value: value}, "declares no connection"},
		"empty value":   {leeRun, scripttoken.SecretRequest{Name: "k"}, "empty"},
	}
	for name, c := range cases {
		_, err := s.Put(ctx, c.at, c.req)
		require.ErrorIs(t, err, ErrRefused, name)
		assert.Contains(t, err.Error(), c.want, name)
		assert.NotContains(t, err.Error(), value, name)
	}

	store.putErr = secretstore.ErrInvalid
	_, err := s.Put(ctx, leeRun, scripttoken.SecretRequest{Name: "k", Value: value})
	require.ErrorIs(t, err, ErrRefused)
	store.putErr = errors.New("down")
	_, err = s.Put(ctx, leeRun, scripttoken.SecretRequest{Name: "k", Value: value})
	require.ErrorContains(t, err, "down")
	assert.NotErrorIs(t, err, ErrRefused)

	other := fixture()
	broken, apps := other.svc, other.apps
	apps.readErr = errors.New("db down")
	_, err = broken.Put(ctx, scripttoken.Binding{Application: "app-1"}, scripttoken.SecretRequest{Name: "k", Value: value})
	require.ErrorContains(t, err, "reading the run's application")
}

func TestExistsAndDelete(t *testing.T) {
	fx := fixture()
	s, store, audit := fx.svc, fx.store, fx.audit
	ctx := context.Background()
	draft := scripttoken.Binding{Application: "app-1", ScriptID: "draft", Actor: "owner@example.com"}

	got, err := s.Exists(ctx, draft, scripttoken.SecretRequest{Name: "k"})
	require.NoError(t, err)
	assert.Equal(t, false, got["exists"])

	_, err = s.Put(ctx, draft, scripttoken.SecretRequest{Name: "k", Value: value})
	require.NoError(t, err)
	got, err = s.Exists(ctx, draft, scripttoken.SecretRequest{Name: "k"})
	require.NoError(t, err)
	assert.Equal(t, true, got["exists"])
	assert.Equal(t, "owner@example.com", got["set_by"])
	assert.NotContains(t, fmt.Sprint(got), value)

	got, err = s.Delete(ctx, draft, scripttoken.SecretRequest{Name: "k"})
	require.NoError(t, err)
	assert.Equal(t, true, got["deleted"])
	assert.Equal(t, secretset.DeleteToolName, audit.events[len(audit.events)-1].ToolName)
	got, err = s.Delete(ctx, draft, scripttoken.SecretRequest{Name: "k"})
	require.NoError(t, err)
	assert.Equal(t, false, got["deleted"])

	_, err = s.Exists(ctx, scripttoken.Binding{}, scripttoken.SecretRequest{Name: "k"})
	require.ErrorIs(t, err, ErrRefused)
	_, err = s.Delete(ctx, scripttoken.Binding{}, scripttoken.SecretRequest{Name: "k"})
	require.ErrorIs(t, err, ErrRefused)

	store.deleteErr = errors.New("down")
	_, err = s.Delete(ctx, draft, scripttoken.SecretRequest{Name: "k"})
	require.ErrorContains(t, err, "down")
	store.rows[key("app-1", "x", "")] = secretstore.AppSecret{}
	broken := *s
	broken.Secrets = errStore{store}
	_, err = broken.Exists(ctx, draft, scripttoken.SecretRequest{Name: "x"})
	require.ErrorContains(t, err, "down")
}

type errStore struct{ *fakeStore }

func (errStore) AppSecretOf(context.Context, string, string, string, string) (secretstore.AppSecret, error) {
	return secretstore.AppSecret{}, errors.New("down")
}

func TestPanel(t *testing.T) {
	fx := fixture()
	s, apps, store := fx.svc, fx.apps, fx.store
	ctx := context.Background()
	owner := application.Actor{Email: "owner@example.com"}
	_, err := s.Put(ctx, leeRun, scripttoken.SecretRequest{Name: "ticket-key", Value: value, ForPerson: true})
	require.NoError(t, err)

	panel, err := s.List(ctx, owner, "support")
	require.NoError(t, err)
	assert.Equal(t, "app/support/", panel.Prefix)
	assert.Equal(t, []string{"zendesk-api"}, panel.Connections)
	require.Len(t, panel.Secrets, 1)
	assert.NotContains(t, fmt.Sprintf("%+v", panel), value)

	_, err = s.List(ctx, application.Actor{Email: "pat@example.com"}, "support")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	_, err = s.List(ctx, owner, "none")
	require.ErrorIs(t, err, application.ErrNotFound)
	panel, err = s.List(ctx, application.Actor{Email: "admin@example.com", Admin: true}, "app-1")
	require.NoError(t, err, "by id, for an administrator")
	assert.Len(t, panel.Secrets, 1)

	panel, err = s.Remove(ctx, owner, "support", "ticket-key", "lee@example.com")
	require.NoError(t, err)
	assert.Empty(t, panel.Secrets)
	assert.NotNil(t, panel.Secrets)
	_, err = s.Remove(ctx, owner, "support", "ticket-key", "lee@example.com")
	require.ErrorIs(t, err, secretstore.ErrNotFound)
	_, err = s.Remove(ctx, application.Actor{Email: "pat@example.com"}, "support", "k", "")
	require.ErrorIs(t, err, application.ErrNotAllowed)

	panel, err = s.SetConnections(ctx, owner, "support", []string{" zendesk-api ", "github", "github"})
	require.NoError(t, err)
	assert.Equal(t, []string{"zendesk-api", "github"}, panel.Connections)
	assert.Equal(t, []string{"zendesk-api", "github"}, apps.apps["app-1"].SecretConnections)
	_, err = s.SetConnections(ctx, owner, "support", []string{""})
	require.ErrorIs(t, err, ErrRefused)
	many := make([]string, MaxConnections+1)
	for i := range many {
		many[i] = fmt.Sprintf("c%d", i)
	}
	_, err = s.SetConnections(ctx, owner, "support", many)
	require.ErrorIs(t, err, ErrRefused)
	_, err = s.SetConnections(ctx, application.Actor{Email: "pat@example.com"}, "support", nil)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	apps.setErr = errors.New("down")
	_, err = s.SetConnections(ctx, owner, "support", nil)
	require.ErrorContains(t, err, "down")
	store.listErr = errors.New("list down")
	_, err = s.List(ctx, owner, "support")
	require.ErrorContains(t, err, "list down")
}

func TestRunsResolveTheApplicationAndPerson(t *testing.T) {
	fx := fixture()
	apps := fx.apps
	r := Runs{Apps: apps}
	_, ok := r.RunOf(context.Background())
	assert.False(t, ok, "a call outside a run is no application's")

	ctx := scriptsession.WithRunAs(context.Background(), "app-1", "orders")
	ctx = scriptsession.WithEndpoint(ctx, scriptsession.EndpointCaller{Email: " Lee@Example.com "})
	run, ok := r.RunOf(ctx)
	require.True(t, ok)
	assert.Equal(t, "support", run.Name)
	assert.Equal(t, "lee@example.com", run.Person)
	assert.Equal(t, []string{"zendesk-api"}, run.Connections)

	run, ok = r.RunOf(scriptsession.WithScript(context.Background(), "script-2"))
	require.True(t, ok)
	assert.Equal(t, "billing", run.Name)
	assert.Empty(t, run.Person)

	_, ok = r.RunOf(scriptsession.WithScript(context.Background(), "loose"))
	assert.False(t, ok)
	_, ok = Runs{}.RunOf(ctx)
	assert.False(t, ok)
}
