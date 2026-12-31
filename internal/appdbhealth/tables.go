package appdbhealth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// allTablesSQL is every table, 10,000 at most, as one JSON value: a result is
// held to the connection's max_rows, and a list of tables that stops there
// would hide the ones a person looks for.
const allTablesSQL = `/* mcp-data-platform */ SELECT COALESCE(json_agg(t), '[]')::text AS tables FROM (` + tableRowsSQL + ` LIMIT 10000) t`

// Tables is every table of the database with its size and its upkeep, the
// largest first (#3467, #3469).
func Tables(ctx context.Context, q Querier, connection string) ([]TableStats, error) {
	rows, err := query(ctx, q, connection, allTablesSQL)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, errors.New("the database did not list its tables")
	}
	dec := json.NewDecoder(strings.NewReader(rows[0].str("tables")))
	dec.UseNumber()
	raw := []row{}
	if err := dec.Decode(&raw); err != nil {
		return nil, errors.New("the database's list of its tables could not be read")
	}
	rd := reader{r: &Report{Tables: make([]TableStats, 0, len(raw))}}
	for _, x := range raw {
		rd.table(x)
	}
	return rd.r.Tables, nil
}

// TableList is how the tables are searched and ordered. The time a table was
// cleaned up or counted is the later of by hand and by itself.
var TableList = listquery.Memory[TableStats]{
	Text:    func(t TableStats) []string { return []string{t.Schema + "." + t.Name} },
	Name:    func(t TableStats) []string { return []string{t.Name, t.Schema + "." + t.Name} },
	Filters: map[string]func(TableStats) []string{"schema": func(t TableStats) []string { return []string{t.Schema} }},
	Sorts: map[string]func(a, b TableStats) int{
		"name": func(a, b TableStats) int { return strings.Compare(a.Name, b.Name) },
		"size": func(a, b TableStats) int { return cmp.Compare(a.SizeBytes, b.SizeBytes) },
		"rows": func(a, b TableStats) int { return cmp.Compare(a.RowEstimate, b.RowEstimate) },
		"dead": func(a, b TableStats) int { return cmp.Compare(a.DeadRatio, b.DeadRatio) },
		"vacuumed": func(a, b TableStats) int {
			return later(a.LastVacuum, a.LastAutovacuum).Compare(later(b.LastVacuum, b.LastAutovacuum))
		},
		"analyzed": func(a, b TableStats) int {
			return later(a.LastAnalyze, a.LastAutoanalyze).Compare(later(b.LastAnalyze, b.LastAutoanalyze))
		},
	},
	Default: func(a, b TableStats) int {
		return cmp.Or(cmp.Compare(b.SizeBytes, a.SizeBytes), strings.Compare(a.Schema, b.Schema), strings.Compare(a.Name, b.Name))
	},
}

// later is the later of two times, the zero time when neither is one.
func later(a, b string) time.Time {
	x, _ := time.Parse(time.RFC3339Nano, a)
	y, _ := time.Parse(time.RFC3339Nano, b)
	if x.After(y) {
		return x
	}
	return y
}
