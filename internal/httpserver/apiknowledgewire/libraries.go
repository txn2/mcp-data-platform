package apiknowledgewire

import (
	"context"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/automation/codeversions"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
)

// CodeLibraries is the vendors' libraries as an automation's page shows them
// (#3422), nil where no vendor publishes any.
func (f *Feature) CodeLibraries() codeversions.Vendors {
	if f == nil {
		return nil
	}
	return codeLibraries{f: f}
}

type codeLibraries struct{ f *Feature }

// Versions implements codeversions.Vendors.
func (c codeLibraries) Versions(ctx context.Context, name string) (codeversions.VendorLibrary, error) {
	catalog, library, _ := strings.Cut(name, "/")
	roles, known := callerRoles(ctx)
	out := codeversions.VendorLibrary{
		Trusted: len(c.f.trusted(ctx)[catalog]) > 0,
		Seen:    known && slices.Contains(c.f.visible(roles), catalog),
	}
	if !out.Seen {
		return out, nil
	}
	out.Vendor = c.f.vendorName(ctx, catalog)
	versions, err := c.f.store.LibraryVersions(ctx, catalog, library)
	if err != nil {
		return out, err
	}
	for _, v := range versions {
		out.Versions = append(out.Versions, codeversions.VendorVersion{Version: v.Version, Description: v.Description, At: v.At})
	}
	return out, nil
}

// Source implements codeversions.Vendors.
func (c codeLibraries) Source(ctx context.Context, name string, version int) (string, error) {
	if version < 1 {
		return "", scriptlib.ErrNotFound
	}
	return (&apiknowledge.Libraries{Store: c.f.store}).LibrarySource(ctx, name, version)
}
