package migrate

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq" // postgres driver for the real-database gate

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keyContactVersion is the migration under test: the one that moves the
// contact of an API key out of its address (#3421).
const keyContactVersion = 413

// TestMigrationsAgainstRealPostgres_KeyContact moves what a key made under its
// contact to the key's own address, and leaves a person's things with them.
func TestMigrationsAgainstRealPostgres_KeyContact(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DSN")
	if dsn == "" {
		t.Skip("MIGRATE_TEST_DSN not set; skipping real-Postgres migration gate (run via `make migrate-check`)")
	}
	migratorFactory = newMigrator
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	resetSchema(t, db)
	require.NoError(t, Run(db), "every migration")
	for {
		at, _, err := Version(db)
		require.NoError(t, err)
		if at < keyContactVersion {
			break
		}
		require.NoError(t, Steps(db, -1), "back to the revision before it")
	}

	exec := func(statements ...string) {
		t.Helper()
		for _, q := range statements {
			_, err := db.ExecContext(t.Context(), q)
			require.NoError(t, err, q)
		}
	}
	read := func(query string) string {
		t.Helper()
		var out string
		require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&out), query)
		return out
	}
	// The key "nightly" has the address of Dana, a person; "sync" one that
	// nobody else has, from the configuration file; "hers" is Dana's own key.
	exec(`INSERT INTO users (email, confirmed) VALUES ('dana@example.com', true)`,
		`INSERT INTO api_keys (name, key_hash, email, user_email) VALUES ('nightly', 'h1', 'Dana@example.com', ''), ('hers', 'h2', 'dana@example.com', 'dana@example.com'), ('bare', 'h3', 'bare@apikey.local', ''),
			('CI', 'h9', '', ''), ('ci', 'h10', '', '')`,
		`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('team@example.com', 'apikey:sync', false), ('dana@example.com', 'sub-dana', true)`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'apikey:nightly', 'dana@example.com', 'a', 't', 'b', 'k')`,
		`INSERT INTO scripts (id, name, source_code, owner_email) VALUES
			('11111111-1111-1111-1111-111111111111', 'keys', 'x', 'dana@example.com'), ('22222222-2222-2222-2222-222222222222', 'danas', 'x', 'dana@example.com'),
			('33333333-3333-3333-3333-333333333333', 'synced', 'x', 'team@example.com')`,
		`INSERT INTO script_versions (script_id, version, source_code, author, author_subject) VALUES
			('11111111-1111-1111-1111-111111111111', 1, 'x', 'dana@example.com', 'apikey:nightly'), ('22222222-2222-2222-2222-222222222222', 1, 'x', 'dana@example.com', 'sub-dana')`,
		`INSERT INTO prompts (name, content, scope, owner_email) VALUES ('made-by-key', 'x', 'personal', 'dana@example.com'), ('danas', 'x', 'personal', 'dana@example.com')`,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'shop', 'dana@example.com', 'dana@example.com'), ('s2', 'sync-site', 'team@example.com', 'team@example.com')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'plan', 'team@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('p1', 'team@example.com', 'lead', 'team@example.com')`,
		`INSERT INTO memory_records (id, created_by, content) VALUES ('m1', 'team@example.com', 'of the key'), ('m2', 'dana@example.com', 'of Dana')`,
		`INSERT INTO audit_logs (id, timestamp, user_id, user_email, tool_name, parameters, success) VALUES
			('l1', NOW(), 'apikey:nightly', 'dana@example.com', 'manage_prompt', '{"command":"create","name":"made-by-key"}', true),
			('l2', NOW(), 'apikey:nightly', 'dana@example.com', 'manage_site', '{"command":"create","site":"shop","name":"shop"}', true),
			('l3', NOW(), 'sub-dana', 'dana@example.com', 'manage_prompt', '{"command":"create","name":"danas"}', true)`)

	// The team address was also given things, for whoever reads its mail.
	exec(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('sh1', 'a1', 'tok1', 'dana@example.com', 'team@example.com', 'editor'), ('sh2', 'a1', 'tok2', 'dana@example.com', 'dana@example.com', 'viewer')`,
		`INSERT INTO site_grants (site_id, email, level, granted_by) VALUES ('s1', 'team@example.com', 'view', 'dana@example.com')`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a2', 'apikey:gone', 'gone@apikey.local', 'a', 't', 'b', 'k')`)

	require.NoError(t, Steps(db, 1), "apply the migration")

	assert.Equal(t, "Dana@example.com|", read(`SELECT contact || '|' || email FROM api_keys WHERE name = 'nightly'`))
	assert.Equal(t, "|", read(`SELECT contact || '|' || email FROM api_keys WHERE name = 'bare'`), "an address of its own is no contact")
	assert.Equal(t, "dana@example.com", read(`SELECT user_email FROM api_keys WHERE name = 'hers'`))
	assert.Equal(t, "danas=dana@example.com keys=nightly@apikey.local synced=sync@apikey.local", read(`SELECT string_agg(name || '=' || owner_email, ' ' ORDER BY name) FROM scripts`))
	assert.Equal(t, "nightly@apikey.local dana@example.com", read(`SELECT string_agg(author, ' ' ORDER BY script_id) FROM script_versions`))
	assert.Equal(t, "danas=dana@example.com made-by-key=nightly@apikey.local", read(`SELECT string_agg(name || '=' || owner_email, ' ' ORDER BY name) FROM prompts`))
	assert.Equal(t, "shop=dana@example.com sync-site=sync@apikey.local", read(`SELECT string_agg(name || '=' || owner_email, ' ' ORDER BY name) FROM sites`))
	assert.Equal(t, "s1 nightly@apikey.local manage,s1 sync@apikey.local view,s1 team@example.com view", read(`SELECT string_agg(site_id || ' ' || email || ' ' || level, ',' ORDER BY email) FROM site_grants`), "the key goes on working on what it made")
	assert.Equal(t, "sync@apikey.local lead,team@example.com lead", read(`SELECT string_agg(email || ' ' || role, ',' ORDER BY email) FROM project_members`))
	assert.Equal(t, "sync@apikey.local dana@example.com", read(`SELECT string_agg(created_by, ' ' ORDER BY id) FROM memory_records`))
	assert.Equal(t, "nightly@apikey.local", read(`SELECT owner_email FROM portal_assets WHERE id = 'a1'`), "who is told about it")
	assert.Equal(t, "dana@example.com viewer,sync@apikey.local editor,team@example.com editor", read(`SELECT string_agg(shared_with_email || ' ' || permission, ',' ORDER BY shared_with_email) FROM portal_shares`),
		"what was given to an address stays with it")
	assert.Equal(t, "bare,ci,gone,nightly,sync", read(`SELECT string_agg(split_part(address, '@', 1), ',' ORDER BY address) FROM identity_subjects WHERE address LIKE '%@apikey.local'`), "the names that were used")
	assert.Equal(t, "sub-dana", read(`SELECT string_agg(subject, ',') FROM identity_subjects WHERE address NOT LIKE '%@apikey.local'`))
	assert.Equal(t, "bare false nightly true", read(`SELECT string_agg(acts_as || ' ' || was_contact, ' ' ORDER BY name) FROM api_keys WHERE user_email = '' AND lower(name) <> 'ci'`))

	// A name that was used gives a new key nothing, in any case; a new one does.
	exec(`INSERT INTO api_keys (name, key_hash) VALUES ('Gone', 'h5'), ('fresh', 'h6'), ('sync', 'h7')`)
	assert.Equal(t, "fresh Gone~ID sync~ID", read(`SELECT string_agg(replace(acts_as, left(id::text, 8), 'ID'), ' ' ORDER BY lower(name)) FROM api_keys WHERE key_hash IN ('h5', 'h6', 'h7')`))
	exec(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email) VALUES ('sh3', 'a1', 'tok3', 'dana@example.com', 'fresh@apikey.local')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('p1', 'fresh@apikey.local', 'member', 'dana@example.com')`,
		`INSERT INTO site_grants (site_id, email, level, granted_by) VALUES ('s1', 'fresh@apikey.local', 'view', 'dana@example.com')`,
		`DELETE FROM api_keys WHERE name = 'fresh'`)
	assert.Equal(t, "true 0 0", read(`SELECT concat_ws(' ', (SELECT revoked::text FROM portal_shares WHERE id = 'sh3'),
		(SELECT count(*) FROM project_members WHERE email LIKE 'fresh@%'), (SELECT count(*) FROM site_grants WHERE email LIKE 'fresh@%'))`), "what was given to a key ends with it")
	exec(`INSERT INTO api_keys (name, key_hash) VALUES ('fresh', 'h8')`)
	assert.Equal(t, "fresh~ID", read(`SELECT replace(acts_as, left(id::text, 8), 'ID') FROM api_keys WHERE name = 'fresh'`))

	// Two keys from before share an address when their names differ in case only:
	// what was given to it is there until the second one is deleted, too.
	exec(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email) VALUES ('sh4', 'a1', 'tok4', 'dana@example.com', 'ci@apikey.local')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('p1', 'ci@apikey.local', 'member', 'dana@example.com')`,
		`INSERT INTO site_grants (site_id, email, level, granted_by) VALUES ('s1', 'ci@apikey.local', 'view', 'dana@example.com')`)
	given := `SELECT concat_ws(' ', (SELECT revoked::text FROM portal_shares WHERE id = 'sh4'),
		(SELECT count(*) FROM project_members WHERE email = 'ci@apikey.local'), (SELECT count(*) FROM site_grants WHERE email = 'ci@apikey.local'))`
	exec(`DELETE FROM api_keys WHERE name = 'CI'`)
	assert.Equal(t, "false 1 1", read(given), "the other key still works")
	exec(`DELETE FROM api_keys WHERE name = 'ci'`)
	assert.Equal(t, "true 0 0", read(given))

	// The release before writes the address as it did.
	exec(`INSERT INTO api_keys (name, key_hash, email, user_email) VALUES ('late', 'h4', 'dana@example.com', '')`)
	assert.Equal(t, "dana@example.com|", read(`SELECT contact || '|' || email FROM api_keys WHERE name = 'late'`))

	require.NoError(t, Steps(db, -1), "and back")
	assert.Equal(t, "dana@example.com", read(`SELECT email FROM api_keys WHERE name = 'late'`))
}
