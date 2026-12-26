package pglint

import (
	"fmt"
	"strings"
)

// TargetOf is a target from what the server answered: its major, the schema's
// tables with row-level security, and its virtual generated columns, each
// "table.column".
func TargetOf(major int, rowSecurity, virtual []string) Target {
	t := Target{Major: major, RowSecurity: map[string]bool{}, Virtual: map[string]map[string]bool{}}
	for _, table := range rowSecurity {
		t.RowSecurity[table] = true
	}
	for _, tc := range virtual {
		table, col, _ := strings.Cut(tc, ".")
		if t.Virtual[table] == nil {
			t.Virtual[table] = map[string]bool{}
		}
		t.Virtual[table][col] = true
	}
	return t
}

// BreaksScripts warns on each rename a saved script names: scripts is the
// saved scripts by the name they use.
func BreaksScripts(renames []Rename, scripts map[string][]string) []Finding {
	var out []Finding
	for _, r := range renames {
		names := scripts[r.Name()]
		if len(names) == 0 {
			continue
		}
		out = append(out, Finding{
			Rule: RuleRenameReferenced, Severity: SeverityWarning, Statement: r.Statement,
			Object: r.Object(), Scripts: names,
			Effect: fmt.Sprintf("renames %s, which %s name in the statements they run; they fail once the migration applies",
				r.Object(), strings.Join(names, ", ")),
			Safe: "add the new name beside the old one (a new column kept in step, or a view), move the scripts to it, " +
				"and remove the old name in a later migration",
		})
	}
	return out
}

// Newer says what in fs the server's major refuses: a feature it lacks, an
// index on a virtual column. It is "" for none.
func Newer(fs []Finding) string {
	var parts []string
	for _, f := range fs {
		if f.Rule == RuleNeedsNewerServer || f.Rule == RuleIndexVirtualColumn {
			parts = append(parts, fmt.Sprintf("statement %d %s (instead: %s)", f.Statement, f.Effect, f.Safe))
		}
	}
	return strings.Join(parts, "; ")
}

// Rules is each finding as a migration's history keeps it: its rule, and what
// it is on.
func Rules(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		p := f.Rule
		if f.Object != "" {
			p += " on " + f.Object
		}
		if f.Statement > 0 {
			p += fmt.Sprintf(" (statement %d)", f.Statement)
		}
		out = append(out, p)
	}
	return out
}
