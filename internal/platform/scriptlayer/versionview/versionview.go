// Package versionview renders a managed script's version history for the
// command=versions and command=diff answers, apart from the package that
// answers them for its size budget.
package versionview

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Between picks the two versions a diff compares, from the ones the caller
// named (zero for none) and the script's live version.
func Between(live, from, to int) (older, newer int, err error) {
	if to <= 0 {
		to = live
	}
	if from <= 0 {
		from = live
		if from == to {
			from = to - 1
		}
	}
	if from < 1 || to < 1 {
		return 0, 0, errors.New("this script has no earlier version to compare against")
	}
	return from, to, nil
}

// Source returns one version's source, preferring the already-listed
// history and falling back to the live row for the version it carries.
func Source(ctx context.Context, versions script.VersionStore, history []script.Version, sc *script.Script, version int) (string, error) {
	for _, v := range history {
		if v.Version == version {
			return v.Source, nil
		}
	}
	v, err := versions.GetVersion(ctx, sc.ID, version)
	if err != nil {
		return "", fmt.Errorf("failed to read version %d", version)
	}
	if v == nil {
		if version == sc.Version {
			return sc.Source, nil
		}
		return "", fmt.Errorf("version %d not found", version)
	}
	return v.Source, nil
}

// Fields renders one version for a history response: what was saved, who
// saved it, and, when withRoles, the authority they held at that save.
func Fields(v *script.Version, withRoles bool) map[string]any {
	fields := map[string]any{
		"version": v.Version, "author": v.Author,
		"status": v.Status, "created_at": v.CreatedAt.UTC(),
		"display_name": v.DisplayName, "description": v.Description,
		"category": v.Category, "tags": listed(v.Tags),
	}
	if withRoles {
		fields["author_roles"] = listed(v.AuthorRoles)
	}
	// What the version does differently, as the person it runs for agreed to
	// it (#1942).
	if v.ChangeSummary != "" {
		fields["change_summary"], fields["change_agreed_by"] = v.ChangeSummary, v.ChangeAgreedBy
		fields["change_agreed_at"] = v.ChangeAgreedAt
	}
	if v.ByAgent {
		fields["by_agent"] = true
	}
	if v.SavedTogether != nil {
		fields["saved_together"] = v.SavedTogether
	}
	return fields
}

// listed is v as a list, empty rather than null.
func listed(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
