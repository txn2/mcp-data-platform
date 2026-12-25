package appstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// The things of an application that are saved on their own, as
// application_changes names them.
const (
	subjectRecord            = "record"
	subjectSecretConnections = "secret_connections"
	subjectRules             = "environment/"
	subjectVariable          = "variable/"
)

// revision is one save of one of them.
type revision struct {
	applicationID, subject, by string
	// current reads the version it has now.
	current func(ctx context.Context, tx *sql.Tx) (string, error)
	write   func(ctx context.Context, tx *sql.Tx) error
}

// revise carries out a save holding the application, so that no other save
// comes between the version it is compared with and its own.
func (s *Store) revise(ctx context.Context, r revision) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM applications WHERE id = $1 FOR UPDATE`, r.applicationID); err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		if err := r.compare(ctx, tx); err != nil {
			return err
		}
		if err := r.write(ctx, tx); err != nil {
			return err
		}
		left, err := r.current(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO application_changes (application_id, subject, version, changed_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (application_id, subject)
			DO UPDATE SET version = EXCLUDED.version, changed_by = EXCLUDED.changed_by, changed_at = NOW()`,
			r.applicationID, r.subject, left, r.by); err != nil {
			return fmt.Errorf("record who changed it: %w", err)
		}
		return nil
	})
}

// compare refuses a save that began from an earlier version than the one
// there is, naming who left that one when it is known.
func (r *revision) compare(ctx context.Context, tx *sql.Tx) error {
	if _, sent := basedon.Version(ctx); !sent {
		return nil
	}
	now, err := r.current(ctx, tx)
	if err != nil {
		return err
	}
	var by string
	var at time.Time
	err = tx.QueryRowContext(ctx, `SELECT changed_by, changed_at FROM application_changes
		WHERE application_id = $1 AND subject = $2 AND version = $3`, r.applicationID, r.subject, now).Scan(&by, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read who changed it: %w", err)
	}
	if err := basedon.Check(ctx, now, by, at); err != nil {
		return fmt.Errorf("saving the application: %w", err)
	}
	return nil
}

// recordVersion is the version of the application's record in tx.
func recordVersion(id string) func(context.Context, *sql.Tx) (string, error) {
	return func(ctx context.Context, tx *sql.Tx) (string, error) {
		row, err := lockedApplication(ctx, tx, id)
		if err != nil {
			return "", err
		}
		return application.RecordVersion(row), nil
	}
}

// secretConnectionsVersion is the version of the application's secret
// connections in tx.
func secretConnectionsVersion(id string) func(context.Context, *sql.Tx) (string, error) {
	return func(ctx context.Context, tx *sql.Tx) (string, error) {
		row, err := lockedApplication(ctx, tx, id)
		if err != nil {
			return "", err
		}
		return application.SecretConnectionsVersion(row.SecretConnections), nil
	}
}

func lockedApplication(ctx context.Context, tx *sql.Tx, id string) (*application.Application, error) {
	row, err := scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM applications WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read application: %w", err)
	}
	return row.app, nil
}

// rulesVersion is the version of an environment's rules in tx.
func rulesVersion(id, name string) func(context.Context, *sql.Tx) (string, error) {
	return func(ctx context.Context, tx *sql.Tx) (string, error) {
		e, err := scanEnvironment(tx.QueryRowContext(ctx, `SELECT `+envColumns+` FROM application_environments
			WHERE application_id = $1 AND name = $2`, id, name))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("read environment: %w", err)
		}
		return application.RulesVersion(&e), nil
	}
}

// variableVersion is the version of a variable in tx.
func variableVersion(id, name string) func(context.Context, *sql.Tx) (string, error) {
	return func(ctx context.Context, tx *sql.Tx) (string, error) {
		rows, err := tx.QueryContext(ctx, `SELECT environment, name, value, updated_by, updated_at
			FROM application_variables WHERE application_id = $1 AND name = $2`, id, name)
		if err != nil {
			return "", fmt.Errorf("read variable: %w", err)
		}
		vars, err := scanVariables(rows)
		if err != nil {
			return "", err
		}
		return application.VariableVersion(vars, name), nil
	}
}
