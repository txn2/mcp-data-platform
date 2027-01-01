package migrate

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	migrateTestFileCount    = 864
	migrateTestSuccess      = "success"
	migrateTestFactoryError = "factory error"
)

// mockMigrator implements the migrator interface for testing.
type mockMigrator struct {
	upErr      error
	downErr    error
	stepsErr   error
	versionVal uint
	dirty      bool
	versionErr error
	closed     int
	// closeSrcErr and closeDBErr are what Close returns.
	closeSrcErr, closeDBErr error
}

func (m *mockMigrator) Up() error         { return m.upErr }
func (m *mockMigrator) Down() error       { return m.downErr }
func (m *mockMigrator) Steps(_ int) error { return m.stepsErr }
func (m *mockMigrator) Close() (source, database error) {
	m.closed++
	return m.closeSrcErr, m.closeDBErr
}

func (m *mockMigrator) Version() (version uint, dirty bool, err error) {
	return m.versionVal, m.dirty, m.versionErr
}

func TestMigrationsEmbedded(t *testing.T) {
	entries, err := migrations.ReadDir("migrations")
	assert.NoError(t, err)
	assert.NotEmpty(t, entries)
	assert.Len(t, entries, migrateTestFileCount)

	expectedFiles := []string{
		"000001_oauth_clients.up.sql",
		"000001_oauth_clients.down.sql",
		"000002_audit_logs.up.sql",
		"000002_audit_logs.down.sql",
		"000003_response_size.up.sql",
		"000003_response_size.down.sql",
		"000004_audit_schema_improvements.up.sql",
		"000004_audit_schema_improvements.down.sql",
		"000005_sessions.up.sql",
		"000005_sessions.down.sql",
		"000006_knowledge_insights.up.sql",
		"000006_knowledge_insights.down.sql",
		"000007_knowledge_lifecycle.up.sql",
		"000007_knowledge_lifecycle.down.sql",
		"000008_knowledge_changesets.up.sql",
		"000008_knowledge_changesets.down.sql",
		"000009_config_store.up.sql",
		"000009_config_store.down.sql",
		"000010_knowledge_source.up.sql",
		"000010_knowledge_source.down.sql",
		"000011_enrichment_tokens.up.sql",
		"000011_enrichment_tokens.down.sql",
		"000012_enrichment_mode.up.sql",
		"000012_enrichment_mode.down.sql",
		"000013_portal_assets.up.sql",
		"000013_portal_assets.down.sql",
		"000014_portal_shares.up.sql",
		"000014_portal_shares.down.sql",
		"000015_portal_share_recipients.up.sql",
		"000015_portal_share_recipients.down.sql",
		"000016_portal_share_email.up.sql",
		"000016_portal_share_email.down.sql",
		"000017_portal_assets_owner_email.up.sql",
		"000017_portal_assets_owner_email.down.sql",
		"000018_portal_share_hide_expiration.up.sql",
		"000018_portal_share_hide_expiration.down.sql",
		"000019_portal_share_notice_text.up.sql",
		"000019_portal_share_notice_text.down.sql",
		"000026_config_entries.up.sql",
		"000026_config_entries.down.sql",
		"000027_connection_instances.up.sql",
		"000027_connection_instances.down.sql",
		"000028_persona_definitions.up.sql",
		"000028_persona_definitions.down.sql",
		"000029_api_keys.up.sql",
		"000029_api_keys.down.sql",
		"000030_prompts.up.sql",
		"000030_prompts.down.sql",
		"000031_memory_records.up.sql",
		"000031_memory_records.down.sql",
		"000032_resources.up.sql",
		"000032_resources.down.sql",
		"000041_drop_legacy_per_kind_oauth_token_tables.up.sql",
		"000041_drop_legacy_per_kind_oauth_token_tables.down.sql",
		"000046_api_catalog_embedding_jobs_progress.up.sql",
		"000046_api_catalog_embedding_jobs_progress.down.sql",
		"000049_api_catalog_specs_title_description.up.sql",
		"000049_api_catalog_specs_title_description.down.sql",
		"000050_unify_oauth_connection_config.up.sql",
		"000050_unify_oauth_connection_config.down.sql",
		"000051_index_jobs.up.sql",
		"000051_index_jobs.down.sql",
		"000052_drop_api_catalog_embedding_jobs.up.sql",
		"000052_drop_api_catalog_embedding_jobs.down.sql",
		"000053_tool_embeddings.up.sql",
		"000053_tool_embeddings.down.sql",
		// The newest pair, so the spot-check covers the end of the
		// sequence as well as its start: a migration added without its
		// down file fails here rather than only at the count.
		"000152_table_registration_all_varchar.up.sql",
		"000152_table_registration_all_varchar.down.sql",
		"000158_resource_version_sha256.up.sql",
		"000158_resource_version_sha256.down.sql",
		"000159_thumbnail_attempts.up.sql",
		"000159_thumbnail_attempts.down.sql",
		"000160_resource_folders.up.sql",
		"000160_resource_folders.down.sql",
		"000161_webhooks.up.sql",
		"000161_webhooks.down.sql",
		"000162_office_tiles_cleared.up.sql",
		"000162_office_tiles_cleared.down.sql",
		"000247_script_handlers.up.sql",
		"000247_script_handlers.down.sql",
		"000248_call_handlers.up.sql",
		"000248_call_handlers.down.sql",
		"000249_site_environment_status.up.sql",
		"000249_site_environment_status.down.sql",
		"000250_site_traffic.up.sql",
		"000250_site_traffic.down.sql",
		"000251_webhook_ack_buckets.up.sql",
		"000251_webhook_ack_buckets.down.sql",
		"000252_resource_upload_links.up.sql",
		"000252_resource_upload_links.down.sql",
		"000253_site_tiles.up.sql",
		"000253_site_tiles.down.sql",
		"000254_integrations.up.sql",
		"000254_integrations.down.sql",
		"000255_site_tile_attempt_renderer.up.sql",
		"000255_site_tile_attempt_renderer.down.sql",
		"000256_folder_write_grants.up.sql",
		"000256_folder_write_grants.down.sql",
		"000257_linked_site_parts.up.sql",
		"000257_linked_site_parts.down.sql",
		"000258_site_domain_primary.up.sql",
		"000258_site_domain_primary.down.sql",
		"000259_application_environments.up.sql",
		"000259_application_environments.down.sql",
		"000260_application_environment_schemas.up.sql",
		"000260_application_environment_schemas.down.sql",
	}

	fileNames := make(map[string]bool)
	for _, e := range entries {
		fileNames[e.Name()] = true
	}

	for _, expected := range expectedFiles {
		assert.True(t, fileNames[expected], "expected migration file %s to exist", expected)
	}
}

