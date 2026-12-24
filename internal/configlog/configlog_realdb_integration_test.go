//go:build integration

package configlog_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// The statements that record a change (#3563) are SQL alone, so what they name
// is shown against Postgres.

type entry struct {
	kind, key, action, by string
	fields                []string
}

// newest reads the last entry, and holds the table to having no value in it.
func newest(t *testing.T, db *sql.DB) entry {
	t.Helper()
	var e entry
	var value sql.NullString
	require.NoError(t, db.QueryRow(
		`SELECT kind, key, action, changed_by, fields, value_text FROM config_changelog ORDER BY id DESC LIMIT 1`,
	).Scan(&e.kind, &e.key, &e.action, &e.by, pq.Array(&e.fields), &value))
	assert.False(t, value.Valid)
	return e
}

func TestSaveSection_RealDB(t *testing.T) {
	db := testdb.New(t)
	type section struct {
		Host     string            `json:"host"`
		Password string            `json:"password,omitempty"`
		Headers  map[string]string `json:"headers"`
		Enabled  bool              `json:"enabled"`
		By       string            `json:"updated_by"`
	}
	save := func(v section, by string) entry {
		t.Helper()
		require.NoError(t, configlog.SaveSection(t.Context(), db, "probe", v, by))
		return newest(t, db)
	}
	assert.Equal(t, entry{"setting", "probe", "create", "ana", []string{"host"}}, save(section{Host: "a", By: "ana"}, "ana"))
	assert.Equal(t, entry{"setting", "probe", "update", "bo", []string{"enabled", "headers", "password"}},
		save(section{Host: "a", Enabled: true, Password: "s", Headers: map[string]string{"X-Key": "v"}, By: "bo"}, "bo"))
	assert.Equal(t, []string{"enabled", "headers", "password"}, save(section{Host: "a"}, "bo").fields, "clearing a field changes it")
	assert.Equal(t, []string{}, save(section{Host: "a"}, "bo").fields, "a save that changes nothing is recorded as that")

	_, err := db.Exec(`UPDATE platform_settings SET value = value || '{"sk-live-1": 1}' WHERE section = 'probe'`)
	require.NoError(t, err)
	assert.Equal(t, []string{configlog.OtherFields}, save(section{Host: "a"}, "bo").fields, "a key the section does not have is not named")
	_, err = db.Exec(`UPDATE platform_settings SET value = '[1]' WHERE section = 'probe'`)
	require.NoError(t, err)
	assert.Equal(t, []string{"host"}, save(section{Host: "a"}, "bo").fields)
	require.NoError(t, configlog.SaveSection(t.Context(), db, "map", map[string]string{"sk-live-2": "x"}, "bo"))
	assert.Equal(t, []string{configlog.OtherFields}, newest(t, db).fields, "a map's keys are data")
}

func TestConnectionStore_RealDB_Records(t *testing.T) {
	db := testdb.New(t)
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	store := platform.NewPostgresConnectionStore(db, enc)
	save := func(description string, config map[string]any) entry {
		t.Helper()
		require.NoError(t, store.Set(t.Context(), platform.ConnectionInstance{
			Kind: "api", Name: "crm", Config: config, Description: description, CreatedBy: "ana", UpdatedAt: time.Now(),
		}))
		return newest(t, db)
	}
	config := func(credential string) map[string]any {
		return map[string]any{"base_url": "https://a", "credential": credential, "sk-live-3": "x"}
	}
	assert.Equal(t, entry{"connection", "api/crm", "create", "ana", []string{"base_url", "credential", "description", configlog.OtherFields}},
		save("CRM", config("one")))
	assert.Equal(t, []string{}, save("CRM", config("one")).fields, "a secret saved again as it was, sealed anew, did not change")
	assert.Equal(t, entry{"connection", "api/crm", "update", "ana", []string{"credential"}}, save("CRM", config("two")))

	require.NoError(t, store.Delete(configlog.WithAuthor(t.Context(), "bo"), "api", "crm"))
	assert.Equal(t, entry{"connection", "api/crm", "delete", "bo", []string{"base_url", "credential", "description", configlog.OtherFields}}, newest(t, db))
	require.ErrorIs(t, store.Delete(t.Context(), "api", "crm"), platform.ErrConnectionNotFound)
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM config_changelog`).Scan(&n))
	assert.Equal(t, 4, n, "deleting what is not there is not a change")
}

// The parts of Settings kept in tables of their own.
func TestSettingsTables_RealDB_Record(t *testing.T) {
	db := testdb.New(t)
	by := func(author string) context.Context { return configlog.WithAuthor(t.Context(), author) }

	channels := notifychannel.NewPostgresStore(db)
	ops := notification.Channel{Name: "ops", Kind: notification.ChannelKindWebhook, Connection: "hook", Target: "/in", CreatedBy: "ana"}
	require.NoError(t, channels.Set(by("ana"), ops))
	assert.Equal(t, entry{"setting", "channel/ops", "create", "ana", []string{"connection", "kind", "target"}}, newest(t, db))
	ops.Enabled = true
	require.NoError(t, channels.Set(by("bo"), ops))
	assert.Equal(t, entry{"setting", "channel/ops", "update", "bo", []string{"enabled"}}, newest(t, db))
	require.NoError(t, channels.Delete(by("bo"), "ops"))
	assert.Equal(t, entry{"setting", "channel/ops", "delete", "bo", []string{"connection", "enabled", "kind", "target"}}, newest(t, db))

	checks := botcheck.NewStore(db)
	check := botcheck.New("forms")
	put, err := checks.Put(t.Context(), check, "ana")
	require.NoError(t, err)
	assert.Equal(t, "forms", put.Name)
	assert.Equal(t, "create", newest(t, db).action)
	check.Difficulty++
	_, err = checks.Put(t.Context(), check, "bo")
	require.NoError(t, err)
	assert.Equal(t, entry{"setting", "bot_check/forms", "update", "bo", []string{"difficulty"}}, newest(t, db))
	require.NoError(t, checks.Delete(by("cy"), "forms"))
	gone := newest(t, db)
	assert.Equal(t, "delete", gone.action)
	assert.Equal(t, "cy", gone.by)
	assert.NotContains(t, gone.fields, "created_at")
}

func TestPersonaStore_RealDB_Records(t *testing.T) {
	db := testdb.New(t)
	store := personastore.NewPostgresStore(db)
	save := func(p persona.Persona, by string) entry {
		t.Helper()
		require.NoError(t, store.Set(t.Context(), personastore.DefinitionFromPersona(&p, by)))
		return newest(t, db)
	}
	p := persona.Persona{Name: "analyst", DisplayName: "Analyst", Roles: []string{"analyst"}}
	made := save(p, "ana")
	assert.Equal(t, "create", made.action)
	assert.Contains(t, made.fields, "roles")
	assert.NotContains(t, made.fields, "created_by")
	p.Description = "Reads sales"
	assert.Equal(t, entry{"persona", "analyst", "update", "bo", []string{"description"}}, save(p, "bo"))
	require.NoError(t, store.Delete(configlog.WithAuthor(context.Background(), "cy"), "analyst"))
	gone := newest(t, db)
	assert.Equal(t, "delete", gone.action)
	assert.Equal(t, "cy", gone.by)
	assert.Contains(t, gone.fields, "description")
}
