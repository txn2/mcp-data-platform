// Package configlog adds to the Change Log each create, update and delete of a
// settings section, a connection and a persona (#3563): what, who, when, and
// the names of the changed fields. It never holds a value, and never a name
// that may itself be one: a field's name comes from the schema of what was
// written, and a key that schema does not have is recorded as OtherFields.
//
// The entry is written by the statement that writes the change, so neither is
// stored without the other.
package configlog

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/connkeys"
)

// The kinds of thing the Change Log records. Platform is what it recorded
// first: the platform's description, the agent instructions, the hidden tools
// and tool descriptions, whose entries hold their text.
const (
	KindPlatform   = "platform"
	KindSetting    = "setting"
	KindConnection = "connection"
	KindPersona    = "persona"
)

// OtherFields stands for every changed key the schema does not have.
const OtherFields = "other fields"

// Kinds is each kind an entry may be of.
func Kinds() []string {
	return []string{KindPlatform, KindSetting, KindConnection, KindPersona}
}

type authorKey struct{}

// WithAuthor names who a delete is by, which the stores' Delete does not take.
func WithAuthor(ctx context.Context, author string) context.Context {
	return context.WithValue(ctx, authorKey{}, author)
}

// Author is who the context says a delete is by, empty when it does not say.
func Author(ctx context.Context) string {
	author, _ := ctx.Value(authorKey{}).(string)
	return author
}

// Change is one write to record, in SQL: every field is an expression or a
// statement over the parameters of the statement it is built into.
type Change struct {
	Kind string
	// Key names what was changed; By is who changed it.
	Key, By string
	// Prior selects the row there was as "row", a JSON object. A delete has
	// none: its Write returns it.
	Prior string
	// Write is the insert, update or delete, returning the row as "row".
	Write string
	// Known is the text array of field names that may be recorded; empty when
	// the row's keys are a table's own columns.
	Known string
	// Fields is the text array of changed names when the caller has compared
	// the two itself, in place of Known.
	Fields string
}

// Saved is the statement that makes a change and records it as a create, or an
// update when there was a row.
func (c Change) Saved() string {
	return "WITH prior AS (" + c.Prior + "), written AS (" + c.Write + ")" +
		c.record("CASE WHEN prior.row IS NULL THEN 'create' ELSE 'update' END", "prior.row") +
		" LEFT JOIN prior ON true"
}

// SavedReturning is Saved for a caller that reads the row it wrote: columns of
// what Write returned.
func (c Change) SavedReturning(columns string) string {
	return "WITH prior AS (" + c.Prior + "), written AS (" + c.Write + "), logged AS (" +
		c.record("CASE WHEN prior.row IS NULL THEN 'create' ELSE 'update' END", "prior.row") +
		" LEFT JOIN prior ON true)\nSELECT " + columns + " FROM written"
}

// Deleted is the statement that removes a row and records it. It affects no
// row when there was none.
func (c Change) Deleted() string {
	return "WITH written AS (" + c.Write + ")" + c.record("'delete'", "NULL::jsonb")
}

func (c Change) record(action, prior string) string {
	fields := c.Fields
	if fields == "" {
		fields = changedFields("written.row", prior, c.Known)
	}
	return "\nINSERT INTO config_changelog (kind, key, action, fields, changed_by)\nSELECT '" + c.Kind + "', " +
		c.Key + ", " + action + ", " + fields + ", " + c.By + "\nFROM written"
}

// changedFields is the SQL for the names of the top-level fields two JSON
// objects differ in. A field left empty and one not there are the same.
func changedFields(after, before, known string) string {
	name := "COALESCE(a.key, b.key)"
	if known != "" {
		name = "CASE WHEN COALESCE(a.key, b.key) = ANY(" + known + ") THEN COALESCE(a.key, b.key) ELSE '" + OtherFields + "' END"
	}
	return `COALESCE((SELECT array_agg(DISTINCT ` + name + ` COLLATE "C" ORDER BY ` + name + ` COLLATE "C")
  FROM jsonb_each(` + object(after) + `) a FULL JOIN jsonb_each(` + object(before) + `) b ON a.key = b.key
  WHERE ` + held("a.value") + ` IS DISTINCT FROM ` + held("b.value") + `), '{}'::text[])`
}

