// Package appstore is the PostgreSQL store of applications, their parts and
// their releases (#2411): the tables of migration 000228, and the
// released_version columns it adds to scripts and portal_assets, which only
// this store writes.
package appstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

var _ application.Store = (*Store)(nil)

// errReadParts wraps a failed read of an application's parts.
const errReadParts = "read application parts: %w"

// Constraint names PostgreSQL gives the unique indexes a write can violate.
const (
	nameConstraint   = "applications_name_key"
	schemaConstraint = "applications_schema"
	partConstraint   = "application_parts_pkey"
	releaseKey       = "application_releases_pkey"
	uniqueViolation  = "23505"
)

// Store is the PostgreSQL application store.
type Store struct {
	db *sql.DB
}

// New returns a store over db.
func New(db *sql.DB) *Store { return &Store{db: db} }

// NewID is a new application id.
func NewID() string { return "app_" + uuid.NewString() }

const columns = `id, name, description, owner_email, connection, schema_name, current_release,
	created_by, created_at, updated_at, schema_adopted_version, schema_added_by, schema_added_at, contract_version, secret_connections`

type rowScanner interface {
	Scan(dest ...any) error
}

// scanned is one application row and its schema part, which application
// rows carry rather than application_parts (#2539).
type scanned struct {
	app        *application.Application
	schemaPart *application.Part
}

func scan(r rowScanner) (scanned, error) {
	a := &application.Application{Parts: []application.Part{}}
	var addedBy string
	var addedAt sql.NullTime
	var conns pq.StringArray
	if err := r.Scan(&a.ID, &a.Name, &a.Description, &a.OwnerEmail, &a.Connection, &a.Schema,
		&a.CurrentRelease, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt, &a.SchemaAdoptedVersion, &addedBy, &addedAt, &a.ContractVersion, &conns); err != nil {
		return scanned{}, err
	}
	a.SecretConnections = append(make([]string, 0, len(conns)), conns...)
	a.Version = application.RecordVersion(a)
	out := scanned{app: a}
	if a.Schema != "" {
		p := application.Part{Kind: application.KindSchema, ID: application.SchemaPartID(a.Connection, a.Schema), AddedBy: addedBy}
		if addedAt.Valid {
			p.AddedAt = addedAt.Time
		}
		out.schemaPart = &p
	}
	return out, nil
}

// withSchema is the application's parts with its schema part, which lists
// last, as application.Kinds does.
func (s scanned) withSchema(parts []application.Part) []application.Part {
	if s.schemaPart != nil {
		parts = append(parts, *s.schemaPart)
	}
	return parts
}

// violated is the unique constraint err violates, empty for none.
func violated(err error) string {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == uniqueViolation {
		return pqErr.Constraint
	}
	return ""
}

// Create inserts the application, giving it an id when it has none.
func (s *Store) Create(ctx context.Context, a *application.Application) error {
	if a.ID == "" {
		a.ID = NewID()
	}
	if len(a.Environments) == 0 {
		a.Environments = []application.Environment{{Name: DefaultEnvironment}}
	}
	names := make([]string, 0, len(a.Environments))
	for _, e := range a.Environments {
		names = append(names, e.Name)
	}
	// The application and its environments are one statement, so neither
	// exists without the other (#2696).
	err := s.db.QueryRowContext(ctx, `
		WITH app AS (
			INSERT INTO applications (id, name, description, owner_email, connection, schema_name, created_by)
			SELECT $1, $2, $3, $4, $5, $6, $7
			 WHERE NOT EXISTS (SELECT 1 FROM sites WHERE name = $2)
			RETURNING created_at, updated_at
		), envs AS (
			INSERT INTO application_environments (application_id, name, position, updated_by)
			SELECT $1, e.name, e.ord - 1, $7
			  FROM unnest($8::text[]) WITH ORDINALITY AS e(name, ord)
			 WHERE EXISTS (SELECT 1 FROM app)
		)
		SELECT created_at, updated_at FROM app`,
		a.ID, a.Name, a.Description, a.OwnerEmail, a.Connection, a.Schema, a.CreatedBy,
		pq.Array(names),
	).Scan(&a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) { // a site holds the name: both answer on the pages domain
		return application.ErrNameTaken
	}
	switch violated(err) {
	case nameConstraint:
		return application.ErrNameTaken
	case schemaConstraint:
		return application.ErrSchemaHeld
	}
	if err != nil {
		return fmt.Errorf("create application: %w", err)
	}
	if a.Parts == nil {
		a.Parts = []application.Part{}
	}
	return nil
}

