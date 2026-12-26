package people

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Adding is who was added in one step, and who was there already, by the
// address that was given.
type Adding struct {
	Added []string
	// Was is the access they were added with, which DropAdded takes.
	Was   []Access
	Known map[string]Seen
}

// AddPeople adds several people who have not signed in yet, with the same
// personas. An address somebody here has already is left alone.
func (s *Service) AddPeople(ctx context.Context, all []NewPerson, personas []string, by string) (Adding, error) {
	names, err := s.checkPersonas(ctx, personas)
	if err != nil {
		return Adding{}, err
	}
	clean := make([]NewPerson, 0, len(all))
	for _, p := range all {
		address, ok := validAddress(p.Email)
		if !ok {
			return Adding{}, &RefusalError{Code: RefusedNotAnAddress, Message: fmt.Sprintf("This is not a valid email address: %s.", p.Email)}
		}
		clean = append(clean, NewPerson{
			Email: address, FirstName: user.SanitizeName(p.FirstName), LastName: user.SanitizeName(p.LastName), Personas: names, By: by,
		})
	}
	done, err := s.Store.AddPeople(ctx, clean)
	if err != nil {
		return Adding{}, err
	}
	return done, s.reload(ctx)
}

// DropAdded takes the adding of people back and answers who is gone: those who
// signed in or were changed since stay.
func (s *Service) DropAdded(ctx context.Context, was []Access) ([]string, error) {
	gone, err := s.Store.DropAdded(ctx, was)
	if err != nil {
		return nil, err
	}
	return gone, s.reload(ctx)
}

// AddPeople adds everyone or nobody.
func (s *Store) AddPeople(ctx context.Context, all []NewPerson) (Adding, error) {
	out := Adding{Added: []string{}, Known: map[string]Seen{}}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('user_aliases'))`); err != nil {
			return fmt.Errorf("adding people: %w", err)
		}
		for _, p := range all {
			seen, err := addPerson(ctx, tx, p)
			switch {
			case err != nil:
				return err
			case seen.Here():
				out.Known[p.Email] = seen
			default:
				out.Added = append(out.Added, p.Email)
			}
		}
		was, err := readAccess(ctx, tx, out.Added, "")
		out.Was = was
		return err
	})
	if err != nil {
		return Adding{}, err
	}
	return out, nil
}

// Here reports whether the address is somebody's here already.
func (s Seen) Here() bool { return s.Person || s.Alias || s.Primary }

func addPerson(ctx context.Context, tx *sql.Tx, p NewPerson) (Seen, error) {
	seen, err := scanSeen(tx.QueryRowContext(ctx, seenQuery, p.Email))
	if err != nil || seen.Here() {
		return seen, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (email, first_name, last_name, source, added_by) VALUES ($1, $2, $3, 'admin', $4)`,
		p.Email, p.FirstName, p.LastName, p.By); err != nil {
		return seen, fmt.Errorf("adding a person: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_personas (email, persona, assigned_by) SELECT $1, unnest($2::text[]), $3`,
		p.Email, pq.Array(p.Personas), p.By); err != nil {
		return seen, fmt.Errorf("adding a person: %w", err)
	}
	return seen, nil
}

// DropAdded deletes those of the people who were added, never signed in and are
// as they were added, with the personas and roles they were given.
func (s *Store) DropAdded(ctx context.Context, was []Access) ([]string, error) {
	gone := []string{}
	emails := make([]string, 0, len(was))
	for _, a := range was {
		emails = append(emails, a.Email)
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		now, err := readAccess(ctx, tx, emails, " FOR UPDATE")
		if err != nil {
			return err
		}
		return eachRow(ctx, tx, `DELETE FROM users u WHERE email = ANY($1) AND source = 'admin' AND NOT confirmed AND last_seen_at IS NULL
			AND updated_at = created_at AND NOT EXISTS (SELECT 1 FROM user_aliases a WHERE a.email = u.email) RETURNING email`, unchanged(now, was),
			func(rows *sql.Rows) error {
				var email string
				if err := rows.Scan(&email); err != nil {
					return fmt.Errorf("a row: %w", err)
				}
				gone = append(gone, email)
				return nil
			})
	})
	if err != nil {
		return nil, fmt.Errorf("taking back that people were added: %w", err)
	}
	return gone, nil
}

// unchanged are the addresses of those who have the access they had.
func unchanged(now, was []Access) []string {
	same := make([]string, 0, len(now))
	for _, a := range now {
		if slices.ContainsFunc(was, func(b Access) bool { return a.Email == b.Email && sameAccess(a, b) }) {
			same = append(same, a.Email)
		}
	}
	return same
}

// IsAddress reports whether raw is a whole email address.
func IsAddress(raw string) bool {
	_, ok := validAddress(raw)
	return ok
}
