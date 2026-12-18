// Package versionread reads an asset at the version a tool call names (#3161),
// holding every version to the caller's reach: the owner and editors read any
// version the asset keeps, and a reader no version past the one they are
// served.
package versionread

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Store is the version history an asset is read from.
type Store interface {
	portaldomain.VersionLister
	portaldomain.VersionReader
}

// Reach is what the caller may read of the asset's versions, as on its page
// (access.VersionReach, #2510): the newest version, whether they read history,
// and whether they edit the asset.
type Reach struct {
	Newest          int
	History, Editor bool
}

// Reads reports whether a caller with this reach may read version v: at or
// before the newest they reach, or anything when that is the asset's newest (a
// version past it is answered as missing).
func (r Reach) Reads(asset *portaldomain.Asset, v int) bool {
	return v <= r.Newest || r.Newest == asset.CurrentVersion
}

// At is the asset at the version asked for, or, for none, at the one the caller
// is served (#2411, #2510), and otherwise the refusal.
func At(ctx context.Context, store Store, asset *portaldomain.Asset, reach Reach, version int) (*portaldomain.Asset, *mcp.CallToolResult) {
	served := asset.VersionFor(reach.Editor)
	if version == 0 || version == served {
		shown, err := portaldomain.ServedFor(ctx, store, asset, reach.Editor)
		if err != nil {
			return nil, toolkit.ErrorResult("failed to read asset content: " + err.Error())
		}
		return shown, nil
	}
	if version < 0 {
		return nil, middleware.BuildErrorResult(middleware.ClientInputError(middleware.CodeMissingParameter,
			fmt.Sprintf("version %d is not a version number", version), "Versions are numbered from 1."))
	}
	if !reach.History || !reach.Reads(asset, version) {
		return nil, refusal(served, reach.History)
	}
	if version == asset.CurrentVersion {
		return asset, nil
	}
	v, err := store.GetByVersion(ctx, asset.ID, version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notKept(ctx, store, asset, reach.Newest, version)
	}
	if err != nil {
		return nil, toolkit.ErrorResult(fmt.Sprintf("failed to read version %d: %v", version, err))
	}
	shown := *asset
	shown.ShowVersion(v)
	return &shown, nil
}

// refusal is what a reader asking for a version they are not served is told.
// It depends on the caller and not on the version: it reads the same for an
// unpublished one and one that never existed, so it says nothing about what
// was saved since.
func refusal(served int, history bool) *mcp.CallToolResult {
	which := "other"
	if history {
		which = "later one"
	}
	return middleware.UnauthorizedResult(fmt.Sprintf("you are served version %d of this asset, and can read no %s", served, which),
		fmt.Sprintf("Leave version out to read version %d, or ask the owner for editor access.", served))
}

// notKept refuses a version the asset no longer keeps, or never had, naming
// the ones the caller can read.
func notKept(ctx context.Context, store Store, asset *portaldomain.Asset, newest, version int) *mcp.CallToolResult {
	const hint = "Call manage_asset action=list_versions to see each version."
	msg := fmt.Sprintf("the asset does not keep version %d", version)
	rows, total, err := portaldomain.ListUpTo(ctx, store, asset, newest, portaldomain.VersionPage{Limit: portaldomain.MaxLimit})
	if err != nil || len(rows) == 0 {
		return middleware.NotFoundResult(msg, hint)
	}
	numbers := make([]int, 0, len(rows))
	for _, v := range rows {
		numbers = append(numbers, v.Version)
	}
	msg += "; it keeps " + ranges(numbers)
	if total > len(rows) {
		msg += " and earlier ones"
	}
	return middleware.NotFoundResult(msg, hint)
}

// ranges writes version numbers as ranges: "version 4", "versions 1, 4 to 6".
// A published or released version is kept past the retention limit, so the
// numbers are not always one range.
func ranges(numbers []int) string {
	slices.Sort(numbers)
	var parts []string
	for i := 0; i < len(numbers); {
		j := i
		for j+1 < len(numbers) && numbers[j+1] == numbers[j]+1 {
			j++
		}
		part := strconv.Itoa(numbers[i])
		if j > i {
			part += " to " + strconv.Itoa(numbers[j])
		}
		parts = append(parts, part)
		i = j + 1
	}
	word := "versions "
	if len(numbers) == 1 {
		word = "version "
	}
	return word + strings.Join(parts, ", ")
}