// NameHeld reports whether Create would refuse name because an application or
// a site has it, and which of them does.
func (s *Store) NameHeld(ctx context.Context, name string) (app, site bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM applications WHERE name = $1), EXISTS (SELECT 1 FROM sites WHERE name = $1)`,
		name).Scan(&app, &site)
	if err != nil {
		return false, false, fmt.Errorf("check the name: %w", err)
	}
	return app, site, nil
}

// Get reads an application by id, with its parts.
func (s *Store) Get(ctx context.Context, id string) (*application.Application, error) {
	return s.one(ctx, `SELECT `+columns+` FROM applications WHERE id = $1`, id)
}

// GetByName reads an application by name, with its parts.
func (s *Store) GetByName(ctx context.Context, name string) (*application.Application, error) {
	return s.one(ctx, `SELECT `+columns+` FROM applications WHERE name = $1`, name)
}

func (s *Store) one(ctx context.Context, query string, args ...any) (*application.Application, error) {
	row, err := scan(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read application: %w", err)
	}
	a := row.app
	parts, err := s.parts(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	a.Parts = row.withSchema(parts)
	if a.Environments, err = s.environments(ctx, a.ID); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Store) parts(ctx context.Context, id string) ([]application.Part, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT kind, part_id, added_by, added_at, release_mode FROM application_parts
		 WHERE application_id = $1 ORDER BY kind, added_at, part_id`, id)
	if err != nil {
		return nil, fmt.Errorf(errReadParts, err)
	}
	defer func() { _ = rows.Close() }()
	out := []application.Part{}
	for rows.Next() {
		var p application.Part
		if err := rows.Scan(&p.Kind, &p.ID, &p.AddedBy, &p.AddedAt, &p.ReleaseMode); err != nil {
			return nil, fmt.Errorf("read application part: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadParts, err)
	}
	return out, nil
}

// List reads every application by name, with its parts. It is not bounded: a
// part held by an application left out of it would read as free (#3043).
func (s *Store) List(ctx context.Context) ([]application.Application, error) {
	return s.read(ctx, `SELECT `+columns+` FROM applications ORDER BY name`)
}

// Owners is the address of the owner of each of the named applications, by its
// name.
func (s *Store) Owners(ctx context.Context, names []string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, owner_email FROM applications WHERE name = ANY($1)`, pq.Array(names))
	if err != nil {
		return nil, fmt.Errorf("list the owners of applications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var name, owner string
		if err := rows.Scan(&name, &owner); err != nil {
			return nil, fmt.Errorf("list the owners of applications: %w", err)
		}
		out[name] = owner
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list the owners of applications: %w", err)
	}
	return out, nil
}

// ScriptNames is the names of the automations that are parts of each
// application, by application id.
func (s *Store) ScriptNames(ctx context.Context) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ap.application_id, sc.name, COALESCE(sc.display_name, '') FROM application_parts ap
		  JOIN scripts sc ON sc.id::text = ap.part_id WHERE ap.kind = 'script'`)
	if err != nil {
		return nil, fmt.Errorf("list the automations of applications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var id, name, display string
		if err := rows.Scan(&id, &name, &display); err != nil {
			return nil, fmt.Errorf("list the automations of applications: %w", err)
		}
		out[id] = append(out[id], name, display)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list the automations of applications: %w", err)
	}
	return out, nil
}

// Page reads limit applications by name, from the offset-th on, with their
// parts, and how many there are in all. Names are unique, so the order is one
// order and consecutive pages neither repeat nor skip an application.
func (s *Store) Page(ctx context.Context, limit, offset int) (apps []application.Application, total int, err error) {
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM applications`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count applications: %w", err)
	}
	apps, err = s.read(ctx, `SELECT `+columns+` FROM applications ORDER BY name LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return apps, total, nil
}

// read is the applications query selects, with their parts and environments.
func (s *Store) read(ctx context.Context, query string, args ...any) ([]application.Application, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []application.Application{}
	var rowsRead []scanned
	for rows.Next() {
		row, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("list applications: %w", err)
		}
		rowsRead = append(rowsRead, row)
		out = append(out, *row.app)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}
	if err := s.listParts(ctx, out); err != nil {
		return nil, err
	}
	if err := s.listEnvironments(ctx, out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Parts = rowsRead[i].withSchema(out[i].Parts)
	}
	return out, nil
}

