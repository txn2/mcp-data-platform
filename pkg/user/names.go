package user

import (
	"context"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// MaxNames is the most addresses one Names call resolves.
const MaxNames = 100

// Names returns the full name of each person who has one, by the address that
// was asked for: their own, or another they sign in with. An address nobody
// here has, or whose person has no name, is not in the answer, except one the
// platform made for a person whose own is not confirmed, which nobody may read.
func (s *PostgresStore) Names(ctx context.Context, emails []string) (map[string]string, error) {
	emails = emails[:min(len(emails), MaxNames)]
	asked := make([]string, 0, len(emails))
	for _, e := range emails {
		asked = append(asked, strings.ToLower(strings.TrimSpace(e)))
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT q.address, trim(concat_ws(' ', NULLIF(u.first_name, ''), NULLIF(u.last_name, '')))
		  FROM unnest($1::text[]) AS q(address)
		  LEFT JOIN user_aliases a ON a.alias = q.address
		  JOIN users u ON u.email = COALESCE(a.email, q.address)`, pq.Array(asked))
	if err != nil {
		return nil, fmt.Errorf("reading names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for _, address := range asked {
		if Unconfirmed(address) {
			out[address] = Shown("", address)
		}
	}
	for rows.Next() {
		var address, name string
		if err := rows.Scan(&address, &name); err != nil {
			return nil, fmt.Errorf("reading names: %w", err)
		}
		if name != "" {
			out[address] = Shown(name, address)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading names: %w", err)
	}
	return out, nil
}