func TestMigrationFilesNotEmpty(t *testing.T) {
	files := []string{
		"migrations/000001_oauth_clients.up.sql",
		"migrations/000001_oauth_clients.down.sql",
		"migrations/000002_audit_logs.up.sql",
		"migrations/000002_audit_logs.down.sql",
		"migrations/000003_response_size.up.sql",
		"migrations/000003_response_size.down.sql",
		"migrations/000004_audit_schema_improvements.up.sql",
		"migrations/000004_audit_schema_improvements.down.sql",
		"migrations/000005_sessions.up.sql",
		"migrations/000005_sessions.down.sql",
		"migrations/000006_knowledge_insights.up.sql",
		"migrations/000006_knowledge_insights.down.sql",
		"migrations/000007_knowledge_lifecycle.up.sql",
		"migrations/000007_knowledge_lifecycle.down.sql",
		"migrations/000008_knowledge_changesets.up.sql",
		"migrations/000008_knowledge_changesets.down.sql",
		"migrations/000009_config_store.up.sql",
		"migrations/000009_config_store.down.sql",
		"migrations/000010_knowledge_source.up.sql",
		"migrations/000010_knowledge_source.down.sql",
		"migrations/000013_portal_assets.up.sql",
		"migrations/000013_portal_assets.down.sql",
		"migrations/000014_portal_shares.up.sql",
		"migrations/000014_portal_shares.down.sql",
		"migrations/000015_portal_share_recipients.up.sql",
		"migrations/000015_portal_share_recipients.down.sql",
		"migrations/000016_portal_share_email.up.sql",
		"migrations/000016_portal_share_email.down.sql",
		"migrations/000017_portal_assets_owner_email.up.sql",
		"migrations/000017_portal_assets_owner_email.down.sql",
		"migrations/000031_memory_records.up.sql",
		"migrations/000031_memory_records.down.sql",
		"migrations/000032_resources.up.sql",
		"migrations/000032_resources.down.sql",
	}

	for _, file := range files {
		content, err := migrations.ReadFile(file)
		assert.NoError(t, err, "failed to read %s", file)
		assert.NotEmpty(t, content, "migration file %s should not be empty", file)
	}
}

