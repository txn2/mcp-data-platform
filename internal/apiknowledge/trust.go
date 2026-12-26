package apiknowledge

import (
	"context"
	"fmt"
	"strings"
)

// LoaderScript is an automation that loads one of a catalog's libraries.
type LoaderScript struct {
	ID    string
	Name  string
	Owner string
}

// Owners is the automations loading the catalog's libraries, by owner.
type Owners map[string][]LoaderScript

// LoaderOwners is every automation whose current source loads one of the
// catalog's libraries, by owner.
func (s *Store) LoaderOwners(ctx context.Context, catalog string) (Owners, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT s.id, s.name, s.owner_email
		FROM scripts s, unnest(s.library_loads) AS l
		WHERE split_part(l, '/', 1) = $1 AND position('/' in l) > 0
		ORDER BY s.owner_email, s.name`, catalog)
	if err != nil {
		return nil, fmt.Errorf("reading the automations loading a catalog's libraries: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := Owners{}
	for rows.Next() {
		var l LoaderScript
		if err := rows.Scan(&l.ID, &l.Name, &l.Owner); err != nil {
			return nil, fmt.Errorf("reading the automations loading a catalog's libraries: %w", err)
		}
		if l.Owner != "" {
			out[l.Owner] = append(out[l.Owner], l)
		}
	}
	return out, rowsDone(rows, "reading the automations loading the catalog's libraries")
}

// Revoked records, and tells administrators and the owners of automations
// loading its libraries, every catalog whose knowledge was imported while a
// connection of it was trusted and has none trusted now. The loop runs it
// every minute, so a trust taken away is told within one, not at the next
// scheduled check; serving stops at once on its own, since every read asks
// the live connections.
func (s *Service) Revoked(ctx context.Context) error {
	sources, err := s.Store.Sources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.LastResult == ResultUntrusted || src.LastResult == "" || s.trusted(ctx, src.Catalog) {
			continue
		}
		if err := s.Store.Record(ctx, src.Catalog, Outcome{Result: ResultUntrusted}); err != nil {
			return err
		}
		owners, err := s.Store.LoaderOwners(ctx, src.Catalog)
		if err != nil {
			logWarn(ctx, "api knowledge: reading the automations loading a catalog's libraries failed", src.Catalog, err)
		}
		s.notify(ctx, Notice{
			Key: "api_knowledge_untrusted:" + src.Catalog, Catalog: src.Catalog, Owners: owners,
			Title: "Knowledge no longer imported: " + vendorOr(src),
			Body:  untrustedBody(src, owners),
		})
	}
	return nil
}

// TrustedAgain is every catalog that is looked at on a schedule, whose last
// look found no trusted connection and that has one now. The loop looks at once:
// its next planned look can be a month away (#3459).
func (s *Service) TrustedAgain(ctx context.Context) ([]string, error) {
	sources, err := s.Store.Sources(ctx)
	if err != nil {
		return nil, fmt.Errorf("finding the catalogs that are trusted again: %w", err)
	}
	var out []string
	for _, src := range sources {
		if src.Interval > 0 && src.LastResult == ResultUntrusted && s.trusted(ctx, src.Catalog) {
			out = append(out, src.Catalog)
		}
	}
	return out, nil
}

func vendorOr(src Source) string {
	if src.Vendor != "" {
		return src.Vendor
	}
	return src.Catalog
}

func untrustedBody(src Source, owners Owners) string {
	var b strings.Builder
	fmt.Fprintf(&b, "No connection of the %s catalog is trusted, so its provider pages and templates are no longer "+
		"served and nothing new is imported.", src.Catalog)
	n := 0
	for _, scripts := range owners {
		n += len(scripts)
	}
	switch {
	case n == 1:
		_, _ = b.WriteString(" 1 automation loads its libraries; it keeps running the versions it loads, and its owner was notified.")
	case n > 1:
		fmt.Fprintf(&b, " %d automations load its libraries; they keep running the versions they load, and their owners were notified.", n)
	}
	return b.String()
}
