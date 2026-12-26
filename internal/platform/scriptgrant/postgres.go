package scriptgrant

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
)

// maxGrantedScripts caps a caller's catalog. It is far past any real set of
// scripts one application is given, and it keeps the id list bound into the
// listing query bounded.
const maxGrantedScripts = 1000

// Both caller queries match the grants naming any persona the caller holds (#2882), any of
// their roles, or the API key they signed in with: its id and not only its name,
// so a key that takes a deleted key's name has none of its access, and neither
// has a key of the configuration file that shares a stored key's name (#3421).
// A key of the file has no id, and neither has a grant to one. An empty persona
// or key name matches nothing, because a stored principal is never empty. The statements are written out whole so the SQL gate can prepare them.
const (
	allowsSQL = `SELECT EXISTS (SELECT 1 FROM script_grants WHERE script_id = $1 AND (
		(principal_kind = 'persona' AND principal = ANY(string_to_array($2, '+')))
		OR (principal_kind = 'role' AND principal = ANY($3))
		OR (principal_kind = 'api_key' AND (key_id = NULLIF($5, '')::uuid OR key_id IS NULL AND $5 = '' AND principal = $4))))`
	grantedSQL = `SELECT DISTINCT script_id::text FROM script_grants WHERE (
		(principal_kind = 'persona' AND principal = ANY(string_to_array($1, '+')))
		OR (principal_kind = 'role' AND principal = ANY($2))
		OR (principal_kind = 'api_key' AND (key_id = NULLIF($4, '')::uuid OR key_id IS NULL AND $4 = '' AND principal = $3))) LIMIT $5`
)

// PostgresStore keeps grants in script_grants.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgres builds the store.
func NewPostgres(db *sql.DB) *PostgresStore { return &PostgresStore{db: db} }

// List returns a script's grants, oldest first.
func (s *PostgresStore) List(ctx context.Context, scriptID string) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT script_id::text, principal_kind, principal, granted_by, created_at
		FROM script_grants WHERE script_id = $1 ORDER BY created_at, principal_kind, principal`, scriptID)
	if err != nil {
		return nil, fmt.Errorf("listing script grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Grant, 0)
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.ScriptID, &g.Kind, &g.Principal, &g.GrantedBy, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning a script grant: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading script grants: %w", err)
	}
	return out, nil
}

// Add records grants, all of them or none; granting what is already granted
// keeps the first.
func (s *PostgresStore) Add(ctx context.Context, grants ...Grant) error {
	ids, kinds, names, by := make([]string, len(grants)), make([]string, len(grants)), make([]string, len(grants)), make([]string, len(grants))
	for i, g := range grants {
		ids[i], kinds[i], names[i], by[i] = g.ScriptID, g.Kind, g.Principal, g.GrantedBy
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO script_grants (script_id, principal_kind, principal, granted_by)
		SELECT * FROM unnest($1::uuid[], $2::text[], $3::text[], $4::text[])
		ON CONFLICT (script_id, principal_kind, principal) DO NOTHING`,
		pq.Array(ids), pq.Array(kinds), pq.Array(names), pq.Array(by)); err != nil {
		return fmt.Errorf("adding script grants: %w", err)
	}
	return nil
}

