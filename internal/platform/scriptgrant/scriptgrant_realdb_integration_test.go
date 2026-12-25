//go:build integration

package scriptgrant

import (
	"context"
	"database/sql"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func addScript(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var id string
	require.NoError(t, db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ($1, 'jane@example.com') RETURNING id::text`, name).Scan(&id))
	return id
}

func addKey(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO api_keys (name, key_hash) VALUES ($1, 'x')`, name)
	require.NoError(t, err)
}

func dropKey(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	_, err := db.Exec(`DELETE FROM api_keys WHERE name = $1`, name)
	require.NoError(t, err)
}

func addEndpoint(t *testing.T, db *sql.DB, scriptID, name string, callers ...string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit, callers)
		VALUES ($1, $2, '{GET}', 'authenticated', 10, 1048576, 1024, 10, 10, $3)`, scriptID, name, pq.Array(callers))
	require.NoError(t, err)
}

func callersOf(t *testing.T, db *sql.DB, name string) []string {
	t.Helper()
	var out []string
	require.NoError(t, db.QueryRow(`SELECT callers FROM script_endpoints WHERE name = $1`, name).Scan(pq.Array(&out)))
	return out
}

// allows is whether the stored key of the name, or the configuration file's
// where there is none, may run the automation.
func allows(t *testing.T, s *PostgresStore, id, key string) bool {
	t.Helper()
	var keyID string
	require.NoError(t, s.db.QueryRow(`SELECT COALESCE((SELECT id::text FROM api_keys WHERE name = $1), '')`, key).Scan(&keyID))
	return allowsKey(t, s, id, key, keyID)
}

func allowsKey(t *testing.T, s *PostgresStore, id, key, keyID string) bool {
	t.Helper()
	c := Caller{UserID: "apikey:" + key, KeyID: keyID}
	ok, err := s.Allows(t.Context(), id, c)
	require.NoError(t, err)
	ids, err := s.GrantedScriptIDs(t.Context(), c)
	require.NoError(t, err)
	assert.Equal(t, ok, len(ids) == 1, "the check and the list agree")
	return ok
}

// Access given to a key ends when the key is deleted, and a new key that takes
// its name has none of it (#3421).
func TestKeyAccessEndsWithTheKey_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, id := NewPostgres(db), addScript(t, db, "report")
	addKey(t, db, "till")
	require.NoError(t, s.Add(t.Context(), Grant{ScriptID: id, Kind: KindAPIKey, Principal: "till", GrantedBy: "jane@example.com"},
		Grant{ScriptID: id, Kind: KindRole, Principal: "till", GrantedBy: "jane@example.com"}))
	addEndpoint(t, db, id, "stock", "persona:analyst", "api_key:till")
	assert.True(t, allows(t, s, id, "till"))

	dropKey(t, db, "till")
	assert.False(t, allows(t, s, id, "till"))
	assert.Equal(t, []string{"persona:analyst", "deleted_key:till"}, callersOf(t, db, "stock"))
	grants, err := s.List(t.Context(), id)
	require.NoError(t, err)
	kinds := []string{grants[0].Kind, grants[1].Kind}
	assert.ElementsMatch(t, []string{KindRole, KindDeletedKey}, kinds, "the owner still sees that a key had access")

	addKey(t, db, "till")
	assert.False(t, allows(t, s, id, "till"), "a new key of the same name starts with nothing")
	assert.NotContains(t, callersOf(t, db, "stock"), "api_key:till")

	require.NoError(t, s.Add(t.Context(), Grant{ScriptID: id, Kind: KindAPIKey, Principal: "till"}))
	assert.True(t, allows(t, s, id, "till"), "and can be given access itself")
	dropKey(t, db, "till")
	assert.False(t, allows(t, s, id, "till"), "a second deletion of the same name ends it as well")
}

// A key made in the portal and one of the configuration file can have the same
// name. What one was given, the other does not have.
func TestTwoKeysOfOneName_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, id, other := NewPostgres(db), addScript(t, db, "report"), addScript(t, db, "other")
	give := func(script string) {
		t.Helper()
		require.NoError(t, s.Add(t.Context(), Grant{ScriptID: script, Kind: KindAPIKey, Principal: "till"}))
	}
	idOf := func() (keyID string) {
		t.Helper()
		require.NoError(t, db.QueryRow(`SELECT id::text FROM api_keys WHERE name = 'till'`).Scan(&keyID))
		return keyID
	}

	addKey(t, db, "till")
	give(id)
	assert.True(t, allowsKey(t, s, id, "till", idOf()), "the portal's key was given access")
	assert.False(t, allowsKey(t, s, id, "till", ""), "the file's key was not")

	n, err := s.EndGoneKeys(t.Context(), []string{"till"})
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Zero(t, endAfter(t, db, s, nil), "the file's key is gone, which had nothing")
	assert.True(t, allowsKey(t, s, id, "till", idOf()), "and the portal's key keeps what it was given")
	dropKey(t, db, "till")
	assert.False(t, allowsKey(t, s, id, "till", ""), "nor does it take over what the deleted key had")

	give(other)
	assert.True(t, allowsKey(t, s, other, "till", ""), "alone, the file's key is given access itself")
	addKey(t, db, "till")
	assert.False(t, allowsKey(t, s, other, "till", idOf()), "and a key made later has none of it")

	// A person's own key acts as the person, so access goes to the file's key.
	dropKey(t, db, "till")
	_, err = db.Exec(`INSERT INTO api_keys (name, key_hash, user_email) VALUES ('till', 'x', 'jane@example.com')`)
	require.NoError(t, err)
	third := addScript(t, db, "third")
	give(third)
	assert.True(t, allowsKey(t, s, third, "till", ""))
	assert.False(t, allowsKey(t, s, third, "till", idOf()))
	assert.Equal(t, 1, endAfter(t, db, s, nil), "the file's key is gone, whoever else has its name")
	assert.False(t, allowsKey(t, s, third, "till", ""))
}

// What the previous release writes while both run, by name alone, is bound to
// the key of that name.
func TestGrantWrittenByName_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, id := NewPostgres(db), addScript(t, db, "report")
	addKey(t, db, "app")
	for _, name := range []string{"app", "not-made-yet"} {
		_, err := db.Exec(`INSERT INTO script_grants (script_id, principal_kind, principal, granted_by) VALUES ($1, 'api_key', $2, '')`, id, name)
		require.NoError(t, err)
	}
	assert.True(t, allows(t, s, id, "app"))
	assert.False(t, allowsKey(t, s, id, "app", ""), "not to a key of the file with that name")
	addKey(t, db, "not-made-yet")
	assert.False(t, allows(t, s, id, "not-made-yet"), "a key does not find access waiting for it")
}

// A key of the configuration file has no row. Its access lasts as long as the
// file has it.
func TestEndGoneKeys_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, id := NewPostgres(db), addScript(t, db, "report")
	addKey(t, db, "stored")
	for name, want := range map[string]bool{"stored": true, "in-file": true, "left-file": false} {
		there, err := s.KeyExists(context.Background(), name, []string{"in-file"})
		require.NoError(t, err)
		assert.Equal(t, want, there, name)
	}
	for _, name := range []string{"in-file", "left-file", "stored"} {
		require.NoError(t, s.Add(t.Context(), Grant{ScriptID: id, Kind: KindAPIKey, Principal: name}))
	}
	addEndpoint(t, db, id, "stock", "api_key:in-file", "api_key:left-file", "api_key:stored", "api_key:only-here")
	assert.True(t, allows(t, s, id, "left-file"))

	// Another replica has a file with other keys: neither ends what is given
	// to a key of the other, however often each says which it has.
	for range 3 {
		for _, file := range [][]string{{"left-file", "only-here"}, {"in-file"}, nil} {
			n, err := s.EndGoneKeys(t.Context(), file)
			require.NoError(t, err)
			assert.Zero(t, n)
		}
	}
	assert.True(t, allows(t, s, id, "left-file"))

	assert.Equal(t, 2, endAfter(t, db, s, []string{"in-file"}))
	assert.True(t, allows(t, s, id, "in-file"))
	assert.True(t, allows(t, s, id, "stored"))
	assert.False(t, allows(t, s, id, "left-file"))
	assert.Equal(t, []string{"api_key:in-file", "deleted_key:left-file", "api_key:stored", "deleted_key:only-here"}, callersOf(t, db, "stock"))

	assert.Equal(t, 1, endAfter(t, db, s, nil), "a file without keys ends the rest")
	assert.False(t, allows(t, s, id, "in-file"))
}

// endAfter is a pass of a replica whose file has the keys, long after any
// replica had others.
func endAfter(t *testing.T, db *sql.DB, s *PostgresStore, fileKeys []string) int {
	t.Helper()
	_, err := s.EndGoneKeys(t.Context(), fileKeys)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE file_api_keys SET seen_at = seen_at - INTERVAL '2 hours'`)
	require.NoError(t, err)
	n, err := s.EndGoneKeys(t.Context(), fileKeys)
	require.NoError(t, err)
	return n
}