// listParts fills each listed application's parts, in one statement.
func (s *Store) listParts(ctx context.Context, apps []application.Application) error {
	if len(apps) == 0 {
		return nil
	}
	ids := make([]string, len(apps))
	at := make(map[string]int, len(apps))
	for i, a := range apps {
		ids[i], at[a.ID] = a.ID, i
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT application_id, kind, part_id, added_by, added_at, release_mode FROM application_parts
		 WHERE application_id = ANY($1) ORDER BY kind, added_at, part_id`, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("list application parts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var p application.Part
		if err := rows.Scan(&id, &p.Kind, &p.ID, &p.AddedBy, &p.AddedAt, &p.ReleaseMode); err != nil {
			return fmt.Errorf("list application part: %w", err)
		}
		if i, ok := at[id]; ok {
			apps[i].Parts = append(apps[i].Parts, p)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list application parts: %w", err)
	}
	return nil
}

// Update writes the description and owner.
func (s *Store) Update(ctx context.Context, a *application.Application) error {
	err := s.revise(ctx, revision{
		applicationID: a.ID, subject: subjectRecord, by: a.ChangedBy, current: recordVersion(a.ID),
		write: func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `
				UPDATE applications SET description = $2, owner_email = $3, updated_at = NOW() WHERE id = $1`,
				a.ID, a.Description, a.OwnerEmail)
			if err != nil {
				return fmt.Errorf("update application: %w", err)
			}
			return affected(res)
		},
	})
	if err != nil {
		return err
	}
	a.Version = application.RecordVersion(a)
	return nil
}

// SetContract writes the contract version alone: a release holds what it read
// of the application for as long as its migrations run, and must not put an
// owner or a description back that was changed meanwhile (#3584).
func (s *Store) SetContract(ctx context.Context, id string, version int, by string) error {
	return s.revise(ctx, revision{
		applicationID: id, subject: subjectRecord, by: by, current: recordVersion(id),
		write: func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `UPDATE applications SET contract_version = $2, updated_at = NOW() WHERE id = $1`, id, version)
			if err != nil {
				return fmt.Errorf("update application contract: %w", err)
			}
			return affected(res)
		},
	})
}

// SetSecretConnections records the connections an application's secrets
// may be sent through (#3116).
func (s *Store) SetSecretConnections(ctx context.Context, id string, conns []string, by string) error {
	return s.revise(ctx, revision{
		applicationID: id, subject: subjectSecretConnections, by: by, current: secretConnectionsVersion(id),
		write: func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `UPDATE applications SET secret_connections = $2, updated_at = NOW() WHERE id = $1`,
				id, pq.Array(append(make([]string, 0, len(conns)), conns...)))
			if err != nil {
				return fmt.Errorf("update application secret connections: %w", err)
			}
			return affected(res)
		},
	})
}

func affected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return application.ErrNotFound
	}
	return nil
}

// releaseParts clears the released version of the parts given, which leave
// their application: from then on a script runs, and an asset serves, its
// newest version again. A write to the script row moves its updated_at,
// which is how a replica's compiled endpoint learns of it.
const releaseScripts = `UPDATE scripts SET released_version = NULL, updated_at = NOW()
	WHERE id::text = ANY($1) AND released_version IS NOT NULL`

const releaseAssets = `UPDATE portal_assets SET released_version = NULL, updated_at = NOW()
	WHERE id = ANY($1) AND released_version IS NOT NULL`

func clearHeld(ctx context.Context, tx *sql.Tx, scripts, assets []string) error {
	if len(scripts) > 0 {
		if _, err := tx.ExecContext(ctx, releaseScripts, pq.Array(scripts)); err != nil {
			return fmt.Errorf("release scripts: %w", err)
		}
	}
	if len(assets) > 0 {
		if _, err := tx.ExecContext(ctx, releaseAssets, pq.Array(assets)); err != nil {
			return fmt.Errorf("release assets: %w", err)
		}
	}
	return nil
}

func (s *Store) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// partIDs reads the ids of the application's parts of each pinned kind.
func partIDs(ctx context.Context, tx *sql.Tx, id string) (scripts, assets []string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT kind, part_id FROM application_parts WHERE application_id = $1`, id)
	if err != nil {
		return nil, nil, fmt.Errorf(errReadParts, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, part string
		if err := rows.Scan(&kind, &part); err != nil {
			return nil, nil, fmt.Errorf("read application part: %w", err)
		}
		switch kind {
		case application.KindScript:
			scripts = append(scripts, part)
		case application.KindAsset:
			assets = append(assets, part)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf(errReadParts, err)
	}
	return scripts, assets, nil
}

// Delete removes the application, its parts and releases, and clears the
// released version its parts were held at.
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		scripts, assets, err := partIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := clearHeld(ctx, tx, scripts, assets); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM applications WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("delete application: %w", err)
		}
		return affected(res)
	})
}