func TestMigrationUpFilesContainCreateTable(t *testing.T) {
	upFiles := []string{
		"migrations/000001_oauth_clients.up.sql",
		"migrations/000002_audit_logs.up.sql",
		"migrations/000005_sessions.up.sql",
		"migrations/000006_knowledge_insights.up.sql",
		"migrations/000008_knowledge_changesets.up.sql",
		"migrations/000013_portal_assets.up.sql",
		"migrations/000014_portal_shares.up.sql",
	}

	for _, file := range upFiles {
		content, err := migrations.ReadFile(file)
		assert.NoError(t, err)
		assert.Contains(t, string(content), "CREATE TABLE", "up migration %s should contain CREATE TABLE", file)
	}
}

func TestMigrationDownFilesContainDropTable(t *testing.T) {
	downFiles := []string{
		"migrations/000001_oauth_clients.down.sql",
		"migrations/000002_audit_logs.down.sql",
		"migrations/000005_sessions.down.sql",
		"migrations/000006_knowledge_insights.down.sql",
		"migrations/000008_knowledge_changesets.down.sql",
		"migrations/000013_portal_assets.down.sql",
		"migrations/000014_portal_shares.down.sql",
	}

	for _, file := range downFiles {
		content, err := migrations.ReadFile(file)
		assert.NoError(t, err)
		assert.Contains(t, string(content), "DROP TABLE", "down migration %s should contain DROP TABLE", file)
	}
}

func TestRun(t *testing.T) {
	origFactory := migratorFactory
	defer func() { migratorFactory = origFactory }()

	t.Run(migrateTestSuccess, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{versionVal: 2}, nil
		}

		err := Run(nil)
		assert.NoError(t, err)
	})

	t.Run("no change is not an error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{upErr: migrate.ErrNoChange, versionVal: 2}, nil
		}

		err := Run(nil)
		assert.NoError(t, err)
	})

	t.Run("up error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{upErr: errors.New("up failed")}, nil
		}

		err := Run(nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "running migrations")
	})

	t.Run(migrateTestFactoryError, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return nil, errors.New("factory failed")
		}

		err := Run(nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "factory failed")
	})

	t.Run("version error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{versionErr: errors.New("version failed")}, nil
		}

		err := Run(nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "getting migration version")
	})

	t.Run("nil version is not an error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{versionErr: migrate.ErrNilVersion}, nil
		}

		err := Run(nil)
		assert.NoError(t, err)
	})

	t.Run("dirty state logs warning", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{versionVal: 2, dirty: true}, nil
		}

		err := Run(nil)
		assert.NoError(t, err)
	})
}

func TestVersion(t *testing.T) {
	origFactory := migratorFactory
	defer func() { migratorFactory = origFactory }()

	t.Run(migrateTestSuccess, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{versionVal: 5, dirty: false}, nil
		}

		version, dirty, err := Version(nil)
		assert.NoError(t, err)
		assert.Equal(t, uint(5), version)
		assert.False(t, dirty)
	})

	t.Run(migrateTestFactoryError, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return nil, errors.New("factory failed")
		}

		_, _, err := Version(nil)
		assert.Error(t, err)
	})
}

func TestDown(t *testing.T) {
	origFactory := migratorFactory
	defer func() { migratorFactory = origFactory }()

	t.Run(migrateTestSuccess, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{}, nil
		}

		err := Down(nil)
		assert.NoError(t, err)
	})

	t.Run("no change is not an error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{downErr: migrate.ErrNoChange}, nil
		}

		err := Down(nil)
		assert.NoError(t, err)
	})

	t.Run("down error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{downErr: errors.New("down failed")}, nil
		}

		err := Down(nil)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "rolling back migrations")
	})

	t.Run(migrateTestFactoryError, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return nil, errors.New("factory failed")
		}

		err := Down(nil)
		assert.Error(t, err)
	})
}