func TestDirectory_RealDB(t *testing.T) {
	db := testdb.New(t)
	addKey(t, db, "till")
	_, err := db.Exec(`INSERT INTO api_keys (name, key_hash, user_email) VALUES ('janes-own', 'x', 'jane@example.com');
		INSERT INTO users (email, roles) VALUES ('jane@example.com', '["dp_analyst","dp_ops"]'), ('sam@example.com', '["dp_analyst"]');
		INSERT INTO user_roles (email, role, assigned_by) VALUES ('sam@example.com', 'dp_night', 'x'), ('jane@example.com', 'dp_analyst', 'x');
		INSERT INTO audit_sessions (session_id, user_id, started_at, last_active_at) VALUES ('s', 'apikey:till', NOW(), '2026-12-01T10:00:00Z')`)
	require.NoError(t, err)
	d := Directory{DB: db, FileKeys: []string{"from-file", "till"}, Personas: func(_ context.Context) []Persona {
		return []Persona{{Name: "z", DisplayName: "Analysts", People: 2}, {Name: "b", People: 0}}
	}}
	all, err := d.All(t.Context())
	require.NoError(t, err)
	names := []string{}
	for _, p := range all {
		names = append(names, p.Kind+":"+p.Name)
	}
	assert.Equal(t, []string{"persona:z", "persona:b", "api_key:from-file", "api_key:till", "role:dp_analyst", "role:dp_night", "role:dp_ops"}, names,
		"a person's own key is not offered")
	assert.Nil(t, all[2].LastUsedAt)
	assert.Empty(t, all[2].Note)
	assert.Contains(t, all[3].Note, "Access goes to the key that was made in the portal.")
	assert.Equal(t, 2026, all[3].LastUsedAt.Year())
	assert.Equal(t, 2, *all[4].People, "a role from both places counts a person once")
	assert.Nil(t, all[3].People)
	require.ErrorIs(t, Check(all, []Grant{{Kind: KindAPIKey, Principal: "janes-own"}}), ErrNoSuchPrincipal)
	require.NoError(t, Check(all, []Grant{{Kind: KindAPIKey, Principal: "from-file"}}))
}

