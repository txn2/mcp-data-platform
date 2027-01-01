package appstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// DefaultEnvironment is the one environment an application created with
// none named has: its releases go live as they did before environments
// (#2696).
const DefaultEnvironment = "prod"

const envColumns = `name, release, who_may_release, released_only, schema_name, updated_by, updated_at`

func scanEnvironment(r rowScanner) (application.Environment, error) {
	var e application.Environment
	err := r.Scan(&e.Name, &e.Release, &e.WhoMayRelease, &e.ReleasedOnly, &e.Schema, &e.UpdatedBy, &e.UpdatedAt)
	e.Version = application.RulesVersion(&e)
	return e, err
}

// environments is an application's environments in promotion order.
func (s *Store) environments(ctx context.Context, id string) ([]application.Environment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+envColumns+` FROM application_environments
		 WHERE application_id = $1 ORDER BY position`, id)
	if err != nil {
		return nil, fmt.Errorf("read environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []application.Environment{}
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, fmt.Errorf("read environment: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read environments: %w", err)
	}
	return out, nil
}

// listEnvironments fills each listed application's environments, in one
// statement.
func (s *Store) listEnvironments(ctx context.Context, apps []application.Application) error {
	if len(apps) == 0 {
		return nil
	}
	ids := make([]string, len(apps))
	at := make(map[string]int, len(apps))
	for i, a := range apps {
		ids[i], at[a.ID] = a.ID, i
		apps[i].Environments = []application.Environment{}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT application_id, `+envColumns+` FROM application_environments
		 WHERE application_id = ANY($1) ORDER BY application_id, position`, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("list environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var e application.Environment
		if err := rows.Scan(&id, &e.Name, &e.Release, &e.WhoMayRelease, &e.ReleasedOnly, &e.Schema, &e.UpdatedBy, &e.UpdatedAt); err != nil {
			return fmt.Errorf("list environment: %w", err)
		}
		e.Version = application.RulesVersion(&e)
		if i, ok := at[id]; ok {
			apps[i].Environments = append(apps[i].Environments, e)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list environments: %w", err)
	}
	return nil
}

// lockEnvironment locks the environment named name ("" for the last) and
// reads the release it runs.
func lockEnvironment(ctx context.Context, tx *sql.Tx, applicationID, name string) (env string, running int, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT name, release FROM application_environments
		 WHERE application_id = $1 AND ($2 = '' OR name = $2)
		 ORDER BY position DESC LIMIT 1 FOR UPDATE`, applicationID, name).Scan(&env, &running)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, appenv.ErrNoEnvironment
	}
	if err != nil {
		return "", 0, fmt.Errorf("lock environment: %w", err)
	}
	return env, running, nil
}

// runRelease makes m's environment run m.Number; in the last environment the
// release becomes current and its pins are held.
func runRelease(ctx context.Context, tx *sql.Tx, applicationID string, m application.Move) error {
	env, number, by := m.Environment, m.Number, m.By
	var last bool
	err := tx.QueryRowContext(ctx, `
		UPDATE application_environments e SET release = $3, updated_by = $4, updated_at = NOW()
		 WHERE e.application_id = $1 AND e.name = $2
		RETURNING e.position = (SELECT MAX(position) FROM application_environments WHERE application_id = $1)`,
		applicationID, env, number, by).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return appenv.ErrNoEnvironment
	}
	if err != nil {
		return fmt.Errorf("set environment release: %w", err)
	}
	if !last {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE applications SET current_release = $2, updated_at = NOW() WHERE id = $1`,
		applicationID, number); err != nil {
		return fmt.Errorf("make release current: %w", err)
	}
	return hold(ctx, tx, applicationID, number)
}

// SetEnvironmentRelease makes m's environment run m.Number, failing with
// ErrStale when it no longer runs m.Expect.
func (s *Store) SetEnvironmentRelease(ctx context.Context, applicationID string, m application.Move) error {
	name := m.Environment
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM applications WHERE id = $1 FOR UPDATE`, applicationID); err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		env, running, err := lockEnvironment(ctx, tx, applicationID, name)
		if err != nil {
			return err
		}
		if env != name {
			return appenv.ErrNoEnvironment
		}
		if running != m.Expect {
			return application.ErrStale
		}
		if err := runs(ctx, tx, applicationID, m); err != nil {
			return err
		}
		if m.Spend != nil {
			if err := m.Spend(ctx, tx); err != nil {
				return err
			}
		}
		if err := runRelease(ctx, tx, applicationID, m); err != nil {
			return err
		}
		// The environment keeps only the release it runs; the move is the
		// application's history (#3159).
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO application_moves (application_id, environment, action, from_release, to_release, actor, by_agent)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, applicationID, name, m.Action, m.Expect, m.Number, m.By, producedby.ByAgent(ctx)); err != nil {
			return fmt.Errorf("record environment move: %w", err)
		}
		return nil
	})
}

