//go:build integration

package projectsecretwire

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

const planted = `pl"anted/value+3158 & more`

// TestProjectSecretsRealDB works a project's secrets out of the real tables
// (#3158): an application's own, one a prod variable names, its sign-in's, one
// a connection sends, and one an administrator linked, read through a secret
// store with no key; and no answer holds the value each of them has.
func TestProjectSecretsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	writer := secretstore.NewStore(db, restOf(enc))
	value := planted
	for _, name := range []string{"mail-token", "signin", "warehouse-password", "registrar-login", "unrelated"} {
		_, _, err := writer.Put(ctx, secretstore.Write{Name: name, Value: &value, AllowConnections: []string{"elsewhere"}, Actor: "sam@example.com"})
		require.NoError(t, err)
	}
	apps := appstore.New(db)
	app := &application.Application{Name: "booking", OwnerEmail: "owner@example.com", CreatedBy: "owner@example.com"}
	require.NoError(t, apps.Create(ctx, app))
	for _, who := range []string{"lee@example.com", "pat@example.com"} {
		_, err = writer.PutApp(ctx, secretstore.AppWrite{Application: app.ID, AppName: "booking", Secret: "payments-key", Person: who, Value: planted, Connections: []string{"stripe"}, Actor: who})
		require.NoError(t, err)
	}
	require.NoError(t, apps.SaveVariable(ctx, app.ID, application.VariableChange{Name: "MAIL_TOKEN", Set: map[string]string{"prod": "{{secret:mail-token}}"}, By: "owner@example.com"}))
	require.NoError(t, appidentity.NewPostgresStore(db).PutProvider(ctx, &appidentity.Provider{
		ApplicationID: app.ID, Environment: "prod", Issuer: "https://id.example.com", ClientID: "c", ClientSecret: "signin", ClaimSubject: "sub",
		Scopes: []string{"openid"}, SessionSeconds: 3600, IdleSeconds: 600,
	}))
	conns := platform.NewPostgresConnectionStore(db, enc)
	require.NoError(t, conns.Set(ctx, platform.ConnectionInstance{Kind: "trino", Name: "warehouse", Config: map[string]any{"password": "{{secret:warehouse-password}}", "host": "h"}, CreatedBy: "sam@example.com"}))

	repo := projectstore.New(db)
	lead := "lead@example.com"
	require.NoError(t, repo.Insert(ctx, &project.Project{ID: "prj_1", Name: "Acme website", Status: project.StatusActive}, project.Member{Email: lead, Role: project.RoleLead, AddedBy: lead}))
	_, err = repo.SetMembers(ctx, []project.Member{{ProjectID: "prj_1", Email: "owner@example.com", Role: project.RoleMember, AddedBy: lead}})
	require.NoError(t, err)
	for kind, item := range map[string]string{project.KindApplication: "booking", project.KindConnection: "trino/warehouse", project.KindSecret: "registrar-login"} {
		require.NoError(t, repo.AddLink(ctx, project.Link{ProjectID: "prj_1", Kind: kind, ItemID: item, LinkedBy: lead}))
	}

	read := secretstore.NewStore(db, nil)
	f := &projectsecret.Finder{Projects: &project.Service{Repo: repo}, Source: &source{
		apps: apps, signIns: appidentity.NewPostgresStore(db), secrets: read, conns: conns.List,
	}}
	admin := project.Actor{Email: "admin@example.com", Admin: true}
	v, err := f.Of(ctx, admin, "prj_1", false)
	require.NoError(t, err)
	got := map[string]string{}
	for _, s := range v.Named {
		require.Len(t, s.Reasons, 1, s.Name)
		got[s.Name] = s.Reasons[0].Text
	}
	assert.Equal(t, map[string]string{
		"app/booking/payments-key": "Stored by the application booking", "mail-token": "Used as MAIL_TOKEN in booking/prod",
		"signin": "Client secret of the sign-in for booking/prod", "warehouse-password": "Sent by connection warehouse",
		"registrar-login": "Linked by an administrator",
	}, got)
	holdsNoValue(t, v)
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"people":2`)
	assert.NotContains(t, string(raw), "lee@example.com", "who stored their own stays on the application")

	v, err = f.Of(ctx, project.Actor{Email: "owner@example.com"}, "prj_1", false)
	require.NoError(t, err)
	require.Len(t, v.Named, 1)
	assert.Equal(t, "app/booking/payments-key", v.Named[0].Name)
	assert.Equal(t, 4, v.Hidden)
	holdsNoValue(t, v)
	v, err = f.Of(ctx, project.Actor{Email: lead}, "prj_1", false)
	require.NoError(t, err)
	assert.Equal(t, &projectsecret.View{Named: []projectsecret.Secret{}, Hidden: 5}, v)
	counts, err := f.Counts(ctx, admin, true)
	require.NoError(t, err)
	assert.Equal(t, 5, counts["prj_1"])
}

// restOf is enc as the secret store seals with it.
func restOf(enc *fieldcrypt.FieldEncryptor) secretstore.Encryptor {
	return fieldcrypt.NewRestFieldEncryptor(enc)
}

// holdsNoValue searches an answer for the planted value in every encoding.
func holdsNoValue(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	escaped, err := json.Marshal(planted)
	require.NoError(t, err)
	for _, form := range []string{
		planted, string(escaped[1 : len(escaped)-1]), base64.StdEncoding.EncodeToString([]byte(planted)), base64.RawURLEncoding.EncodeToString([]byte(planted)),
		hex.EncodeToString([]byte(planted)), url.QueryEscape(planted), url.PathEscape(planted), "enc:",
	} {
		assert.NotContains(t, string(raw), form)
	}
}
