package connhealth

import (
	"context"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// EndingSignIns is the sign-ins that end soon and that nobody was told of yet
// (#3462). Each end is returned once, to one replica. It also keeps since when
// each end has been the same, which is how an end that moves with every
// renewal is told from a real one.
func (s Store) EndingSignIns(ctx context.Context, conns []SignsIn, now time.Time) (map[ID]SignIn, error) {
	out := map[ID]SignIn{}
	if s.DB == nil || len(conns) == 0 {
		return out, nil
	}
	if err := s.keepEnds(ctx, conns, now); err != nil {
		return nil, err
	}
	all, err := s.SignIns(ctx, conns, now)
	if err != nil {
		return nil, err
	}
	var kinds, names []string
	for id, in := range all {
		if in.EndsSoon {
			kinds, names = append(kinds, id.Kind), append(names, id.Name)
		}
	}
	if len(kinds) == 0 {
		return out, nil
	}
	told, err := s.claim(ctx, kinds, names)
	if err != nil {
		return nil, err
	}
	for _, id := range told {
		out[id] = all[id]
	}
	return out, nil
}

// claim marks the sign-ins as told, and returns the ones no replica had.
func (s Store) claim(ctx context.Context, kinds, names []string) (claimed []ID, err error) {
	rows, err := s.DB.QueryContext(ctx, `UPDATE connection_states AS c SET sign_in_told = TRUE
		FROM unnest($1::text[], $2::text[]) AS n(kind, name)
		WHERE c.kind = n.kind AND c.name = n.name AND NOT c.sign_in_told RETURNING c.kind, c.name`, pq.Array(kinds), pq.Array(names))
	if err != nil {
		return nil, fmt.Errorf("claiming the sign-ins that end soon: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id ID
		if err := rows.Scan(&id.Kind, &id.Name); err != nil {
			return nil, fmt.Errorf("claiming the sign-ins that end soon: %w", err)
		}
		claimed = append(claimed, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("claiming the sign-ins that end soon: %w", err)
	}
	return claimed, nil
}

// keepEnds writes the end the service gave each sign-in, and forgets that
// people were told when it is another one or somebody signed in again.
func (s Store) keepEnds(ctx context.Context, conns []SignsIn, now time.Time) error {
	kinds, names := make([]string, len(conns)), make([]string, len(conns))
	for i, c := range conns {
		kinds[i], names[i] = c.Kind, c.Name
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO connection_states AS c (kind, name, sign_in_ends, sign_in_ends_since)
		SELECT t.connection_kind, t.connection_name, COALESCE(t.refresh_expires_at, t.authenticated_at), $3
		  FROM connection_oauth_tokens t JOIN unnest($1::text[], $2::text[]) AS n(kind, name) ON n.kind = t.connection_kind AND n.name = t.connection_name
		 WHERE COALESCE(t.refresh_expires_at, t.authenticated_at) IS NOT NULL
		ON CONFLICT (kind, name) DO UPDATE SET sign_in_ends = EXCLUDED.sign_in_ends, sign_in_ends_since = EXCLUDED.sign_in_ends_since, sign_in_told = FALSE
		 WHERE c.sign_in_ends IS DISTINCT FROM EXCLUDED.sign_in_ends`, pq.Array(kinds), pq.Array(names), now)
	if err != nil {
		return fmt.Errorf("keeping when sign-ins end: %w", err)
	}
	return nil
}