// LastRollback is the release the environment was moved back to, when a
// rollback was the last move recorded for it, else 0.
func (s *Store) LastRollback(ctx context.Context, applicationID, name string) (int, error) {
	var to int
	err := s.db.QueryRowContext(ctx, `
		SELECT CASE WHEN action = 'rollback' THEN to_release ELSE 0 END FROM application_moves
		 WHERE application_id = $1 AND environment = $2 ORDER BY created_at DESC, id DESC LIMIT 1`, applicationID, name).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read an environment's last move: %w", err)
	}
	return to, nil
}

// runs refuses a promotion of a release that its source does not run any more.
// The lock on the application, which every move takes, keeps the source as it
// is until this move is made.
func runs(ctx context.Context, tx *sql.Tx, applicationID string, m application.Move) error {
	if m.From == "" {
		return nil
	}
	env, running, err := lockEnvironment(ctx, tx, applicationID, m.From)
	if err != nil {
		return err
	}
	if env != m.From {
		return appenv.ErrNoEnvironment
	}
	if running == m.Number {
		return nil
	}
	now := application.Release{Number: running}
	err = tx.QueryRowContext(ctx, `SELECT created_by, created_at FROM application_releases WHERE application_id = $1 AND number = $2`, applicationID, running).
		Scan(&now.CreatedBy, &now.CreatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read who made a release: %w", err)
	}
	return application.Looked(m.From, m.Number, now)
}

// AddEnvironment inserts e after the environment named after, "" for first.
func (s *Store) AddEnvironment(ctx context.Context, applicationID string, e application.Environment, after string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		at, err := positionAfter(ctx, tx, applicationID, after)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE application_environments SET position = position + 1
			 WHERE application_id = $1 AND position >= $2`, applicationID, at); err != nil {
			return fmt.Errorf("make room for environment: %w", err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO application_environments (application_id, name, position, who_may_release, released_only, schema_name, updated_by)
			VALUES ($1, $2, $3, COALESCE(NULLIF($4, ''), 'anyone'), $5, $6, $7)`,
			applicationID, e.Name, at, e.WhoMayRelease, e.ReleasedOnly, e.Schema, e.UpdatedBy)
		if violated(err) == envKey {
			return fmt.Errorf("environment %q exists: %w", e.Name, application.ErrNameTaken)
		}
		if err != nil {
			return fmt.Errorf("add environment: %w", err)
		}
		if e.FirstPin != nil {
			if _, err := recordIn(ctx, tx, applicationID, *e.FirstPin); err != nil {
				return fmt.Errorf("nothing was added: pinning what %s runs: %w", e.FirstPin.Environment, err)
			}
		}
		if e.Held != nil {
			return putRunRole(ctx, tx, applicationID, *e.Held)
		}
		return nil
	})
}

