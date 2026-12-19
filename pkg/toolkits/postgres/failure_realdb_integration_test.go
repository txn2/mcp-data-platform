//go:build integration

package postgres

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// refusedText runs one manage_schema command the server refuses and returns
// its two text blocks and the rest of the answer.
func refusedText(t *testing.T, tk *Toolkit, in schemaInput) (summary, said, envelope string) {
	t.Helper()
	in.Connection = "target"
	res, _, err := tk.handleSchema(admin(), &mcp.CallToolRequest{}, in)
	if err != nil || !res.IsError || len(res.Content) != 2 {
		t.Fatalf("%s: %+v, %v; want a refusal of two blocks", in.Command, res, err)
	}
	var parts map[string]json.RawMessage
	if err := json.Unmarshal(res.StructuredContent.(json.RawMessage), &parts); err != nil {
		t.Fatal(err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.Content[1].(*mcp.TextContent).Text, string(parts["error"])
}

// TestAFailedMigrationSaysWhatTheServerSaid_RealDB is #3180 against
// PostgreSQL: the statement that failed, whether the server refused it while
// parsing the script, while running it or at the commit, its message and hint,
// and the extensions the test database lacks.
func TestAFailedMigrationSaysWhatTheServerSaid_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		tk, store := newSchemaTarget(t, nil)
		ctx := admin()
		add := func(version int, up string) schemaInput {
			return schemaInput{Command: schemaAdd, Schema: "app", Version: version, Name: fmt.Sprintf("m%d", version), Up: up, Down: "SELECT 1"}
		}
		schema(t, ctx, tk, add(1, "CREATE TABLE orders (id int, email text, ship_date date, code text)"), false)

		for _, tc := range []struct {
			name, up, want string
		}{
			{
				"running the second statement", "CREATE TABLE notes (id int);\nCREATE VIEW late AS SELECT id FROM orders\n  WHERE ship_dat > now();\nSELECT 1",
				"migration 2 failed: statement 2 of 3 (42703, undefined_column)\ncolumn \"ship_dat\" does not exist\n" +
					"HINT: Perhaps you meant to reference the column \"orders.ship_date\".\nCREATE VIEW late AS SELECT id FROM orders",
			},
			{
				"parsing the third", "CREATE TABLE \"é\" (id int);\nSELECT 1;\nCREAT TABLE x (id int)",
				"migration 2 failed: statement 3 of 3 (42601, syntax_error)\nsyntax error at or near \"CREAT\"\nCREAT TABLE x (id int)",
			},
			{
				"committing", "CREATE TABLE a (id int UNIQUE DEFERRABLE INITIALLY DEFERRED);\nINSERT INTO a VALUES (1), (1)",
				"migration 2 failed (23505, unique_violation)\nduplicate key value violates unique constraint \"a_id_key\"\nDETAIL: Key (id)=(1) already exists.",
			},
		} {
			summary, said, envelope := refusedText(t, tk, add(2, tc.up))
			if said != tc.want {
				t.Errorf("%s:\n%s\nwant\n%s", tc.name, said, tc.want)
			}
			for _, words := range []string{"does not exist", "ship_dat", "CREAT ", "already exists"} {
				if strings.Contains(summary, words) || strings.Contains(envelope, words) {
					t.Errorf("%s: the summary or the envelope holds %q: %s %s", tc.name, words, summary, envelope)
				}
			}
		}

		// An extension's type: the database has the extension, a new one does
		// not until a migration creates it.
		_, said, _ := refusedText(t, tk, add(2, "ALTER TABLE orders ADD COLUMN region public.citext"))
		if !strings.HasSuffix(said, "Extensions target has and the test database does not: none") {
			t.Errorf("with no extension to name: %s", said)
		}
		c, _ := tk.lookup("target")
		s, err := c.session(ctx)
		if err != nil {
			t.Fatal(err)
		}
		err = s.Script(ctx, "CREATE EXTENSION citext SCHEMA public")
		s.Release()
		if err != nil {
			t.Fatal(err)
		}
		_, said, _ = refusedText(t, tk, add(2, "ALTER TABLE orders ADD COLUMN region public.citext"))
		if !strings.HasSuffix(said, "Extensions target has and the test database does not: citext") {
			t.Errorf("the missing extension is not named: %s", said)
		}

		// Applying over rows no throwaway database has.
		schema(t, ctx, tk, schemaInput{Command: schemaApply, Schema: "app"}, false)
		if _, err := tk.Execute(ctx, Statement{Connection: "target", SQL: "INSERT INTO app.orders (id, email) VALUES (1, 'marker3180@example.com'), (2, 'marker3180@example.com')"}); err != nil {
			t.Fatal(err)
		}
		schema(t, ctx, tk, add(2, "CREATE UNIQUE INDEX one_email ON orders (email)"), false)
		summary, said, _ := refusedText(t, tk, schemaInput{Command: schemaApply, Schema: "app"})
		if !strings.Contains(said, "DETAIL: Key (email)=(marker3180@example.com) is duplicated.") || strings.Contains(summary, "marker3180") {
			t.Errorf("a failing apply: %s / %s", summary, said)
		}
		if strings.Contains(fmt.Sprintf("%+v", store.events), "marker3180") {
			t.Errorf("the history holds a stored value: %+v", store.events)
		}
		status := schema(t, ctx, tk, schemaInput{Command: schemaStatus, Schema: "app"}, false)
		if status["current_version"] != float64(1) {
			t.Errorf("the failed migration reads as applied: %v", status)
		}
	})
}