func TestSteps(t *testing.T) {
	origFactory := migratorFactory
	defer func() { migratorFactory = origFactory }()

	t.Run(migrateTestSuccess, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{}, nil
		}

		err := Steps(nil, 1)
		assert.NoError(t, err)
	})

	t.Run("no change is not an error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{stepsErr: migrate.ErrNoChange}, nil
		}

		err := Steps(nil, 1)
		assert.NoError(t, err)
	})

	t.Run("steps error", func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return &mockMigrator{stepsErr: errors.New("steps failed")}, nil
		}

		err := Steps(nil, 1)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "stepping migrations")
	})

	t.Run(migrateTestFactoryError, func(t *testing.T) {
		migratorFactory = func(_ *sql.DB) (migrator, error) {
			return nil, errors.New("factory failed")
		}

		err := Steps(nil, 1)
		assert.Error(t, err)
	})
}

func TestMigration004_UpContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000004_audit_schema_improvements.up.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	// Must drop the redundant column.
	assert.Contains(t, migrationSQL, "DROP COLUMN", "up migration should drop response_token_estimate")
	assert.Contains(t, migrationSQL, "response_token_estimate")

	// Must add all 7 new columns.
	newColumns := []string{
		"session_id", "request_chars", "transport",
		"enrichment_applied", "content_blocks", "authorized", "source",
	}
	for _, col := range newColumns {
		assert.Contains(t, migrationSQL, "ADD COLUMN "+col,
			"up migration should add column %s", col)
	}

	// Must create index on session_id.
	assert.Contains(t, migrationSQL, "CREATE INDEX")
	assert.Contains(t, migrationSQL, "idx_audit_logs_session_id")
}

func TestMigration004_DownContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000004_audit_schema_improvements.down.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	// Must drop the index.
	assert.Contains(t, migrationSQL, "DROP INDEX")
	assert.Contains(t, migrationSQL, "idx_audit_logs_session_id")

	// Must drop all 7 new columns.
	droppedColumns := []string{
		"source", "authorized", "content_blocks",
		"enrichment_applied", "transport", "request_chars", "session_id",
	}
	for _, col := range droppedColumns {
		assert.Contains(t, migrationSQL, "DROP COLUMN IF EXISTS "+col,
			"down migration should drop column %s", col)
	}

	// Must restore the redundant column.
	assert.Contains(t, migrationSQL, "ADD COLUMN response_token_estimate")
}

func TestMigration005_UpContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000005_sessions.up.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	assert.Contains(t, migrationSQL, "CREATE TABLE")
	assert.Contains(t, migrationSQL, "sessions")

	expectedColumns := []string{
		"id", "user_id", "created_at", "last_active_at", "expires_at", "state",
	}
	for _, col := range expectedColumns {
		assert.Contains(t, migrationSQL, col,
			"up migration should contain column %s", col)
	}

	assert.Contains(t, migrationSQL, "idx_sessions_expires_at")
	assert.Contains(t, migrationSQL, "idx_sessions_user_id")
}

func TestMigration005_DownContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000005_sessions.down.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	assert.Contains(t, migrationSQL, "DROP TABLE")
	assert.Contains(t, migrationSQL, "sessions")
}

func TestMigration006_UpContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000006_knowledge_insights.up.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	assert.Contains(t, migrationSQL, "CREATE TABLE")
	assert.Contains(t, migrationSQL, "knowledge_insights")

	expectedColumns := []string{
		"id", "created_at", "session_id", "captured_by", "persona",
		"category", "insight_text", "confidence", "entity_urns",
		"related_columns", "suggested_actions", "status",
	}
	for _, col := range expectedColumns {
		assert.Contains(t, migrationSQL, col,
			"up migration should contain column %s", col)
	}

	expectedIndexes := []string{
		"idx_knowledge_insights_session_id",
		"idx_knowledge_insights_captured_by",
		"idx_knowledge_insights_status",
		"idx_knowledge_insights_category",
		"idx_knowledge_insights_created_at",
	}
	for _, idx := range expectedIndexes {
		assert.Contains(t, migrationSQL, idx,
			"up migration should contain index %s", idx)
	}
}

