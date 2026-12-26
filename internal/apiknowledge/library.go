package apiknowledge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
)

// Libraries is where every run, draft, test and save reads a vendor library
// (lib:<catalog>/<name>@<version>) from. A version once published is read
// whatever the catalog's trust: a script keeps running the version it names.
// Only a source starting to load one needs a trusted connection (Admit).
type Libraries struct {
	Store   *Store
	Trusted func(ctx context.Context) map[string][]string
}

var _ scriptlib.Namespaced = (*Libraries)(nil)

// LibrarySource implements scriptlib.Source.
func (l *Libraries) LibrarySource(ctx context.Context, name string, version int) (string, error) {
	catalog, lib, ok := strings.Cut(name, "/")
	if !ok {
		return "", scriptlib.ErrNotFound
	}
	a, err := l.Store.Automation(ctx, catalog, lib, version)
	if errors.Is(err, ErrNotFound) || (err == nil && a.Kind != KindLibrary) {
		return "", scriptlib.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return a.Source, nil
}

// Admit implements scriptlib.Namespaced.
func (l *Libraries) Admit(ctx context.Context, name string) string {
	catalog, _, _ := strings.Cut(name, "/")
	if l.Trusted != nil && len(l.Trusted(ctx)[catalog]) > 0 {
		return ""
	}
	return fmt.Sprintf("lib:%s is a library of the %s catalog, and none of that catalog's connections is trusted now: "+
		"an automation that already loads it keeps its version, and none can start loading it until a connection is trusted again",
		name, catalog)
}

// Admit implements scriptlib.Namespaced for an import: the vendor's own
// libraries are admitted.
func (*overlay) Admit(context.Context, string) string { return "" }

// LibraryVersion is one version of a vendor's library.
type LibraryVersion struct {
	Version     int
	Description string
	At          time.Time
}

// LibraryVersions is the versions of a catalog's library, newest first.
func (s *Store) LibraryVersions(ctx context.Context, catalog, name string) ([]LibraryVersion, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT version, description, created_at FROM vendor_automations
		WHERE catalog_id = $1 AND name = $2 AND kind = $3 ORDER BY version DESC`, catalog, name, KindLibrary)
	if err != nil {
		return nil, fmt.Errorf("listing the versions of a vendor library: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []LibraryVersion
	for rows.Next() {
		var v LibraryVersion
		if err := rows.Scan(&v.Version, &v.Description, &v.At); err != nil {
			return nil, fmt.Errorf("listing the versions of a vendor library: %w", err)
		}
		out = append(out, v)
	}
	return out, rowsDone(rows, "listing the versions of a vendor library")
}