// Remove withdraws a grant, reporting whether there was one.
func (s *PostgresStore) Remove(ctx context.Context, g Grant) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM script_grants
		WHERE script_id = $1 AND principal_kind = $2 AND principal = $3`, g.ScriptID, g.Kind, g.Principal)
	if err != nil {
		return false, fmt.Errorf("removing a script grant: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("removing a script grant: %w", err)
	}
	return n > 0, nil
}

// Allows reports whether any grant on the script names the caller.
func (s *PostgresStore) Allows(ctx context.Context, scriptID string, c Caller) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, allowsSQL, scriptID, c.Persona, pq.Array(c.Roles), c.apiKeyName(), c.KeyID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("checking script grants: %w", err)
	}
	return ok, nil
}

// GrantedScriptIDs lists the scripts granted to anything the caller is.
func (s *PostgresStore) GrantedScriptIDs(ctx context.Context, c Caller) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, grantedSQL, c.Persona, pq.Array(c.Roles), c.apiKeyName(), c.KeyID, maxGrantedScripts)
	if err != nil {
		return nil, fmt.Errorf("listing granted scripts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning a granted script: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading granted scripts: %w", err)
	}
	return ids, nil
}

// maxRoleScripts bounds the names RoleScriptNames returns.
const maxRoleScripts = 50

// roleScriptsSQL names the scripts granted to one role, by name.
const roleScriptsSQL = `SELECT s.name FROM script_grants g JOIN scripts s ON s.id = g.script_id
 WHERE g.principal_kind = 'role' AND g.principal = $1 ORDER BY s.name LIMIT $2`

// RoleScriptNames returns the names of the scripts granted to role, by name,
// at most 50: what Admin > Users says a role reaches before it is assigned to
// a person (#2902).
func (s *PostgresStore) RoleScriptNames(ctx context.Context, role string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, roleScriptsSQL, role, maxRoleScripts)
	if err != nil {
		return nil, fmt.Errorf("reading the scripts granted to a role: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("reading the scripts granted to a role: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the scripts granted to a role: %w", err)
	}
	return out, nil
}

// CountByRole counts the scripts granted to each role.
func (s *PostgresStore) CountByRole(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT principal, count(DISTINCT script_id) FROM script_grants WHERE principal_kind = 'role' GROUP BY principal`)
	if err != nil {
		return nil, fmt.Errorf("counting the scripts granted to roles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var role string
		var n int
		if err := rows.Scan(&role, &n); err != nil {
			return nil, fmt.Errorf("counting the scripts granted to roles: %w", err)
		}
		out[role] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the scripts granted to roles: %w", err)
	}
	return out, nil
}

// GoneAfter is how long no replica has had a key of the configuration file
// before what it was given ends: longer than a release takes to roll out, when
// replicas with the old file and the new one run together.
const GoneAfter = time.Hour

// givenKeysSQL names the API keys that were given access and are not stored:
// those without an id. An endpoint's callers name a key as api_key:<name>.
const givenKeysSQL = `(SELECT principal AS name FROM script_grants WHERE principal_kind = 'api_key' AND key_id IS NULL
	UNION SELECT substr(c, 9) FROM script_endpoints, unnest(callers) c WHERE c LIKE 'api\_key:%' AND NOT caller_key_ids ? substr(c, 9)) given`

// The statements of a pass over the keys of the configuration file: those this
// replica's file has are seen now, as is one that is met for the first time, and
// those not seen for GoneAfter are over.
const (
	haveKeysSQL = `INSERT INTO file_api_keys (name) SELECT DISTINCT n FROM unnest($1::text[]) n ORDER BY n
		ON CONFLICT (name) DO UPDATE SET seen_at = NOW()`
	meetKeysSQL = `INSERT INTO file_api_keys (name) SELECT name FROM ` + givenKeysSQL + ` ORDER BY name ON CONFLICT (name) DO NOTHING`
	endKeysSQL  = `WITH gone AS (DELETE FROM file_api_keys WHERE seen_at < NOW() - make_interval(secs => $1) RETURNING name)
		SELECT end_api_key_access(name) FROM ` + givenKeysSQL + ` JOIN gone USING (name)`
)

// KeyExists reports whether there is an API key of the name, stored or among
// fileKeys, those of the configuration file.
func (s *PostgresStore) KeyExists(ctx context.Context, name string, fileKeys []string) (bool, error) {
	if slices.Contains(fileKeys, name) {
		return true, nil
	}
	var there bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM api_keys WHERE name = $1)`, name).Scan(&there); err != nil {
		return false, fmt.Errorf("looking up an API key: %w", err)
	}
	return there, nil
}

// EndGoneKeys ends the access of API keys that no longer exist, and reports how
// many keys that were. A key deleted from the database ends its own access as
// it is deleted; this is for a key taken out of the configuration file, whose
// names now are fileKeys. Every replica calls it again and again, well within
// GoneAfter, and so says which keys its file has.
func (s *PostgresStore) EndGoneKeys(ctx context.Context, fileKeys []string) (int, error) {
	if _, err := s.db.ExecContext(ctx, haveKeysSQL, pq.Array(fileKeys)); err != nil {
		return 0, fmt.Errorf("noting the API keys of the configuration file: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, meetKeysSQL); err != nil {
		return 0, fmt.Errorf("noting the API keys that have access: %w", err)
	}
	res, err := s.db.ExecContext(ctx, endKeysSQL, GoneAfter.Seconds())
	if err != nil {
		return 0, fmt.Errorf("ending the access of API keys that no longer exist: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting the API keys that no longer exist: %w", err)
	}
	return int(n), nil
}