// object is a row whose keys can be read, without the ones that say who wrote
// it and when, which the entry itself does.
func object(row string) string {
	return "CASE WHEN jsonb_typeof(" + row + ") = 'object' THEN " + row +
		" - ARRAY['created_by', 'created_at', 'updated_by', 'updated_at'] END"
}

func held(value string) string {
	return "CASE WHEN " + value + ` NOT IN ('null', '""', '[]', '{}', 'false', '0') THEN ` + value + " END"
}

var saveSection = Change{
	Kind: KindSetting, Key: "$1", By: "$3", Known: "$4::text[]",
	Prior: `SELECT value AS row FROM platform_settings WHERE section = $1`,
	Write: `INSERT INTO platform_settings (section, value, updated_by) VALUES ($1, $2, $3)
	ON CONFLICT (section) DO UPDATE SET
	  value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()
	RETURNING value AS row`,
}.Saved()

// SaveSection upserts a settings section and records it. It is the one write
// of platform_settings, so a section added later is recorded without being
// named here. The names recorded are those of T's JSON fields.
func SaveSection[T any](ctx context.Context, db *sql.DB, section string, v T, author string) error {
	return Based(ctx, db, KindSetting, section, func(on DB) error { return writeSection(ctx, on, section, v, author) })
}

func writeSection[T any](ctx context.Context, on DB, section string, v T, author string) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encoding: %w", err)
	}
	if _, err := on.ExecContext(ctx, saveSection, section, raw, author, Names[T]()); err != nil {
		return fmt.Errorf("writing: %w", err)
	}
	return nil
}

// ChangeSection changes a part of a settings section: change gets what is
// stored, or found false, and returns what to store. The read and the write are
// one transaction that holds the section, so of two people who change different
// parts at the same moment neither undoes the other (#3490). An error of change
// stores nothing.
func ChangeSection[T any](ctx context.Context, db *sql.DB, section, author string, change func(stored T, found bool) (T, error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning the change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := hold(ctx, tx, KindSetting, section); err != nil {
		return err
	}
	if err := Compare(ctx, tx, KindSetting, section); err != nil {
		return err
	}
	stored, found, err := readSection[T](ctx, tx, section)
	if err != nil {
		return err
	}
	next, err := change(stored, found)
	if err != nil {
		return err
	}
	if err := writeSection(ctx, tx, section, next, author); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finishing the change: %w", err)
	}
	return nil
}

