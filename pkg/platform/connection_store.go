package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// ErrConnectionNotFound is returned when a connection instance does not exist.
var ErrConnectionNotFound = errors.New("connection instance not found")

// ConnectionInstance represents a database-managed toolkit backend connection.
type ConnectionInstance struct {
	Kind        string         `json:"kind" example:"trino"`
	Name        string         `json:"name" example:"acme-warehouse"`
	Config      map[string]any `json:"config"`
	Description string         `json:"description" example:"Production data warehouse"`
	CreatedBy   string         `json:"created_by" example:"admin@example.com"`
	UpdatedAt   time.Time      `json:"updated_at" example:"2026-01-15T14:30:00Z"`
}

// ConnectionStore manages connection instance persistence.
//
// Implementations must declare via Persistent() whether they back saves
// with durable storage. Code that auto-activates features based on the
// presence of a connection store (e.g. mergeDBConnectionsIntoConfig)
// uses this signal instead of a type assertion against a specific stub
// — so adding a new transient/test implementation in the future does
// not silently flip auto-enable behavior on for code paths that assume
// persistence.
type ConnectionStore interface {
	List(ctx context.Context) ([]ConnectionInstance, error)
	Get(ctx context.Context, kind, name string) (*ConnectionInstance, error)
	Set(ctx context.Context, inst ConnectionInstance) error
	Delete(ctx context.Context, kind, name string) error

	// Persistent reports whether the store survives process restarts.
	// True for database-backed implementations, false for noop / in-memory
	// stubs. The platform uses this to decide whether to auto-activate
	// features whose state would be lost without persistence (e.g. the
	// mcp gateway toolkit, where authcode-grant connections rely on the
	// token store keeping refresh tokens across restarts).
	Persistent() bool
}

// PostgresConnectionStore implements ConnectionStore backed by PostgreSQL.
// Sensitive config fields (password, token, secret_access_key, etc.) are
// encrypted at rest using AES-256-GCM when an encryption key is configured.
type PostgresConnectionStore struct {
	db        *sql.DB
	encryptor *fieldcrypt.FieldEncryptor
}

// NewPostgresConnectionStore creates a new PostgreSQL-backed connection store.
// The encryptor may be nil (encryption disabled — values stored in plain text).
func NewPostgresConnectionStore(db *sql.DB, encryptor *fieldcrypt.FieldEncryptor) *PostgresConnectionStore {
	return &PostgresConnectionStore{db: db, encryptor: encryptor}
}

// List returns all connection instances ordered by kind and name.
func (s *PostgresConnectionStore) List(ctx context.Context) ([]ConnectionInstance, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT kind, name, config, description, created_by, updated_at
		 FROM connection_instances ORDER BY kind, name`)
	if err != nil {
		return nil, fmt.Errorf("querying connection instances: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var instances []ConnectionInstance
	for rows.Next() {
		var inst ConnectionInstance
		var configBytes []byte
		if err := rows.Scan(&inst.Kind, &inst.Name, &configBytes,
			&inst.Description, &inst.CreatedBy, &inst.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning connection instance: %w", err)
		}
		if err := json.Unmarshal(configBytes, &inst.Config); err != nil {
			return nil, fmt.Errorf("unmarshaling connection config: %w", err)
		}
		if inst.Config, err = s.encryptor.DecryptSensitiveFields(inst.Config); err != nil {
			return nil, fmt.Errorf("decrypting connection %s/%s config: %w", inst.Kind, inst.Name, err)
		}
		instances = append(instances, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating connection instances: %w", err)
	}
	return instances, nil
}

// Get returns a single connection instance by kind and name.
func (s *PostgresConnectionStore) Get(ctx context.Context, kind, name string) (*ConnectionInstance, error) {
	var inst ConnectionInstance
	var configBytes []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT kind, name, config, description, created_by, updated_at
		 FROM connection_instances WHERE kind = $1 AND name = $2`,
		kind, name,
	).Scan(&inst.Kind, &inst.Name, &configBytes,
		&inst.Description, &inst.CreatedBy, &inst.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrConnectionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying connection instance: %w", err)
	}
	if err := json.Unmarshal(configBytes, &inst.Config); err != nil {
		return nil, fmt.Errorf("unmarshaling connection config: %w", err)
	}
	if inst.Config, err = s.encryptor.DecryptSensitiveFields(inst.Config); err != nil {
		return nil, fmt.Errorf("decrypting connection config: %w", err)
	}
	return &inst, nil
}

// Set creates or updates a connection instance and records it in the Change
// Log by the names of the fields it changed (#3563).
// Sensitive config fields are encrypted before storage.
func (s *PostgresConnectionStore) Set(ctx context.Context, inst ConnectionInstance) error {
	configToStore, err := s.encryptor.EncryptSensitiveFields(inst.Config)
	if err != nil {
		return fmt.Errorf("encrypting sensitive fields: %w", err)
	}
	configBytes, err := json.Marshal(configToStore)
	if err != nil {
		return fmt.Errorf("marshaling connection config: %w", err)
	}

	// One that is not there, or whose secrets no longer open, is all new.
	was := map[string]any{}
	if stored, err := s.Get(ctx, inst.Kind, inst.Name); err == nil {
		was = configlog.WithDescription(stored.Config, stored.Description)
	}
	changed := configlog.ConnectionFields(inst.Kind, was, configlog.WithDescription(inst.Config, inst.Description))
	if err := configlog.SaveConnection(ctx, s.db, configlog.Connection{
		Kind: inst.Kind, Name: inst.Name, Config: configBytes, Description: inst.Description, By: inst.CreatedBy, At: inst.UpdatedAt,
	}, changed); err != nil {
		return fmt.Errorf("upserting connection instance: %w", err)
	}
	return nil
}

// Persistent reports that PostgreSQL-backed storage survives restarts.
func (*PostgresConnectionStore) Persistent() bool { return true }

// Delete removes a connection instance by kind and name.
func (s *PostgresConnectionStore) Delete(ctx context.Context, kind, name string) error {
	result, err := configlog.DeleteConnection(ctx, s.db, kind, name)
	if err != nil {
		return fmt.Errorf("deleting connection instance: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking delete result: %w", err)
	}
	if affected == 0 {
		return ErrConnectionNotFound
	}
	return nil
}

// NoopConnectionStore is a no-op implementation for when no database is available.
type NoopConnectionStore struct{}

// List returns an empty slice.
func (*NoopConnectionStore) List(_ context.Context) ([]ConnectionInstance, error) {
	return nil, nil
}

// Get always returns ErrConnectionNotFound.
func (*NoopConnectionStore) Get(_ context.Context, _, _ string) (*ConnectionInstance, error) {
	return nil, ErrConnectionNotFound
}

// Set is a no-op.
func (*NoopConnectionStore) Set(_ context.Context, _ ConnectionInstance) error {
	return nil
}

// Delete always returns ErrConnectionNotFound.
func (*NoopConnectionStore) Delete(_ context.Context, _, _ string) error {
	return ErrConnectionNotFound
}

// Persistent reports that the noop store has no durable backing.
func (*NoopConnectionStore) Persistent() bool { return false }
