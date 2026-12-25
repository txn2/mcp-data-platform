package oauthclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

const versionBytes = 8

// version tells what a change can replace apart: the name and the addresses.
func (c Client) version() string {
	sum := sha256.Sum256([]byte(c.Name + "\x00" + strings.Join(c.RedirectURIs, "\x00")))
	return hex.EncodeToString(sum[:versionBytes])
}

// Use is how much a client is used.
type Use struct {
	// People are the addresses of those who are signed in through it.
	People []string
	// LastUsedAt is when it last signed somebody in or renewed a sign-in.
	LastUsedAt *time.Time
}

// A refresh token is replaced each time it is used, so the newest one is the
// last use.
const usesSQL = `SELECT c.client_id, GREATEST(c.last_used_at, max(t.created_at)),
		COALESCE(array_agg(DISTINCT COALESCE(NULLIF(lower(t.user_claims->>'email'), ''), t.user_id)) FILTER (WHERE t.expires_at > NOW()), '{}')
	FROM oauth_clients c LEFT JOIN oauth_refresh_tokens t ON t.client_id = c.client_id
	GROUP BY c.client_id, c.last_used_at`

// Uses is how much each client is used, by its ID.
func (s *Store) Uses(ctx context.Context) (map[string]Use, error) {
	rows, err := s.db.QueryContext(ctx, usesSQL)
	if err != nil {
		return nil, fmt.Errorf("reading the use of OAuth clients: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Use{}
	for rows.Next() {
		var id string
		var u Use
		if err := rows.Scan(&id, &u.LastUsedAt, pq.Array(&u.People)); err != nil {
			return nil, fmt.Errorf("reading the use of OAuth clients: %w", err)
		}
		out[id] = u
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the use of OAuth clients: %w", err)
	}
	return out, nil
}