// AddPart adds a part. A part another application holds is ErrPartTaken.
func (s *Store) AddPart(ctx context.Context, applicationID string, p application.Part) error {
	if p.Kind == application.KindSite && p.ReleaseMode == "" {
		p.ReleaseMode = application.ModeLinked // a new site part is linked (#2679)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO application_parts (application_id, kind, part_id, added_by, release_mode) VALUES ($1, $2, $3, $4, $5)`,
		applicationID, p.Kind, p.ID, p.AddedBy, p.ReleaseMode)
	if violated(err) == partConstraint {
		return application.ErrPartTaken
	}
	if err != nil {
		return fmt.Errorf("add application part: %w", err)
	}
	return nil
}

// SetPartMode changes a site environment part's release mode (#2679).
func (s *Store) SetPartMode(ctx context.Context, applicationID, id, mode string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE application_parts SET release_mode = $3 WHERE application_id = $1 AND kind = 'site' AND part_id = $2`,
		applicationID, id, mode)
	if err != nil {
		return fmt.Errorf("set application part mode: %w", err)
	}
	return affected(res)
}

// RemovePart removes a part and clears the released version it was held at.
func (s *Store) RemovePart(ctx context.Context, applicationID, kind, id string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			DELETE FROM application_parts WHERE application_id = $1 AND kind = $2 AND part_id = $3`,
			applicationID, kind, id)
		if err != nil {
			return fmt.Errorf("remove application part: %w", err)
		}
		if err := affected(res); err != nil {
			return application.ErrNoPart
		}
		switch kind {
		case application.KindScript:
			return clearHeld(ctx, tx, []string{id}, nil)
		case application.KindAsset:
			return clearHeld(ctx, tx, nil, []string{id})
		}
		return nil
	})
}

// Owning is the application a part belongs to.
func (s *Store) Owning(ctx context.Context, kind, id string) (*application.Application, error) {
	var appID string
	err := s.db.QueryRowContext(ctx, `SELECT application_id FROM application_parts WHERE kind = $1 AND part_id = $2`,
		kind, id).Scan(&appID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read owning application: %w", err)
	}
	return s.Get(ctx, appID)
}

