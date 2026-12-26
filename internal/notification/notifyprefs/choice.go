package notifyprefs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Choice is a person's email choices as the page behind an email's
// unsubscribe link reads and changes them (#3533).
type Choice struct {
	// Modes has a value for every category.
	Modes map[string]string
	// Before is what the page last changed each category from, without the
	// categories it never changed.
	Before map[string]string
}

// Choice returns the choices of an address.
func (s *PostgresStore) Choice(ctx context.Context, email string) (Choice, error) {
	return readChoice(s.db.QueryRowContext(ctx,
		`SELECT category_modes, modes_before FROM user_notification_prefs WHERE email = $1`, email), email)
}

// Choose changes the choices of an address by change, which gets them as they
// are now. Two changes at once follow each other, so the second one does not
// take the first one's result for what was chosen before.
func (s *PostgresStore) Choose(ctx context.Context, email string, change func(*Choice)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return notChanged(err)
	}
	defer func() { _ = tx.Rollback() }()
	none, err := json.Marshal(notification.DefaultPrefs(email).Categories)
	if err != nil {
		return fmt.Errorf("encoding email choices: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_notification_prefs (email, category_modes) VALUES ($1, $2) ON CONFLICT (email) DO NOTHING`, email, none); err != nil {
		return notChanged(err)
	}
	c, err := readChoice(tx.QueryRowContext(ctx,
		`SELECT category_modes, modes_before FROM user_notification_prefs WHERE email = $1 FOR UPDATE`, email), email)
	if err != nil {
		return err
	}
	change(&c)
	modes, err := json.Marshal(c.Modes)
	if err != nil {
		return fmt.Errorf("encoding email choices: %w", err)
	}
	before, err := json.Marshal(c.Before)
	if err != nil {
		return fmt.Errorf("encoding email choices: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE user_notification_prefs SET category_modes = $2, modes_before = $3, updated_at = NOW() WHERE email = $1`,
		email, modes, before); err != nil {
		return notChanged(err)
	}
	if err := tx.Commit(); err != nil {
		return notChanged(err)
	}
	return nil
}

func notChanged(err error) error { return fmt.Errorf("changing email choices: %w", err) }

// readChoice reads one row; an address without one has the defaults.
func readChoice(row *sql.Row, email string) (Choice, error) {
	c := Choice{Before: map[string]string{}}
	p := notification.DefaultPrefs(email)
	var modes, before []byte
	switch err := row.Scan(&modes, &before); {
	case errors.Is(err, sql.ErrNoRows):
		c.Modes = p.Categories
		return c, nil
	case err != nil:
		return Choice{}, fmt.Errorf("reading email choices: %w", err)
	}
	if err := json.Unmarshal(modes, &p.Categories); err != nil {
		return Choice{}, fmt.Errorf("decoding email choices: %w", err)
	}
	c.Modes = p.Normalized().Categories
	if len(before) > 0 {
		if err := json.Unmarshal(before, &c.Before); err != nil {
			return Choice{}, fmt.Errorf("decoding earlier email choices: %w", err)
		}
	}
	if c.Before == nil {
		c.Before = map[string]string{}
	}
	return c, nil
}