// positionAfter locks the application and answers the position after the
// environment named after, 0 for "".
func positionAfter(ctx context.Context, tx *sql.Tx, applicationID, after string) (int, error) {
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM applications WHERE id = $1 FOR UPDATE`, applicationID); err != nil {
		return 0, fmt.Errorf("lock application: %w", err)
	}
	if after == "" {
		return 0, nil
	}
	var at int
	err := tx.QueryRowContext(ctx, `SELECT position + 1 FROM application_environments
		 WHERE application_id = $1 AND name = $2`, applicationID, after).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, appenv.ErrNoEnvironment
	}
	if err != nil {
		return 0, fmt.Errorf("read environment: %w", err)
	}
	return at, nil
}

const envKey = "application_environments_pkey"

// RemoveEnvironment removes an environment and its variables, closing the
// gap it leaves.
func (s *Store) RemoveEnvironment(ctx context.Context, applicationID, name string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var at int
		var schema string
		err := tx.QueryRowContext(ctx, `DELETE FROM application_environments
			 WHERE application_id = $1 AND name = $2 RETURNING position, schema_name`, applicationID, name).Scan(&at, &schema)
		if errors.Is(err, sql.ErrNoRows) {
			return appenv.ErrNoEnvironment
		}
		if err != nil {
			return fmt.Errorf("remove environment: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE application_environments SET position = position - 1
			 WHERE application_id = $1 AND position > $2`, applicationID, at); err != nil {
			return fmt.Errorf("close environment gap: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM application_variables
			 WHERE application_id = $1 AND environment = $2`, applicationID, name); err != nil {
			return fmt.Errorf("remove environment variables: %w", err)
		}
		// The webhook handlers of the application's scripts that run in it go
		// with it, and only those (#3255).
		if _, err := tx.ExecContext(ctx, `DELETE FROM script_webhook_handlers w
			 USING application_parts p
			 WHERE p.application_id = $1 AND p.kind = 'script' AND p.part_id = w.script_id::text
			   AND w.environment = $2`, applicationID, name); err != nil {
			return fmt.Errorf("remove environment webhook handlers: %w", err)
		}
		// The run role of a schema no environment runs in any longer goes with
		// it; the schema itself stays until an administrator drops it (#2709).
		if _, err := tx.ExecContext(ctx, `DELETE FROM application_run_roles r
			 WHERE r.application_id = $1 AND r.schema_name = $2
			   AND r.schema_name <> (SELECT a.schema_name FROM applications a WHERE a.id = $1)
			   AND NOT EXISTS (SELECT 1 FROM application_environments e
			                    WHERE e.application_id = $1 AND e.schema_name = r.schema_name)`, applicationID, schema); err != nil {
			return fmt.Errorf("remove environment run role: %w", err)
		}
		return nil
	})
}

// SetEnvironmentRules changes who may release into it and what it runs.
func (s *Store) SetEnvironmentRules(ctx context.Context, applicationID, name string, r application.EnvironmentRules, by string) error {
	return s.changeEnvironment(ctx, applicationID, name, by, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE application_environments
			   SET who_may_release = COALESCE($3, who_may_release), released_only = COALESCE($4, released_only), updated_by = $5, updated_at = NOW()
			 WHERE application_id = $1 AND name = $2`, applicationID, name, r.WhoMayRelease, r.ReleasedOnly, by)
		if err != nil {
			return fmt.Errorf("set environment rules: %w", err)
		}
		return changedEnvironment(res)
	})
}