const releaseColumns = `number, action, migration_version, restored, changes, note, created_by, created_at`

func scanRelease(r rowScanner) (*application.Release, error) {
	rel := &application.Release{Pins: []application.Pin{}}
	var changes []byte
	if err := r.Scan(&rel.Number, &rel.Action, &rel.MigrationVersion, &rel.Restored, &changes, &rel.Note,
		&rel.CreatedBy, &rel.CreatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(changes, &rel.Changes); err != nil {
		return nil, fmt.Errorf("read release changes: %w", err)
	}
	rel.Changes.Normalize()
	return rel, nil
}

// maxReleases bounds a listing of releases.
const maxReleases = 200

// Releases reads the application's releases, newest first, with their pins.
func (s *Store) Releases(ctx context.Context, applicationID string) ([]application.Release, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+releaseColumns+` FROM application_releases
		WHERE application_id = $1 ORDER BY number DESC LIMIT $2`, applicationID, maxReleases)
	if err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []application.Release{}
	for rows.Next() {
		rel, err := scanRelease(rows)
		if err != nil {
			return nil, fmt.Errorf("list releases: %w", err)
		}
		out = append(out, *rel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	pins, err := s.allPins(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if p := pins[out[i].Number]; p != nil {
			out[i].Pins = p
		}
	}
	return out, nil
}

func (s *Store) allPins(ctx context.Context, applicationID string) (map[int][]application.Pin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT number, kind, part_id, version FROM application_release_pins
		WHERE application_id = $1 ORDER BY number, kind, part_id`, applicationID)
	if err != nil {
		return nil, fmt.Errorf("read release pins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int][]application.Pin{}
	for rows.Next() {
		var n int
		var p application.Pin
		if err := rows.Scan(&n, &p.Kind, &p.PartID, &p.Version); err != nil {
			return nil, fmt.Errorf("read release pin: %w", err)
		}
		out[n] = append(out[n], p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read release pins: %w", err)
	}
	return out, nil
}

// Release reads one release with its pins.
func (s *Store) Release(ctx context.Context, applicationID string, number int) (*application.Release, error) {
	rel, err := scanRelease(s.db.QueryRowContext(ctx, `SELECT `+releaseColumns+` FROM application_releases
		WHERE application_id = $1 AND number = $2`, applicationID, number))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNoRelease
	}
	if err != nil {
		return nil, fmt.Errorf("read release: %w", err)
	}
	pins, err := s.allPins(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	if p := pins[number]; p != nil {
		rel.Pins = p
	}
	return rel, nil
}

// Record writes a release and its pins and makes r.Environment (the last
// when empty) run it, in one transaction; in the last environment the
// release becomes current and each pinned part is held at its version
// (#2696). The application row is locked and the environment's release
// compared with r.After first, so of two releases decided against one
// release the second fails with ErrStale and changes nothing.
func (s *Store) Record(ctx context.Context, applicationID string, r application.Recorded) (*application.Release, error) {
	var rel *application.Release
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		rel, err = recordIn(ctx, tx, applicationID, r)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rel, nil
}

// recordIn is Record inside tx: the release written and made to run in its
// environment.
func recordIn(ctx context.Context, tx *sql.Tx, applicationID string, r application.Recorded) (*application.Release, error) {
	rel := r.Release
	rel.Changes.Normalize()
	if rel.Pins == nil {
		rel.Pins = []application.Pin{}
	}
	if err := recordTx(ctx, tx, applicationID, r, &rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// recordTx numbers rel under the application's lock, refuses it when
// another release moved the environment first, and writes it.
func recordTx(ctx context.Context, tx *sql.Tx, applicationID string, r application.Recorded, rel *application.Release) error {
	{
		var next int
		err := tx.QueryRowContext(ctx, `
			SELECT COALESCE((SELECT MAX(number) FROM application_releases WHERE application_id = a.id), 0) + 1
			  FROM applications a WHERE a.id = $1 FOR UPDATE`, applicationID).Scan(&next)
		if errors.Is(err, sql.ErrNoRows) {
			return application.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		env, running, err := lockEnvironment(ctx, tx, applicationID, r.Environment)
		if err != nil {
			return err
		}
		if running != r.After {
			return application.ErrStale
		}
		rel.Number = next
		if err := insertRelease(ctx, tx, applicationID, rel); err != nil {
			return err
		}
		return runRelease(ctx, tx, applicationID, application.Move{Environment: env, Number: rel.Number, By: rel.CreatedBy})
	}
}

func insertRelease(ctx context.Context, tx *sql.Tx, applicationID string, rel *application.Release) error {
	changes, err := json.Marshal(rel.Changes)
	if err != nil {
		return fmt.Errorf("encode release changes: %w", err)
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO application_releases (application_id, number, action, migration_version, restored, changes, note, created_by, by_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING created_at`,
		applicationID, rel.Number, rel.Action, rel.MigrationVersion, rel.Restored, changes, rel.Note, rel.CreatedBy, producedby.ByAgent(ctx),
	).Scan(&rel.CreatedAt)
	if violated(err) == releaseKey {
		return application.ErrStale
	}
	if err != nil {
		return fmt.Errorf("record release: %w", err)
	}
	for _, p := range rel.Pins {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO application_release_pins (application_id, number, kind, part_id, version) VALUES ($1, $2, $3, $4, $5)`,
			applicationID, rel.Number, p.Kind, p.PartID, p.Version); err != nil {
			return fmt.Errorf("record release pin: %w", err)
		}
	}
	return nil
}

// hold sets each pinned part's released version, and clears it on the
// application's parts the release does not pin. Only a part that still
// belongs to the application is held.
func hold(ctx context.Context, tx *sql.Tx, applicationID string, number int) error {
	scripts, assets, err := partIDs(ctx, tx, applicationID)
	if err != nil {
		return err
	}
	if err := clearHeld(ctx, tx, scripts, assets); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE scripts s SET released_version = p.version, updated_at = NOW()
		  FROM application_release_pins p
		  JOIN application_parts ap ON ap.kind = p.kind AND ap.part_id = p.part_id AND ap.application_id = p.application_id
		 WHERE p.application_id = $1 AND p.number = $2 AND p.kind = 'script' AND s.id::text = p.part_id`,
		applicationID, number); err != nil {
		return fmt.Errorf("hold scripts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE portal_assets a SET released_version = p.version, updated_at = NOW()
		  FROM application_release_pins p
		  JOIN application_parts ap ON ap.kind = p.kind AND ap.part_id = p.part_id AND ap.application_id = p.application_id
		 WHERE p.application_id = $1 AND p.number = $2 AND p.kind = 'asset' AND a.id = p.part_id`,
		applicationID, number); err != nil {
		return fmt.Errorf("hold assets: %w", err)
	}
	return nil
}

// SetSchema makes the application hold a schema and stores its run role, in
// one transaction. An application already holding one is refused with
// ErrSchemaHeld, as is a schema another application holds.
func (s *Store) SetSchema(ctx context.Context, applicationID string, h application.HeldSchema) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE applications SET connection = $2, schema_name = $3, schema_adopted_version = $4,
			       schema_added_by = $5, schema_added_at = NOW(), updated_at = NOW()
			 WHERE id = $1 AND connection = ''`,
			applicationID, h.Connection, h.Schema, h.AdoptedVersion, h.AddedBy)
		if violated(err) == schemaConstraint {
			return application.ErrSchemaHeld
		}
		if err != nil {
			return fmt.Errorf("set application schema: %w", err)
		}
		if affected(res) != nil {
			return application.ErrSchemaHeld
		}
		return putRunRole(ctx, tx, applicationID, h)
	})
}

