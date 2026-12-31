// Package scriptfind searches the automations a handler can run by what its
// dialog shows of them (#3463).
package scriptfind

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Matching is the scripts that hold every word of search, those whose name
// matches best first and then by name, and the projects of all.
func Matching(ctx context.Context, all []script.Script, search string) ([]script.Script, map[string][]string, error) {
	projects, err := projectsOf(ctx, all)
	if err != nil {
		return nil, nil, err
	}
	shown := listquery.Memory[script.Script]{
		Text: func(sc script.Script) []string {
			return append([]string{sc.Name, sc.DisplayName, FirstLine(sc.Description)}, projects[sc.ID]...)
		},
		Owners: func(sc script.Script) []listquery.Owner { return []listquery.Owner{{Address: sc.OwnerEmail}} },
		Name:   func(sc script.Script) []string { return []string{sc.DisplayName, sc.Name} },
		Default: func(a, b script.Script) int {
			return cmp.Or(namesort.Compare(cmp.Or(a.DisplayName, a.Name), cmp.Or(b.DisplayName, b.Name)), cmp.Compare(a.ID, b.ID))
		},
	}
	return shown.Every(all, listquery.Request{Query: search}), projects, nil
}

// projectsOf is the names of the caller's projects that hold each script.
func projectsOf(ctx context.Context, all []script.Script) (map[string][]string, error) {
	ids := make([]string, len(all))
	for i := range all {
		ids[i] = all[i].ID
	}
	rows, err := linkfilter.Rows(ctx, project.KindAutomation, ids)
	if err != nil {
		return nil, fmt.Errorf("reading the projects of the automations: %w", err)
	}
	out := map[string][]string{}
	for id, row := range rows {
		for _, p := range row.Projects {
			out[id] = append(out[id], p.Name)
		}
	}
	return out, nil
}

// FirstLine is the first line of a description.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}