func TestMigration006_DownContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000006_knowledge_insights.down.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	assert.Contains(t, migrationSQL, "DROP TABLE")
	assert.Contains(t, migrationSQL, "knowledge_insights")
}

func TestMigration007_UpContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000007_knowledge_lifecycle.up.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	// Must add lifecycle columns to knowledge_insights.
	assert.Contains(t, migrationSQL, "ALTER TABLE")
	assert.Contains(t, migrationSQL, "knowledge_insights")

	expectedColumns := []string{
		"reviewed_by",
		"reviewed_at",
		"review_notes",
	}
	for _, col := range expectedColumns {
		assert.Contains(t, migrationSQL, col,
			"up migration should add column %s", col)
	}
}

func TestMigration007_DownContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000007_knowledge_lifecycle.down.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	assert.Contains(t, migrationSQL, "ALTER TABLE")
	assert.Contains(t, migrationSQL, "knowledge_insights")

	droppedColumns := []string{
		"review_notes",
		"reviewed_at",
		"reviewed_by",
	}
	for _, col := range droppedColumns {
		assert.Contains(t, migrationSQL, "DROP COLUMN IF EXISTS "+col,
			"down migration should drop column %s", col)
	}
}

func TestMigration008_UpContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000008_knowledge_changesets.up.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	// Must create the knowledge_changesets table.
	assert.Contains(t, migrationSQL, "CREATE TABLE")
	assert.Contains(t, migrationSQL, "knowledge_changesets")

	expectedColumns := []string{
		"id", "created_at", "target_urn", "change_type",
		"previous_value", "new_value", "source_insight_ids",
		"approved_by", "applied_by", "rolled_back",
		"rolled_back_by", "rolled_back_at",
	}
	for _, col := range expectedColumns {
		assert.Contains(t, migrationSQL, col,
			"up migration should contain column %s", col)
	}

	// Must create indexes.
	expectedIndexes := []string{
		"idx_knowledge_changesets_target_urn",
		"idx_knowledge_changesets_applied_by",
		"idx_knowledge_changesets_rolled_back",
		"idx_knowledge_changesets_created_at",
	}
	for _, idx := range expectedIndexes {
		assert.Contains(t, migrationSQL, idx,
			"up migration should contain index %s", idx)
	}

	// Must also add apply tracking columns to knowledge_insights.
	applyColumns := []string{
		"applied_by",
		"applied_at",
		"changeset_ref",
	}
	for _, col := range applyColumns {
		assert.Contains(t, migrationSQL, col,
			"up migration should add apply tracking column %s to knowledge_insights", col)
	}
}

func TestMigration008_DownContent(t *testing.T) {
	content, err := migrations.ReadFile("migrations/000008_knowledge_changesets.down.sql")
	require.NoError(t, err)
	migrationSQL := string(content)

	// Must drop apply tracking columns from knowledge_insights.
	droppedColumns := []string{
		"changeset_ref",
		"applied_at",
		"applied_by",
	}
	for _, col := range droppedColumns {
		assert.Contains(t, migrationSQL, "DROP COLUMN IF EXISTS "+col,
			"down migration should drop column %s", col)
	}

	// Must drop the knowledge_changesets table.
	assert.Contains(t, migrationSQL, "DROP TABLE")
	assert.Contains(t, migrationSQL, "knowledge_changesets")
}

