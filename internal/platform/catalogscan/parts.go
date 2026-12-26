package catalogscan

import (
	"context"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// Part is a part of a connection that can be left out of the catalog, as the
// last scan found it.
type Part struct {
	// Entry is what an exclusion holds.
	Entry string `json:"entry" example:"hive.scratch"`
	// Level is catalog, schema or table; operation or, for operations whose
	// ids two descriptions share, description; queries, mutations, query,
	// mutation or group.
	Level string `json:"level" example:"schema"`
	// Found is how many tables or operations it holds.
	Found int `json:"found"`
}

// MaxParts is how many parts one answer has.
const MaxParts = 200

// parts gives every prefix of every path on a connection with the number of
// paths under it. A name with a dot is quoted in a path.
const parts = `
WITH paths AS (
    SELECT CASE WHEN strpos(path, '"') = 0 THEN string_to_array(path, '.')
           ELSE ARRAY(SELECT CASE WHEN m[1] LIKE '"%' THEN replace(substr(m[1], 2, length(m[1]) - 2), '""', '"') ELSE m[1] END
                      FROM regexp_matches(path, '("(?:[^"]|"")*"|[^."]+)', 'g') WITH ORDINALITY AS x(m, n) ORDER BY n) END AS p
    FROM catalog_entities
    WHERE kind = 'dataset' AND connection_kind = $1 AND connection_name = $2 AND removed_at IS NULL
      AND dataset_type IN ('table', 'view', 'api_operation', 'graphql_operation')
), found AS (
    SELECT array_to_string(p[1:n], '.') AS entry, p[1] AS root, n, bool_or(n = cardinality(p)) AS whole, COUNT(*) AS found
    FROM paths CROSS JOIN LATERAL generate_series(1, cardinality(p)) AS n
    GROUP BY 1, 2, 3
)
SELECT entry, root, n, whole, found, COUNT(*) OVER ()
FROM found WHERE lower(entry) LIKE ALL ($3::text[])
ORDER BY n, entry LIMIT $4`

// Parts finds parts of a connection by words of their name, the widest first,
// and says how many there are in all.
func (s *Store) Parts(ctx context.Context, c ConnectionName, words []string) (out []Part, total int, err error) {
	like := make([]string, len(words))
	for i, w := range words {
		like[i] = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(w)) + "%"
	}
	rows, err := s.db.QueryContext(ctx, parts, c.Kind, c.Name, pq.Array(like), MaxParts)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the parts of %s: %w", c.Name, err)
	}
	defer func() { _ = rows.Close() }()
	out = []Part{}
	for rows.Next() {
		var p Part
		var root string
		var depth int
		var whole bool
		if err := rows.Scan(&p.Entry, &root, &depth, &whole, &p.Found, &total); err != nil {
			return nil, 0, fmt.Errorf("reading the parts of %s: %w", c.Name, err)
		}
		p.Level = level(c.Kind, root, depth, whole)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("reading the parts of %s: %w", c.Name, err)
	}
	return out, total, nil
}

// level names what a part is. whole is set when it is a table or an operation
// itself.
func level(kind, root string, depth int, whole bool) string {
	switch {
	case kind == KindTrino:
		levels := []string{"catalog", "schema", "table"}
		return levels[min(depth, len(levels))-1]
	case kind == KindAPI && whole:
		return "operation"
	case kind == KindAPI:
		return "description"
	case whole:
		return root
	case depth > 1:
		return "group"
	case root == "query":
		return "queries"
	default:
		return root + "s"
	}
}

// Kept is how many tables and operations the catalog has of each connection,
// which is what a failed scan leaves there.
func (s *Store) Kept(ctx context.Context, of []ConnectionName) (map[ConnectionName]int, error) {
	out := map[ConnectionName]int{}
	if len(of) == 0 {
		return out, nil
	}
	kinds, names := make([]string, len(of)), make([]string, len(of))
	for i, c := range of {
		kinds[i], names[i] = c.Kind, c.Name
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT connection_kind, connection_name, COUNT(*) FROM catalog_entities
		WHERE kind = 'dataset' AND removed_at IS NULL
		  AND dataset_type IN ('table', 'view', 'api_operation', 'graphql_operation')
		  AND (connection_kind, connection_name) IN (SELECT k, n FROM unnest($1::text[], $2::text[]) AS c(k, n))
		GROUP BY 1, 2`, pq.Array(kinds), pq.Array(names))
	if err != nil {
		return nil, fmt.Errorf("counting what the catalog has: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c ConnectionName
		var n int
		if err := rows.Scan(&c.Kind, &c.Name, &n); err != nil {
			return nil, fmt.Errorf("counting what the catalog has: %w", err)
		}
		out[c] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting what the catalog has: %w", err)
	}
	return out, nil
}
