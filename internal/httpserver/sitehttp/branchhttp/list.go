package branchhttp

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// ended filters for the branches that were released or closed.
const ended = "ended"

// branchList is how a site's branches are searched, filtered and ordered
// (#3393), given the names of their owners.
func branchList(names map[string]string) listquery.Memory[site.BranchSummary] {
	owner := func(b site.BranchSummary) string { return names[strings.ToLower(b.OwnerEmail)] }
	newest := func(a, b site.BranchSummary) int { return b.CreatedAt.Compare(a.CreatedAt) }
	return listquery.Memory[site.BranchSummary]{
		Text: func(b site.BranchSummary) []string {
			return []string{b.Name, b.Description}
		},
		Owners: func(b site.BranchSummary) []listquery.Owner {
			return []listquery.Owner{{Address: b.OwnerEmail, Name: owner(b)}}
		},
		Name: func(b site.BranchSummary) []string { return []string{b.Name} },
		Filters: map[string]func(site.BranchSummary) []string{
			"state": func(b site.BranchSummary) []string {
				if b.Status == site.BranchOpen {
					return []string{site.BranchOpen}
				}
				return []string{ended, b.Status}
			},
			"owner": func(b site.BranchSummary) []string { return []string{b.OwnerEmail} },
		},
		Sorts: map[string]func(a, b site.BranchSummary) int{
			paramName: func(a, b site.BranchSummary) int { return namesort.Compare(a.Name, b.Name) },
			"started": func(a, b site.BranchSummary) int { return a.CreatedAt.Compare(b.CreatedAt) },
			"owner": func(a, b site.BranchSummary) int {
				return namesort.Compare(orAddress(owner(a), a.OwnerEmail), orAddress(owner(b), b.OwnerEmail))
			},
		},
		Default: func(a, b site.BranchSummary) int {
			if n := newest(a, b); n != 0 {
				return n
			}
			return strings.Compare(a.Name, b.Name)
		},
	}
}

func orAddress(name, address string) string {
	if name == "" {
		return address
	}
	return name
}