// SetEnvironmentSchema makes the environment run in held's schema and
// stores held's run role, in one transaction (#3151).
func (s *Store) SetEnvironmentSchema(ctx context.Context, applicationID, name string, held application.HeldSchema, by string) error {
	return s.changeEnvironment(ctx, applicationID, name, by, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE application_environments
			   SET schema_name = $3, updated_by = $4, updated_at = NOW()
			 WHERE application_id = $1 AND name = $2`, applicationID, name, held.Schema, by)
		if err != nil {
			return fmt.Errorf("set environment schema: %w", err)
		}
		if err := changedEnvironment(res); err != nil {
			return err
		}
		return putRunRole(ctx, tx, applicationID, held)
	})
}

// changeEnvironment is one save of an environment's rules.
func (s *Store) changeEnvironment(ctx context.Context, applicationID, name, by string, write func(context.Context, *sql.Tx) error) error {
	return s.revise(ctx, revision{
		applicationID: applicationID, subject: subjectRules + name, by: by, current: rulesVersion(applicationID, name), write: write,
	})
}

func changedEnvironment(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return appenv.ErrNoEnvironment
	}
	return nil
}

// Variables is the application's variables, defaults first.
func (s *Store) Variables(ctx context.Context, applicationID string) ([]application.Variable, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT environment, name, value, updated_by, updated_at
		  FROM application_variables WHERE application_id = $1 ORDER BY name, environment`, applicationID)
	if err != nil {
		return nil, fmt.Errorf("read variables: %w", err)
	}
	return scanVariables(rows)
}

