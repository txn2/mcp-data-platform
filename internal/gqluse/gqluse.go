// Package gqluse finds what uses the operations of a GraphQL connection
// (#3465): the automations and the prompts whose text names the connection and
// calls the operation, and the endpoints those automations answer. It reads
// text, so a call that is put together while an automation runs is not found.
package gqluse

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
)

// Reader reads the texts.
type Reader struct{ DB *sql.DB }

// textsSQL is every automation and prompt whose text names the connection,
// with the endpoints of an automation.
const textsSQL = `SELECT $2, s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), s.source_code,
	       ARRAY(SELECT e.name FROM script_endpoints e WHERE e.script_id = s.id ORDER BY e.name)
	  FROM scripts s WHERE position($1 IN s.source_code) > 0
	UNION ALL
	SELECT $3, p.id::text, p.name, p.content, '{}' FROM prompts p WHERE position($1 IN p.content) > 0`

// Of is what uses each of ops on the connection, by the operation's id. An
// operation nothing uses is not in it.
func (r Reader) Of(ctx context.Context, connection string, ops []gqlschema.Operation) (map[string][]apichange.Caller, error) {
	out := map[string][]apichange.Caller{}
	if r.DB == nil || len(ops) == 0 {
		return out, nil
	}
	rows, err := r.DB.QueryContext(ctx, textsSQL, connection, apichange.CallerScript, apichange.CallerPrompt)
	if err != nil {
		return nil, fmt.Errorf("reading what uses a connection's operations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, id, name, text string
		var endpoints []string
		if err := rows.Scan(&kind, &id, &name, &text, pq.Array(&endpoints)); err != nil {
			return nil, fmt.Errorf("reading what uses a connection's operations: %w", err)
		}
		callers := callersOf(apichange.Caller{Kind: kind, ID: id, Name: untrusted.Line(name), Via: viaOf(kind), Connection: connection}, endpoints)
		for i := range ops {
			if ops[i].Uses(text) {
				out[ops[i].ID] = append(out[ops[i].ID], callers...)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what uses a connection's operations: %w", err)
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b apichange.Caller) int {
			return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
		})
	}
	return out, nil
}

// callersOf is a caller and the endpoints it answers.
func callersOf(c apichange.Caller, endpoints []string) []apichange.Caller {
	out := append(make([]apichange.Caller, 0, len(endpoints)), c)
	for _, e := range endpoints {
		out = append(out, apichange.Caller{Kind: apichange.CallerEndpoint, ID: e, Name: e, Via: apichange.ViaSource, Connection: c.Connection})
	}
	return out
}

func viaOf(kind string) string {
	if kind == apichange.CallerPrompt {
		return apichange.ViaPrompt
	}
	return apichange.ViaSource
}
