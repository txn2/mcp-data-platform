// Package oauthclient is the programs that sign people in to the platform
// through its OAuth server, as an administrator manages them (#2958): one is
// registered with the exact addresses a code may be sent to, given a secret
// that is shown once and kept only hashed, and revoked, which ends what it was
// given. A client the configuration names is listed and changed only there.
package oauthclient

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/oauth"
)

// Where a client came from.
const (
	SourcePortal        = "portal"
	SourceConfiguration = "configuration"
	// SourceRemoved is one an earlier configuration named and this one does
	// not: it still signs people in until it is revoked.
	SourceRemoved = "removed_configuration"
	// SourceSelf registered itself (oauth.dcr).
	SourceSelf = "registered_itself"
)

const (
	maxName      = 100
	maxURIs      = 10
	maxURILength = 2000
	idBytes      = 8
	secretBytes  = 32
	// idPrefix starts the ID of a client registered in the portal.
	idPrefix = "mcp_"
)

// Errors the API answers as a status.
var (
	ErrNotFound = errors.New("there is no such OAuth client, or it was revoked")
	ErrReadOnly = errors.New("this client is defined in the configuration file, so it is changed there")
	// ErrNotManaged refuses to change a client that was not registered in the
	// portal.
	ErrNotManaged = errors.New("only a client registered in the portal can be edited or given a new secret")
)

// InvalidError is a client that cannot be registered as given.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	return &InvalidError{msg: fmt.Sprintf(format, args...)}
}

// Client is a client as it is listed: never its secret, nor the hash of it.
type Client struct {
	ClientID     string     `json:"client_id" example:"mcp_7f3k2a9c"`
	Name         string     `json:"name" example:"Gemini"`
	RedirectURIs []string   `json:"redirect_uris"`
	Source       string     `json:"source" enums:"portal,configuration,removed_configuration,registered_itself"`
	AddedAt      time.Time  `json:"added_at"`
	AddedBy      string     `json:"added_by,omitempty"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokedBy    string     `json:"revoked_by,omitempty"`
	// Version goes with a change in If-Match.
	Version string `json:"version" example:"9f2c41d0e6b87a31"`
}

// Secret is a client with the secret it was just given, which is not kept.
type Secret struct {
	Client
	ClientSecret string `json:"client_secret"` // #nosec G117 -- answered once, to the administrator who asked for it
}

// Input is what an administrator says of a client.
type Input struct {
	Name         string   `json:"name" example:"Gemini" validate:"required"`
	RedirectURIs []string `json:"redirect_uris" example:"https://app.example.com/oauth/callback" validate:"required"`
}

// Store is the clients in the platform's database.
type Store struct {
	db         *sql.DB
	configured []string
	cost       int
}

// New is a store whose configuration names the clients in configured.
func New(db *sql.DB, configured []string) *Store {
	return &Store{db: db, configured: configured, cost: bcrypt.DefaultCost}
}

const columns = `client_id, name, redirect_uris, managed, dcr, created_at, registered_by, revoked_at, revoked_by`

const listSQL = `SELECT ` + columns + ` FROM oauth_clients
	WHERE active OR revoked_at IS NOT NULL
	ORDER BY revoked_at IS NOT NULL, lower(name), client_id`

// List is every client, the ones that were revoked last.
func (s *Store) List(ctx context.Context) ([]Client, error) {
	rows, err := s.db.QueryContext(ctx, listSQL)
	if err != nil {
		return nil, fmt.Errorf("listing OAuth clients: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Client{}
	for rows.Next() {
		c, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing OAuth clients: %w", err)
	}
	return out, nil
}

const insertSQL = `INSERT INTO oauth_clients (id, client_id, client_secret, name, redirect_uris, grant_types, require_pkce, active, managed, registered_by)
	VALUES ($1, $1, $2, $3, $4, '["authorization_code", "refresh_token"]', TRUE, TRUE, TRUE, $5)
	RETURNING ` + columns

// Register adds a client and answers with its secret.
func (s *Store) Register(ctx context.Context, in Input, by string) (*Secret, error) {
	uris, err := in.clean()
	if err != nil {
		return nil, err
	}
	secret, hash, err := s.drawSecret()
	if err != nil {
		return nil, err
	}
	id := make([]byte, idBytes)
	if _, err := rand.Read(id); err != nil {
		return nil, fmt.Errorf("drawing a client ID: %w", err)
	}
	c, err := s.scan(s.db.QueryRowContext(ctx, insertSQL, idPrefix+hex.EncodeToString(id), hash, in.Name, uris, by))
	if err != nil {
		return nil, err
	}
	return &Secret{Client: c, ClientSecret: secret}, nil
}

const updateSQL = `UPDATE oauth_clients SET name = $2, redirect_uris = $3 WHERE client_id = $1 AND active AND managed RETURNING ` + columns

// Update changes a client's name and redirect URIs, and answers with it as it
// was and as it is.
func (s *Store) Update(ctx context.Context, id string, in Input) (before, after *Client, err error) {
	uris, err := in.clean()
	if err != nil {
		return nil, nil, err
	}
	if slices.Contains(s.configured, id) {
		return nil, nil, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("changing an OAuth client: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	old, err := s.scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM oauth_clients WHERE client_id = $1 AND active FOR UPDATE`, id))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil, ErrNotFound
	case err != nil:
		return nil, nil, err
	case old.Source != SourcePortal:
		return nil, nil, ErrNotManaged
	}
	if err := basedon.Check(ctx, old.Version, "", time.Time{}); err != nil {
		return nil, nil, fmt.Errorf("changing an OAuth client: %w", err)
	}
	c, err := s.scan(tx.QueryRowContext(ctx, updateSQL, id, in.Name, uris))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("changing an OAuth client: %w", err)
	}
	return &old, &c, nil
}