func scanVariables(rows *sql.Rows) ([]application.Variable, error) {
	defer func() { _ = rows.Close() }()
	out := []application.Variable{}
	for rows.Next() {
		var v application.Variable
		if err := rows.Scan(&v.Environment, &v.Name, &v.Value, &v.UpdatedBy, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read variable: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read variables: %w", err)
	}
	return out, nil
}

// SaveVariable gives a variable its values and takes it out of environments,
// all or nothing. Taking out one that is not set is not an error.
func (s *Store) SaveVariable(ctx context.Context, applicationID string, c application.VariableChange) error {
	return s.revise(ctx, revision{
		applicationID: applicationID, subject: subjectVariable + c.Name, by: c.By, current: variableVersion(applicationID, c.Name),
		write: func(ctx context.Context, tx *sql.Tx) error {
			for env, value := range c.Set {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO application_variables (application_id, environment, name, value, updated_by)
					VALUES ($1, $2, $3, $4, $5)
					ON CONFLICT (application_id, environment, name)
					DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()
					WHERE application_variables.value <> EXCLUDED.value`,
					applicationID, env, c.Name, value, c.By); err != nil {
					return fmt.Errorf("set variable: %w", err)
				}
			}
			if len(c.Remove) == 0 {
				return nil
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM application_variables
				 WHERE application_id = $1 AND name = $2 AND environment = ANY($3)`, applicationID, c.Name, pq.Array(c.Remove)); err != nil {
				return fmt.Errorf("delete variable: %w", err)
			}
			return nil
		},
	})
}

// ForScript resolves env ("" for the last, appenv.First for the first) for
// the application holding scriptID, in one statement: the environment, the
// version its release pins and its variables over the defaults. A script no application holds answers
// OK false; an environment the application lacks answers ErrNoEnvironment.
func (s *Store) ForScript(ctx context.Context, scriptID, env string) (*appenv.Script, error) {
	var name sql.NullString
	var version int
	var vars []byte
	var releasedOnly, last, single bool
	first := env == appenv.First
	if first {
		env = ""
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT e.name, COALESCE(e.released_only, false), COALESCE(pin.version, 0),
		       COALESCE(e.position = (SELECT MAX(position) FROM application_environments
		                               WHERE application_id = p.application_id), false),
		       (SELECT COUNT(*) FROM application_environments WHERE application_id = p.application_id) = 1,
		       COALESCE((SELECT json_object_agg(v.name, v.value) FROM (
		           SELECT DISTINCT ON (name) name, value FROM application_variables
		            WHERE application_id = p.application_id AND environment IN ('', e.name)
		            ORDER BY name, environment DESC) v), '{}'::json)
		  FROM application_parts p
		  LEFT JOIN LATERAL (
			SELECT name, release, position, released_only FROM application_environments
			 WHERE application_id = p.application_id AND ($2 = '' OR name = $2)
			 ORDER BY CASE WHEN $3 THEN -position ELSE position END DESC LIMIT 1) e ON TRUE
		  LEFT JOIN application_release_pins pin
		    ON pin.application_id = p.application_id AND pin.number = e.release
		   AND pin.kind = 'script' AND pin.part_id = p.part_id
		 WHERE p.kind = 'script' AND p.part_id = $1`, scriptID, env, first).Scan(&name, &releasedOnly, &version, &last, &single, &vars)
	if errors.Is(err, sql.ErrNoRows) {
		return &appenv.Script{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve script environment: %w", err)
	}
	if !name.Valid {
		return nil, appenv.ErrNoEnvironment
	}
	out := &appenv.Script{OK: true, Environment: name.String, Version: version, Variables: map[string]string{}, Last: last, Single: single, ReleasedOnly: releasedOnly}
	if err := json.Unmarshal(vars, &out.Variables); err != nil {
		return nil, fmt.Errorf("read environment variables: %w", err)
	}
	return out, nil
}

// EnvironmentsOf is every environment of the application holding scriptID,
// first to last, each with the version its release pins of the script, 0 for
// none (#3105). A script no application holds has none.
func (s *Store) EnvironmentsOf(ctx context.Context, scriptID string) ([]appenv.Script, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.name, COALESCE(e.released_only, false), COALESCE(pin.version, 0),
		       e.position = MAX(e.position) OVER (), COUNT(*) OVER () = 1
		  FROM application_parts p
		  JOIN application_environments e ON e.application_id = p.application_id
		  LEFT JOIN application_release_pins pin
		    ON pin.application_id = p.application_id AND pin.number = e.release
		   AND pin.kind = 'script' AND pin.part_id = p.part_id
		 WHERE p.kind = 'script' AND p.part_id = $1
		 ORDER BY e.position`, scriptID)
	if err != nil {
		return nil, fmt.Errorf("list script environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []appenv.Script{}
	for rows.Next() {
		e := appenv.Script{OK: true}
		if err := rows.Scan(&e.Environment, &e.ReleasedOnly, &e.Version, &e.Last, &e.Single); err != nil {
			return nil, fmt.Errorf("read script environment: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list script environments: %w", err)
	}
	return out, nil
}

// ForApplication resolves env ("" for the last, appenv.First for the first)
// of an application, with its variables over the defaults, for a draft of a
// script that is not yet its part (#3068).
func (s *Store) ForApplication(ctx context.Context, applicationID, env string) (*appenv.Script, error) {
	first := env == appenv.First
	if first {
		env = ""
	}
	out := &appenv.Script{OK: true, Variables: map[string]string{}}
	var vars []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT e.name,
		       COALESCE((SELECT json_object_agg(v.name, v.value) FROM (
		           SELECT DISTINCT ON (name) name, value FROM application_variables
		            WHERE application_id = e.application_id AND environment IN ('', e.name)
		            ORDER BY name, environment DESC) v), '{}'::json)
		  FROM application_environments e
		 WHERE e.application_id = $1 AND ($2 = '' OR e.name = $2)
		 ORDER BY CASE WHEN $3 THEN -e.position ELSE e.position END DESC LIMIT 1`, applicationID, env, first).Scan(&out.Environment, &vars)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, appenv.ErrNoEnvironment
	}
	if err != nil {
		return nil, fmt.Errorf("resolve application environment: %w", err)
	}
	if err := json.Unmarshal(vars, &out.Variables); err != nil {
		return nil, fmt.Errorf("read environment variables: %w", err)
	}
	return out, nil
}

// EnvironmentNames is the environments of the application holding scriptID,
// in promotion order; empty for a script no application holds.
func (s *Store) EnvironmentNames(ctx context.Context, scriptID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.name FROM application_parts p
		  JOIN application_environments e ON e.application_id = p.application_id
		 WHERE p.kind = 'script' AND p.part_id = $1 ORDER BY e.position`, scriptID)
	if err != nil {
		return nil, fmt.Errorf("list script environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("list script environment: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list script environments: %w", err)
	}
	return out, nil
}
