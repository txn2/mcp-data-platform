package projectsecretwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

var errDown = errors.New("down")

// stores is one application, booking, with everything it stores and names;
// fail names the read that fails.
type stores struct{ fail string }

func (s stores) err(read string) error {
	if s.fail == read {
		return errDown
	}
	return nil
}

func (s stores) GetByName(_ context.Context, name string) (*application.Application, error) {
	if name != "booking" {
		return nil, application.ErrNotFound
	}
	return &application.Application{ID: "app_1", Name: "booking", OwnerEmail: "owner@example.com", SecretConnections: []string{"stripe"}}, s.err("app")
}

func (s stores) Variables(context.Context, string) ([]application.Variable, error) {
	return []application.Variable{{Name: "PLAIN", Value: "typed-value"}, {Name: "MAIL_TOKEN", Environment: "prod", Value: "{{secret:mail-token}}"}}, s.err("variables")
}

func (s stores) Providers(context.Context, string) ([]appidentity.Provider, error) {
	return []appidentity.Provider{{Environment: "prod", ClientSecret: "{{secret:signin}}"}}, s.err("providers")
}

func (s stores) List(context.Context) ([]secretstore.Secret, error) {
	return []secretstore.Secret{{Name: "mail-token"}}, s.err("list")
}

func (s stores) ListApp(_ context.Context, id, name string) ([]secretstore.AppSecret, error) {
	return []secretstore.AppSecret{{Name: secretstore.AppName(name, "key"), Secret: id}}, s.err("app secrets")
}

func over(s stores) *source {
	return &source{apps: s, signIns: s, secrets: s, conns: func(context.Context) ([]platform.ConnectionInstance, error) {
		return []platform.ConnectionInstance{
			{Kind: "trino", Name: "warehouse", Config: map[string]any{"password": "{{secret:warehouse-password}}", "host": "typed-value"}},
			{Kind: "mcp", Name: "inst", Config: map[string]any{"connection_name": "vendor"}},
			{Kind: "s3", Name: "files", Config: map[string]any{}},
		}, s.err("connections")
	}}
}

func TestApplications(t *testing.T) {
	ctx := context.Background()
	for who, editable := range map[string]bool{"owner@example.com": true, "member@example.com": false} {
		got, err := over(stores{}).Applications(ctx, project.Actor{Email: who}, []string{"booking", "gone"})
		require.NoError(t, err)
		assert.Equal(t, map[string]projectsecret.Application{"booking": {
			Name: "booking", Editable: editable, Connections: []string{"stripe"},
			Stored: []secretstore.AppSecret{{Name: "app/booking/key", Secret: "app_1"}},
			Names:  []projectsecret.Named{{Secret: "mail-token", Variable: "MAIL_TOKEN", Environment: "prod"}, {Secret: "signin", Environment: "prod"}},
		}}, got, who)
	}
	for _, read := range []string{"app", "variables", "providers", "app secrets"} {
		_, err := over(stores{fail: read}).Applications(ctx, project.Actor{}, []string{"booking"})
		require.ErrorIs(t, err, errDown, read)
	}
}

// TestConnections: a connection leaves as the secrets it names, and one the
// file declares is read from the file, its stored row holding no credential.
func TestConnections(t *testing.T) {
	ctx := context.Background()
	cfg := &platform.Config{Toolkits: map[string]any{
		"s3":    map[string]any{"instances": map[string]any{"files": map[string]any{"secret_access_key": "{{secret:files-key}}"}}},
		"trino": map[string]any{"instances": map[string]any{"odd": "not settings"}},
		"mcp":   "not a toolkit",
	}}
	cfg.SnapshotDeclaredConnections()
	src := over(stores{})
	src.file = declared(cfg)
	got, err := src.Connections(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []projectsecret.Connection{
		{Kind: "s3", Name: "files", FilledFor: "files", Names: []string{"files-key"}},
		{Kind: "trino", Name: "warehouse", FilledFor: "warehouse", Names: []string{"warehouse-password"}},
		{Kind: "mcp", Name: "inst", FilledFor: "vendor", Names: []string{}},
	}, got)
	_, err = over(stores{fail: "connections"}).Connections(ctx)
	require.ErrorIs(t, err, errDown)
	assert.Empty(t, declared(nil))
	secrets, err := src.Secrets(ctx)
	require.NoError(t, err)
	assert.Len(t, secrets, 1)
}

// TestNew: the finder works over the service it is given, and reads secrets
// through the store it returns.
func TestNew(t *testing.T) {
	svc := &project.Service{}
	f, store := New(&platform.Platform{}, svc)
	assert.Same(t, svc, f.Projects)
	src, ok := f.Source.(*source)
	require.True(t, ok)
	assert.Same(t, store, src.secrets)
}
