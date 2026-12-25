// Package scriptfind searches the automations a handler can run by what its
// dialog shows of them (#3463).
package scriptfind

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Matching is the scripts that hold every word of search, by name, and the
// projects of all.
func Matching(ctx context.Context, all []script.Script, search string) ([]script.Script, map[string][]string, error) {
	projects, err := projectsOf(ctx, all)
	if err != nil {
		return nil, nil, err
	}
	all = slices.DeleteFunc(all, func(sc script.Script) bool { return !found(&sc, projects[sc.ID], search) })
	slices.SortFunc(all, func(a, b script.Script) int {
		return cmp.Or(namesort.Compare(cmp.Or(a.DisplayName, a.Name), cmp.Or(b.DisplayName, b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return all, projects, nil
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

// found reports whether every word of search is in what a choice shows.
func found(sc *script.Script, projects []string, search string) bool {
	text := strings.ToLower(strings.Join(append([]string{sc.Name, sc.DisplayName, FirstLine(sc.Description), sc.OwnerEmail}, projects...), "\n"))
	return !slices.ContainsFunc(strings.Fields(strings.ToLower(search)), func(w string) bool { return !strings.Contains(text, w) })
}

// FirstLine is the first line of a description.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}
