// Package appvars is an application's variables as its page shows them
// (#3376): one entry for each name with its value in every environment, the
// secrets the values name and whether each is still there, and the automations
// that read it.
package appvars

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// Variable is one name with everything set for it.
type Variable struct {
	Name string `json:"name" example:"SUPPLIER_KEY"`
	// Version goes with a save, in the If-Match header.
	Version string  `json:"version" example:"7c1b9e02d4fa6638"`
	Values  []Value `json:"values"`
	// ReadBy are the automations whose newest version reads it.
	ReadBy []Reader `json:"read_by"`
}

// Value is what a variable holds in one environment, "" for all of them.
type Value struct {
	Environment string `json:"environment" example:"prod"`
	Value       string `json:"value" example:"supplier-api"`
	// Secrets are the ones the value names, which a request fills in.
	Secrets   []Secret  `json:"secrets"`
	UpdatedBy string    `json:"updated_by" example:"jane@example.com"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Secret is a secret a value names. Exists is false for one that was deleted.
type Secret struct {
	Name   string `json:"name" example:"supplier-api-key"`
	Exists bool   `json:"exists"`
}

// Reader is an automation that reads a variable.
type Reader struct {
	ID   string `json:"id" example:"5b0c..."`
	Name string `json:"name" example:"Send orders to suppliers"`
}

// List is the application's variables by name. Whoever calls it has checked
// that the caller may read them.
func List(ctx context.Context, db *sql.DB, a *application.Application, vars []application.Variable) ([]Variable, error) {
	readers, err := readersOf(ctx, db, a.ID)
	if err != nil {
		return nil, err
	}
	there, err := existing(ctx, db, a, vars)
	if err != nil {
		return nil, err
	}
	byName := map[string]*Variable{}
	names := []string{}
	for _, v := range vars {
		entry := byName[v.Name]
		if entry == nil {
			entry = &Variable{Name: v.Name, Version: application.VariableVersion(vars, v.Name), ReadBy: orNone(readers[v.Name])}
			byName[v.Name], names = entry, append(names, v.Name)
		}
		value := Value{Environment: v.Environment, Value: v.Value, Secrets: []Secret{}, UpdatedBy: v.UpdatedBy, UpdatedAt: v.UpdatedAt}
		for _, s := range secretref.Names(v.Value) {
			value.Secrets = append(value.Secrets, Secret{Name: s, Exists: there[s]})
		}
		entry.Values = append(entry.Values, value)
	}
	slices.Sort(names)
	out := make([]Variable, 0, len(names))
	for _, n := range names {
		out = append(out, *byName[n])
	}
	return out, nil
}

func orNone(r []Reader) []Reader {
	if r == nil {
		return []Reader{}
	}
	return r
}

// reads is platform.env("NAME") in an automation. A name put together when the
// automation runs is not seen.
var reads = regexp.MustCompile(`platform\.env\(\s*(?:name\s*=\s*)?["']([A-Z_][A-Z0-9_]{0,63})["']\s*[,)]`)

// readersOf is the automations of an application that read each variable.
func readersOf(ctx context.Context, db *sql.DB, applicationID string) (map[string][]Reader, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), s.source_code
		  FROM application_parts p
		  JOIN scripts s ON s.id::text = p.part_id
		 WHERE p.application_id = $1 AND p.kind = 'script' AND position('platform.env' IN s.source_code) > 0
		 ORDER BY 2, 1`, applicationID)
	if err != nil {
		return nil, fmt.Errorf("reading what reads the variables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]Reader{}
	for rows.Next() {
		var r Reader
		var source string
		if err := rows.Scan(&r.ID, &r.Name, &source); err != nil {
			return nil, fmt.Errorf("reading what reads the variables: %w", err)
		}
		for _, name := range namesRead(source) {
			out[name] = append(out[name], r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what reads the variables: %w", err)
	}
	return out, nil
}

// namesRead is each variable a source reads, once.
func namesRead(source string) []string {
	out := []string{}
	for _, m := range reads.FindAllStringSubmatch(source, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// existing is which of the secrets the values name are there: the platform's
// by name, and the application's own by the name after its prefix.
func existing(ctx context.Context, db *sql.DB, a *application.Application, vars []application.Variable) (map[string]bool, error) {
	names := make([]string, 0, len(vars))
	for _, v := range vars {
		names = append(names, secretref.Names(v.Value)...)
	}
	out := map[string]bool{}
	if len(names) == 0 {
		return out, nil
	}
	prefix := secretref.AppPrefix + a.Name + "/"
	rows, err := db.QueryContext(ctx, `
		SELECT name FROM gateway_secrets WHERE application = '' AND name = ANY($1)
		UNION SELECT $2 || app_secret FROM gateway_secrets WHERE application = $3`, pq.Array(names), prefix, a.ID)
	if err != nil {
		return nil, fmt.Errorf("reading which secrets there are: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("reading which secrets there are: %w", err)
		}
		if slices.Contains(names, name) {
			out[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which secrets there are: %w", err)
	}
	return out, nil
}

// Change is one save of a variable: every environment it has a value in, ""
// for all of them. An environment left out has none of its own afterwards.
type Change struct {
	Name   string
	Values map[string]string
}

// Check is the change to save in a, given what is set now, refused with a
// sentence when a would not hold it.
func Check(a *application.Application, now []application.Variable, c Change, by string) (application.VariableChange, error) {
	out := application.VariableChange{Name: c.Name, Set: c.Values, By: by}
	if len(c.Values) == 0 {
		return out, refused("give %s a value for all environments or for one of them", c.Name)
	}
	for env, value := range c.Values {
		if _, _, ok := a.EnvironmentNamed(env); !ok && env != "" {
			return out, refused("the application has no environment %q", env)
		}
		if err := application.CheckVariable(application.Variable{Name: c.Name, Value: value}); err != nil {
			return out, refused("%s", err.Error())
		}
	}
	for _, v := range now {
		if _, kept := c.Values[v.Environment]; v.Name == c.Name && !kept {
			out.Remove = append(out.Remove, v.Environment)
		}
	}
	return out, nil
}

func refused(format string, args ...any) error {
	return &application.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Connections is, by environment, the connections its variables name: a value
// that is the name of one the caller reaches (#3370).
func Connections(a *application.Application, vars []application.Variable, reached []string) map[string][]string {
	out := map[string][]string{}
	for _, e := range a.Environments {
		out[e.Name] = []string{}
		for _, value := range application.VariablesFor(vars, e.Name) {
			if name := strings.TrimSpace(value); slices.Contains(reached, name) && !slices.Contains(out[e.Name], name) {
				out[e.Name] = append(out[e.Name], name)
			}
		}
		slices.Sort(out[e.Name])
	}
	return out
}