const secretSQL = `UPDATE oauth_clients SET client_secret = $2 WHERE client_id = $1 AND active AND managed RETURNING ` + columns

// NewSecret gives a client another secret; the one it had stops working.
func (s *Store) NewSecret(ctx context.Context, id string) (*Secret, error) {
	secret, hash, err := s.drawSecret()
	if err != nil {
		return nil, err
	}
	c, err := s.change(ctx, id, secretSQL, hash)
	if err != nil {
		return nil, err
	}
	return &Secret{Client: *c, ClientSecret: secret}, nil
}

const revokeSQL = `UPDATE oauth_clients SET active = FALSE, revoked_at = NOW(), revoked_by = $2 WHERE client_id = $1 AND active RETURNING ` + columns

// Revoke ends a client: it signs no one in, its refresh tokens and codes are
// gone, and its access tokens are refused, since each is checked against its
// client.
func (s *Store) Revoke(ctx context.Context, id, by string) (*Client, error) {
	if slices.Contains(s.configured, id) {
		return nil, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("revoking an OAuth client: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	c, err := s.scan(tx.QueryRowContext(ctx, revokeSQL, id, by))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	for _, q := range []string{
		`DELETE FROM oauth_refresh_tokens WHERE client_id = $1`,
		`DELETE FROM oauth_authorization_codes WHERE client_id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return nil, fmt.Errorf("ending an OAuth client's tokens: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("revoking an OAuth client: %w", err)
	}
	return &c, nil
}

// change runs an update of one client registered in the portal.
func (s *Store) change(ctx context.Context, id, query string, args ...any) (*Client, error) {
	if slices.Contains(s.configured, id) {
		return nil, ErrReadOnly
	}
	c, err := s.scan(s.db.QueryRowContext(ctx, query, append([]any{id}, args...)...))
	if err == nil {
		return &c, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var active bool
	err = s.db.QueryRowContext(ctx, `SELECT active FROM oauth_clients WHERE client_id = $1`, id).Scan(&active)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading an OAuth client: %w", err)
	}
	if active {
		return nil, ErrNotManaged
	}
	return nil, ErrNotFound
}

// drawSecret draws a secret and the hash of it that is stored.
func (s *Store) drawSecret() (secret, hash string, err error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("drawing a client secret: %w", err)
	}
	secret = base64.RawURLEncoding.EncodeToString(raw)
	h, err := bcrypt.GenerateFromPassword([]byte(secret), s.cost)
	if err != nil {
		return "", "", fmt.Errorf("hashing a client secret: %w", err)
	}
	return secret, string(h), nil
}

// scan reads one client.
func (s *Store) scan(row interface{ Scan(dest ...any) error }) (Client, error) {
	var (
		c             Client
		uris          []byte
		managed, self bool
	)
	if err := row.Scan(&c.ClientID, &c.Name, &uris, &managed, &self, &c.AddedAt, &c.AddedBy, &c.RevokedAt, &c.RevokedBy); err != nil {
		return Client{}, fmt.Errorf("reading an OAuth client: %w", err)
	}
	if err := json.Unmarshal(uris, &c.RedirectURIs); err != nil {
		return Client{}, fmt.Errorf("reading an OAuth client's redirect URIs: %w", err)
	}
	if c.RedirectURIs == nil {
		c.RedirectURIs = []string{}
	}
	c.Version = c.version()
	switch {
	case slices.Contains(s.configured, c.ClientID):
		c.Source = SourceConfiguration
	case managed:
		c.Source = SourcePortal
	case self:
		c.Source = SourceSelf
	default:
		c.Source = SourceRemoved
	}
	return c, nil
}

// clean checks an input, trims its name, and answers its redirect URIs as they
// are stored: as written, since each is matched exactly.
func (in *Input) clean() ([]byte, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxName {
		return nil, invalid("name is required, of at most %d characters", maxName)
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > maxURIs {
		return nil, invalid("a client has 1 to %d redirect URIs", maxURIs)
	}
	for i, uri := range in.RedirectURIs {
		if len(uri) > maxURILength {
			return nil, invalid("a redirect URI is at most %d characters", maxURILength)
		}
		if err := oauth.CheckRedirectURI(uri); err != nil {
			return nil, invalid("redirect URI %q: %s", uri, err)
		}
		if slices.Contains(in.RedirectURIs[:i], uri) {
			return nil, invalid("redirect URI %q is given twice", uri)
		}
	}
	out, err := json.Marshal(in.RedirectURIs)
	if err != nil {
		return nil, fmt.Errorf("encoding redirect URIs: %w", err)
	}
	return out, nil
}