// TestMigrationTablesHaveConsumers verifies that every table created by a
// migration is actually referenced (INSERT, SELECT, UPDATE, or DELETE) in
// non-test, non-migration Go source code. This prevents "vaporware" tables
// that exist in the database but are never used by the running application.
//
// The corpus covers pkg/ and internal/ alike: a store that moves out of the
// public surface into an implementation seam is still the table's consumer,
// and a gate that only reads pkg/ would call the table orphaned the moment it
// moved (#1121).
//
// If this test fails, one of two things is true:
//  1. A migration creates a table that no Go code uses — delete the migration.
//  2. Go code exists but isn't wired up — wire it into the platform or delete it.
func TestMigrationTablesHaveConsumers(t *testing.T) {
	// 1. Extract all table names from CREATE TABLE statements in up migrations.
	entries, err := migrations.ReadDir("migrations")
	require.NoError(t, err)

	createTableRe := regexp.MustCompile(`(?i)CREATE TABLE\s+(?:IF NOT EXISTS\s+)?(\w+)`)
	dropTableRe := regexp.MustCompile(`(?i)DROP TABLE\s+(?:IF EXISTS\s+)?(\w+)`)
	// A rename retires one name and introduces another, which is neither a
	// create nor a drop. Without it a renamed table is still checked for
	// consumers under a name no code can reference, and the name it now
	// carries is never checked at all.
	renameTableRe := regexp.MustCompile(`(?i)ALTER TABLE\s+(?:IF EXISTS\s+)?(\w+)\s+RENAME TO\s+(\w+)`)

	// Track create / drop events in migration-file order so a table
	// that's created in an early migration and later dropped (because
	// the feature it backed has been retired) is correctly omitted
	// from the consumer check — its only references in the codebase
	// are by definition the migrations themselves.
	tableLive := make(map[string]bool)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		content, readErr := migrations.ReadFile("migrations/" + entry.Name())
		require.NoError(t, readErr)
		migrationSQL := string(content)

		for _, m := range createTableRe.FindAllStringSubmatch(migrationSQL, -1) {
			table := m[1]
			if strings.HasSuffix(table, "_default") {
				// Partition declaration, not a real table.
				continue
			}
			tableLive[table] = true
		}
		for _, m := range dropTableRe.FindAllStringSubmatch(migrationSQL, -1) {
			tableLive[m[1]] = false
		}
		for _, m := range renameTableRe.FindAllStringSubmatch(migrationSQL, -1) {
			tableLive[m[1]] = false
			tableLive[m[2]] = true
		}
	}

	var tables []string
	for name, live := range tableLive {
		if live {
			tables = append(tables, name)
		}
	}
	require.NotEmpty(t, tables, "migrations should leave at least one live table after all CREATE/DROP events")

	// 2. Collect all non-test, non-migration Go source files under pkg/ and
	// internal/, the two trees that hold first-party stores.
	repoRoot := "../../.."
	var goFiles []string
	for _, tree := range []string{"/pkg", "/internal"} {
		collectErr := collectGoSourceFiles(repoRoot+tree, &goFiles)
		require.NoError(t, collectErr, "failed to walk %s directory", tree)
	}
	require.NotEmpty(t, goFiles, "should find Go source files under pkg/ and internal/")

	// 3. Read all source files into a single corpus.
	var corpus strings.Builder
	for _, path := range goFiles {
		content, readErr := os.ReadFile(path) //nolint:gosec // test reads source files, not user input
		require.NoError(t, readErr)
		corpus.Write(content)  //nolint:revive // strings.Builder.Write never returns an error
		corpus.WriteByte('\n') //nolint:revive // strings.Builder.WriteByte never returns an error
	}
	source := corpus.String()

	// 4. For each table, verify at least one DML reference exists.
	dmlPatterns := []string{
		`INSERT INTO %s`,
		`FROM %s`,
		`UPDATE %s`,
		`DELETE FROM %s`,
	}

	for _, table := range tables {
		found := false
		for _, pattern := range dmlPatterns {
			if strings.Contains(source, strings.ReplaceAll(
				pattern, "%s", table,
			)) {
				found = true
				break
			}
		}
		assert.True(t, found,
			"table %q is created by a migration but no non-test Go code references it "+
				"(INSERT, SELECT, UPDATE, or DELETE). Either wire up the table or remove the migration.",
			table)
	}
}

// collectGoSourceFiles walks dir recursively and appends non-test, non-migration
// Go source file paths to dst.
func collectGoSourceFiles(dir string, dst *[]string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reading directory %s: %w", dir, err)
	}
	for _, entry := range entries {
		path := dir + "/" + entry.Name()
		if entry.IsDir() {
			if entry.Name() == "migrate" || entry.Name() == "vendor" {
				continue // skip migration SQL and vendor
			}
			if err := collectGoSourceFiles(path, dst); err != nil {
				return err
			}
			continue
		}
		if strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
			*dst = append(*dst, path)
		}
	}
	return nil
}