// SetRunRole stores the run role of the schema the application holds.
func (s *Store) SetRunRole(ctx context.Context, applicationID string, h application.HeldSchema) error {
	if h.Role == "" {
		return nil
	}
	return s.withTx(ctx, func(tx *sql.Tx) error { return putRunRole(ctx, tx, applicationID, h) })
}

func putRunRole(ctx context.Context, tx *sql.Tx, applicationID string, h application.HeldSchema) error {
	if h.Role == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO application_run_roles (application_id, connection, schema_name, role_name, password_sealed)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (application_id, schema_name) DO UPDATE SET connection = EXCLUDED.connection,
		       role_name = EXCLUDED.role_name, password_sealed = EXCLUDED.password_sealed, created_at = NOW()`,
		applicationID, h.Connection, h.Schema, h.Role, h.SealedPassword)
	if err != nil {
		return fmt.Errorf("store application run role: %w", err)
	}
	return nil
}

// ClearSchema takes the schema and its run role off the application.
func (s *Store) ClearSchema(ctx context.Context, applicationID string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM application_run_roles WHERE application_id = $1`, applicationID); err != nil {
			return fmt.Errorf("remove application run role: %w", err)
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE applications SET connection = '', schema_name = '', schema_adopted_version = 0,
			       schema_added_by = '', schema_added_at = NULL, updated_at = NOW()
			 WHERE id = $1 AND connection <> ''`, applicationID)
		if err != nil {
			return fmt.Errorf("clear application schema: %w", err)
		}
		if affected(res) != nil {
			return application.ErrNoPart
		}
		return nil
	})
}

// Holding is the application holding schema on connection: its own schema,
// or one of its environments' (#2709).
func (s *Store) Holding(ctx context.Context, connection, schema string) (*application.Application, error) {
	return s.one(ctx, `SELECT `+columns+` FROM applications WHERE connection = $1 AND (schema_name = $2
		OR EXISTS (SELECT 1 FROM application_environments e WHERE e.application_id = applications.id AND e.schema_name = $2))`,
		connection, schema)
}

// RunRoleOf is the run role of the application's own schema.
func (s *Store) RunRoleOf(ctx context.Context, applicationID string) (*application.RunRole, error) {
	return s.runRole(ctx, applicationID, `
		SELECT r.connection, r.schema_name, r.role_name, r.password_sealed
		  FROM application_run_roles r JOIN applications a ON a.id = r.application_id AND a.schema_name = r.schema_name
		 WHERE r.application_id = $1`, applicationID)
}

// runRoleInSQL reads the run role of the schema an environment runs in: its
// own, or the application's for one that names none. An environment the
// application lacks has none.
const runRoleInSQL = `
	WITH env AS (SELECT NULLIF(schema_name, '') AS s FROM application_environments
	              WHERE application_id = $1 AND ($2 = '' OR name = $2) ORDER BY position DESC LIMIT 1)
	SELECT r.connection, r.schema_name, r.role_name, r.password_sealed
	  FROM application_run_roles r JOIN applications a ON a.id = r.application_id
	 WHERE r.application_id = $1
	   AND r.schema_name = CASE WHEN EXISTS (SELECT 1 FROM env) THEN COALESCE((SELECT s FROM env), a.schema_name)
	                            WHEN $2 = '' THEN a.schema_name END`

// runRoleFirstSQL reads the run role of the schema the first environment
// runs in, where a draft runs (#2709).
const runRoleFirstSQL = `
	WITH env AS (SELECT NULLIF(schema_name, '') AS s FROM application_environments
	              WHERE application_id = $1 ORDER BY position LIMIT 1)
	SELECT r.connection, r.schema_name, r.role_name, r.password_sealed
	  FROM application_run_roles r JOIN applications a ON a.id = r.application_id
	 WHERE r.application_id = $1 AND r.schema_name = COALESCE((SELECT s FROM env), a.schema_name)`

// RunRoleIn is the run role of the schema environment env runs in (#2709);
// appenv.First is the first environment's.
func (s *Store) RunRoleIn(ctx context.Context, applicationID, env string) (*application.RunRole, error) {
	if env == appenv.First {
		return s.runRole(ctx, applicationID, runRoleFirstSQL, applicationID)
	}
	return s.runRole(ctx, applicationID, runRoleInSQL, applicationID, env)
}

func (s *Store) runRole(ctx context.Context, applicationID, query string, args ...any) (*application.RunRole, error) {
	r := &application.RunRole{ApplicationID: applicationID}
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&r.Connection, &r.Schema, &r.Role, &r.SealedPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNoRunRole
	}
	if err != nil {
		return nil, fmt.Errorf("read application run role: %w", err)
	}
	return r, nil
}

// SchemasOfScript is the schemas the application holding a script runs in
// (#2709): its own and its environments', none for a script no application
// holds or one holding no schema. The save gate reads it.
func SchemasOfScript(db *sql.DB) func(ctx context.Context, scriptID string) []string {
	if db == nil {
		return nil
	}
	s := New(db)
	return func(ctx context.Context, scriptID string) []string {
		a, err := s.Owning(ctx, application.KindScript, scriptID)
		if err != nil || a.Schema == "" {
			return nil
		}
		out := []string{a.Schema}
		for _, e := range a.Environments {
			if e.Schema != "" && !slices.Contains(out, e.Schema) {
				out = append(out, e.Schema)
			}
		}
		return out
	}
}

// DraftIn resolves the application a run_draft names for a script that is
// not yet one of its parts (#2709): its id and the connection its schema is
// on, for its owner and administrators. Nil for no database.
func DraftIn(db *sql.DB) func(ctx context.Context, ref, email string, admin bool) (id, connection string, err error) {
	if db == nil {
		return nil
	}
	s := New(db)
	return func(ctx context.Context, ref, email string, admin bool) (string, string, error) {
		a, err := s.named(ctx, ref)
		if errors.Is(err, application.ErrNotFound) {
			return "", "", fmt.Errorf("there is no application %q to draft in", ref)
		}
		if err != nil {
			return "", "", fmt.Errorf("reading application %q: %w", ref, err)
		}
		if !a.MayEdit(application.Actor{Email: email, Admin: admin}) {
			return "", "", fmt.Errorf("drafting in application %q is for its owner and administrators", a.Name)
		}
		return a.ID, a.Connection, nil
	}
}

// named is the application ref names, by its name or its id.
func (s *Store) named(ctx context.Context, ref string) (*application.Application, error) {
	if strings.HasPrefix(ref, "app_") {
		return s.Get(ctx, ref)
	}
	return s.GetByName(ctx, ref)
}

// scriptsOf is the scripts an application holds, by name. A part outlives the
// script it names, so one deleted since is left out.
const scriptsOf = `SELECT s.id::text FROM application_parts p JOIN scripts s ON s.id::text = p.part_id
	WHERE p.application_id = $1 AND p.kind = $2 ORDER BY s.name, s.id`

// ScriptsOf reads the ids of the scripts an application named by its name or
// its id holds (#3200). Nil for no database.
func ScriptsOf(db *sql.DB) func(ctx context.Context, ref string) ([]string, error) {
	if db == nil {
		return nil
	}
	s := New(db)
	return func(ctx context.Context, ref string) ([]string, error) {
		a, err := s.named(ctx, ref)
		if errors.Is(err, application.ErrNotFound) {
			return nil, fmt.Errorf("there is no application %q", ref)
		}
		if err != nil {
			return nil, fmt.Errorf("reading application %q: %w", ref, err)
		}
		ids := []string{}
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(array_agg(id), '{}') FROM (`+scriptsOf+`) AS held(id)`, a.ID, application.KindScript).
			Scan(pq.Array(&ids)); err != nil {
			return nil, fmt.Errorf("reading the scripts of application %q: %w", ref, err)
		}
		return ids, nil
	}
}