// What a role reaches is said before it is given to a person: the names of its
// automations, and how many they are.
func TestWhatARoleReaches_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, week, stock := NewPostgres(db), addScript(t, db, "week"), addScript(t, db, "stock")
	require.NoError(t, s.Add(t.Context(), Grant{ScriptID: week, Kind: KindRole, Principal: "dp_ops"}, Grant{ScriptID: stock, Kind: KindRole, Principal: "dp_ops"},
		Grant{ScriptID: week, Kind: KindRole, Principal: "dp_night"}, Grant{ScriptID: stock, Kind: KindPersona, Principal: "dp_night"}))

	names, err := s.RoleScriptNames(t.Context(), "dp_ops")
	require.NoError(t, err)
	assert.Equal(t, []string{"stock", "week"}, names)
	names, err = s.RoleScriptNames(t.Context(), "dp_night")
	require.NoError(t, err)
	assert.Equal(t, []string{"week"}, names, "a persona of the role's name is not the role")
	names, err = s.RoleScriptNames(t.Context(), "nobody")
	require.NoError(t, err)
	assert.Equal(t, []string{}, names)

	counts, err := s.CountByRole(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"dp_ops": 2, "dp_night": 1}, counts)
}

func TestKeyExists_RealDB(t *testing.T) {
	db := testdb.New(t)
	addKey(t, db, "till")
	for name, want := range map[string]bool{"till": true, "of-the-file": true, "other": false} {
		there, err := NewPostgres(db).KeyExists(t.Context(), name, []string{"of-the-file"})
		require.NoError(t, err)
		assert.Equal(t, want, there, name)
	}
}