// TestMigration004_ColumnConsistency verifies that columns added by
// migration 004 appear in the store's INSERT and SELECT queries.
// This catches drift between DDL (migration) and DML (store.go, insert.go).
func TestMigration004_ColumnConsistency(t *testing.T) {
	// Read the up migration to extract ADD COLUMN names.
	migrationContent, err := migrations.ReadFile("migrations/000004_audit_schema_improvements.up.sql")
	require.NoError(t, err)

	addColRe := regexp.MustCompile(`ADD COLUMN\s+(\w+)`)
	matches := addColRe.FindAllStringSubmatch(string(migrationContent), -1)
	require.NotEmpty(t, matches, "migration should contain ADD COLUMN statements")

	addedColumns := make([]string, 0, len(matches))
	for _, m := range matches {
		addedColumns = append(addedColumns, m[1])
	}

	// Read the store source to get INSERT and SELECT column lists.
	storeSource, err := os.ReadFile("../../audit/postgres/store.go")
	require.NoError(t, err)
	storeStr := string(storeSource)

	insertSource, err := os.ReadFile("../../audit/postgres/insert.go")
	require.NoError(t, err)

	// Extract INSERT column list from insertedColumns variable (used by buildInsert).
	insertRe := regexp.MustCompile(`insertedColumns\s*=\s*\[\]string\{([^}]+)\}`)
	insertMatch := insertRe.FindStringSubmatch(string(insertSource))
	require.Len(t, insertMatch, 2, "insert.go should contain insertedColumns = []string{...}")
	insertCols := insertMatch[1]

	// Extract SELECT column list from auditColumns variable (used by squirrel builder).
	selectRe := regexp.MustCompile(`auditColumns\s*=\s*\[\]string\{([^}]+)\}`)
	selectMatch := selectRe.FindStringSubmatch(storeStr)
	require.Len(t, selectMatch, 2, "store.go should contain auditColumns = []string{...}")
	selectCols := selectMatch[1]

	// store.go references many SQL columns through package-scoped
	// constants (e.g. `colSessionID = "session_id"`) to satisfy the
	// goconst linter. Resolve those constant references back to their
	// string values so this test still validates the actual column
	// list, not just the literal source text.
	insertCols = resolveColumnConstants(storeStr, insertCols)
	selectCols = resolveColumnConstants(storeStr, selectCols)

	// Verify each column added by migration 004 appears in both INSERT and SELECT.
	for _, col := range addedColumns {
		col = strings.TrimSpace(col)
		assert.Contains(t, insertCols, col,
			"column %q added by migration 004 must appear in store INSERT column list", col)
		// created_date is INSERT-only (derived from timestamp), not in SELECT.
		// All migration-added columns should be in SELECT.
		assert.Contains(t, selectCols, col,
			"column %q added by migration 004 must appear in store SELECT column list", col)
	}
}

// resolveColumnConstants substitutes Go constant references back to
// their string-literal values so substring assertions over a column
// list survive the goconst-driven extraction of repeated literals
// into named constants. Matches `name = "value"` declarations in the
// surrounding source.
func resolveColumnConstants(source, columnList string) string {
	constRe := regexp.MustCompile(`(?m)^\s*(col[A-Z]\w*)\s*=\s*"([^"]+)"`)
	for _, m := range constRe.FindAllStringSubmatch(source, -1) {
		columnList = strings.ReplaceAll(columnList, m[1], `"`+m[2]+`"`)
	}
	return columnList
}

// skippedVersions are the numbers no migration has, up to the highest. A
// database that is past one of them never applies a file added there later, so
// a new migration takes the next number after the highest instead.
var skippedVersions = []uint{348, 349, 354, 357, 358, 359, 364, 365, 366, 367, 368, 369, 378, 379, 394, 409, 442, 444}

// The real-Postgres gate's end state is the highest embedded migration, and
// every number up to it is a migration or a known gap.
func TestFinalEmbeddedVersionIsTheHighestMigration(t *testing.T) {
	assert.Equal(t, uint(migrateTestFileCount/2+len(skippedVersions)), finalEmbeddedVersion(t))
	for v := uint(1); v <= finalEmbeddedVersion(t); v++ {
		for _, way := range []string{"up", "down"} {
			found, err := fs.Glob(migrations, fmt.Sprintf("migrations/%06d_*.%s.sql", v, way))
			require.NoError(t, err)
			want := 1
			if slices.Contains(skippedVersions, v) {
				want = 0
			}
			assert.Len(t, found, want, "migration %d, %s", v, way)
		}
	}
}