// readSection reads a section and holds its row, so that a save that names no
// version waits too.
func readSection[T any](ctx context.Context, tx DB, section string) (stored T, found bool, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT value FROM platform_settings WHERE section = $1 FOR UPDATE`, section).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return stored, false, nil
	}
	if err != nil {
		return stored, false, fmt.Errorf("reading: %w", err)
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return stored, false, fmt.Errorf("decoding: %w", err)
	}
	return stored, true, nil
}

// Names is the names T's fields have in JSON, as a Change's Known takes them.
func Names[T any](more ...string) driver.Valuer {
	names := pq.StringArray(append(jsonFields(reflect.TypeFor[T]()), more...))
	return names
}

// jsonFields is the name each field of a struct has in JSON. A type that is
// not a struct names none: a map's keys are data.
func jsonFields(t reflect.Type) []string {
	names := []string{}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return names
	}
	for f := range t.Fields() {
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case f.Anonymous && tag == "":
			names = append(names, jsonFields(f.Type)...)
		case !f.IsExported() || tag == "-":
		case tag == "":
			names = append(names, f.Name)
		default:
			names = append(names, tag)
		}
	}
	return names
}

// saveConnection upserts a connection and records it. Its caller compares the
// configs, whose secrets are sealed anew at each save.
var saveConnection = Change{
	Kind: KindConnection, Key: "$1::text || '/' || $2::text", By: "$5", Fields: "$7::text[]",
	Prior: `SELECT config AS row FROM connection_instances WHERE kind = $1 AND name = $2`,
	Write: `INSERT INTO connection_instances (kind, name, config, description, created_by, updated_at)
	VALUES ($1, $2, $3, $4, $5, $6)
	ON CONFLICT (kind, name) DO UPDATE
	SET config = $3, description = $4, created_by = $5, updated_at = $6
	RETURNING config AS row`,
}.Saved()

// Connection is a connection as it is stored: its config sealed.
type Connection struct {
	Kind, Name, Description, By string
	Config                      []byte
	At                          time.Time
}

// SaveConnection upserts a connection and records the names of the fields it
// changed.
func SaveConnection(ctx context.Context, db *sql.DB, c Connection, changed []string) error {
	return Based(ctx, db, KindConnection, c.Kind+"/"+c.Name, func(on DB) error {
		_, err := on.ExecContext(ctx, saveConnection, c.Kind, c.Name, c.Config, c.Description, c.By, c.At, pq.Array(changed))
		if err != nil {
			return fmt.Errorf("writing: %w", err)
		}
		return nil
	})
}

// The examples of an API are of its connection: a later one with the same name
// is another service, and must not show what was sent to this one.
var deleteConnection = `WITH examples AS (DELETE FROM api_endpoint_examples WHERE $1::text = 'api' AND connection = $2::text
	AND EXISTS (SELECT 1 FROM connection_instances c WHERE c.kind = $1::text AND c.name = $2::text)), ` + strings.TrimPrefix(Change{
	Kind: KindConnection, Key: "$1::text || '/' || $2::text", By: "$3", Known: "$4::text[]",
	Write: `DELETE FROM connection_instances WHERE kind = $1 AND name = $2
	RETURNING config || jsonb_build_object('description', description) AS row`,
}.Deleted(), "WITH ")

// DeleteConnection removes a connection and records it, by the author the
// context names. It affects no row when there is none, and refuses one changed
// since the version the context says the delete began from.
func DeleteConnection(ctx context.Context, db *sql.DB, kind, name string) (sql.Result, error) {
	var res sql.Result
	err := Based(ctx, db, KindConnection, kind+"/"+name, func(on DB) (err error) {
		res, err = on.ExecContext(ctx, deleteConnection, kind, name, Author(ctx), pq.Array(knownFields(kind)))
		if err != nil {
			return fmt.Errorf("removing: %w", err)
		}
		return nil
	})
	return res, err
}

// fieldDescription is a connection's description, which is beside its config.
const fieldDescription = "description"

func knownFields(kind string) []string {
	return append(connkeys.Known(kind), fieldDescription)
}

// WithDescription is a connection's config with its description among its
// fields, as ConnectionFields compares them.
func WithDescription(config map[string]any, description string) map[string]any {
	all := make(map[string]any, len(config))
	maps.Copy(all, config)
	all[fieldDescription] = description
	return all
}

// ConnectionFields is the names of the fields two versions of a connection's
// config differ in, compared with their secrets open, as the kind's schema
// names them.
func ConnectionFields(kind string, before, after map[string]any) []string {
	known := knownFields(kind)
	names := []string{}
	add := func(key string) {
		if !slices.Contains(known, key) {
			key = OtherFields
		}
		if !slices.Contains(names, key) {
			names = append(names, key)
		}
	}
	for key, value := range after {
		if !same(value, before[key]) {
			add(key)
		}
	}
	for key, value := range before {
		if _, kept := after[key]; !kept && !same(value, nil) {
			add(key)
		}
	}
	slices.Sort(names)
	return names
}

// same compares two config values as they are stored, one left empty and one
// not there alike.
func same(a, b any) bool {
	return stored(a) == stored(b)
}

func stored(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	switch s := string(raw); s {
	case "null", `""`, "[]", "{}", "false", "0":
		return ""
	default:
		return s
	}
}
