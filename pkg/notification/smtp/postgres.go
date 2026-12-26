package smtp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/configlog"
)

// PostgresStore implements SettingsStore backed by the
// platform_settings table. Secrets inside a section value are encrypted with
// the injected StringEncryptor before they reach the database.
type PostgresStore struct {
	db  *sql.DB
	enc StringEncryptor
}

// NewPostgresStore creates a PostgreSQL-backed settings store. The
// encryptor may be nil-safe (encryption disabled) but must not be nil.
func NewPostgresStore(db *sql.DB, enc StringEncryptor) *PostgresStore {
	return &PostgresStore{db: db, enc: enc}
}

// Get returns the stored SMTP settings with the password decrypted.
func (s *PostgresStore) Get(ctx context.Context) (*Settings, error) {
	settings, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	password, err := s.enc.Decrypt(settings.Password)
	if err != nil {
		return nil, fmt.Errorf("decrypting smtp password: %w", err)
	}
	settings.Password = password
	return settings, nil
}

// read loads the raw SMTP row without decrypting the password.
func (s *PostgresStore) read(ctx context.Context) (*Settings, error) {
	var raw []byte
	var updatedBy string
	var updatedAt time.Time
	err := s.db.QueryRowContext(ctx,
		`SELECT value, updated_by, updated_at FROM platform_settings WHERE section = $1`,
		SettingsSection).Scan(&raw, &updatedBy, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying smtp settings: %w", err)
	}
	var settings Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("decoding smtp settings: %w", err)
	}
	settings.UpdatedBy = updatedBy
	settings.UpdatedAt = updatedAt
	return &settings, nil
}

// ErrPasswordNeeded refuses a save that names another mail server without its
// password: the stored one is only ever sent to the server it was saved for
// (#3504).
var ErrPasswordNeeded = errors.New("the server is another one, so its password has to be typed again")

// Set upserts the SMTP settings. An empty incoming password keeps the
// previously stored (still encrypted) one so the admin UI never round-trips
// the secret, as long as the server stays the same.
func (s *PostgresStore) Set(ctx context.Context, in Settings, author string) error {
	stored, err := s.encryptedPassword(ctx, in)
	if err != nil {
		return err
	}
	in.Password = stored
	// The audit columns are authoritative; keep stale copies out of the JSON.
	in.UpdatedBy = ""
	in.UpdatedAt = time.Time{}

	if err := configlog.SaveSection(ctx, s.db, SettingsSection, in, author); err != nil {
		return fmt.Errorf("storing smtp settings: %w", err)
	}
	return nil
}

// encryptedPassword resolves the password to store: the encrypted incoming
// value when one was provided, otherwise the existing stored ciphertext for the
// same server. Settings that name no server, or no sign-in, keep none.
func (s *PostgresStore) encryptedPassword(ctx context.Context, in Settings) (string, error) {
	if in.Password != "" {
		encrypted, err := s.enc.Encrypt(in.Password)
		if err != nil {
			return "", fmt.Errorf("encrypting smtp password: %w", err)
		}
		return encrypted, nil
	}
	existing, err := s.read(ctx)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	switch {
	case existing.Password == "" || strings.EqualFold(strings.TrimSpace(existing.Host), strings.TrimSpace(in.Host)):
		return existing.Password, nil
	case in.Host == "" || in.Username == "":
		return "", nil
	default:
		return "", ErrPasswordNeeded
	}
}

// Verify interface compliance.
var _ SettingsStore = (*PostgresStore)(nil)
