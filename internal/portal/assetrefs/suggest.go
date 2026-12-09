package assetrefs

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/editdist"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// suggestFiles is how many of a folder's files a suggestion is chosen from.
const suggestFiles = 500

// Lister lists a library's files. A Resources that is one lets a refusal
// suggest the file a reference most likely meant.
type Lister interface {
	List(ctx context.Context, filter resource.Filter) ([]resource.Resource, int, error)
}

// refusals collects every reference of one declaration that cannot be used
// (#2962), so an author corrects them all at once.
type refusals struct {
	d       *Declarer
	claims  resource.Claims
	bad     []string
	folders map[string][]resource.Resource
}

// add records one refusal, with the file its reference may have meant.
func (r *refusals) add(ctx context.Context, uri string, err error) {
	msg := strings.TrimSuffix(err.Error(), ": "+ErrRefused.Error())
	if near := r.closest(ctx, uri); near != "" {
		msg += fmt.Sprintf(" (did you mean %q?)", near)
	}
	r.bad = append(r.bad, msg)
}

// err is the refusal an author reads, nil when there is none.
func (r *refusals) err() error {
	switch len(r.bad) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("%s: %w", r.bad[0], ErrRefused) //nolint:revive // the refusal as its author reads it
	}
	return fmt.Errorf("%d references cannot be used: %s: %w", len(r.bad), strings.Join(r.bad, "; "), ErrRefused) //nolint:revive // as above
}

// closest is the URI of the file in the same folder whose name is nearest the
// one uri gives, "" when none is near. Only files the author can read are
// considered, so a refusal names nothing else.
func (r *refusals) closest(ctx context.Context, uri string) string {
	parsed, err := resource.ParseURI(r.d.scheme, uri)
	if err != nil {
		return ""
	}
	folder, name := path.Split(parsed.Path)
	best, bestDist := "", -1
	for _, f := range r.readable(ctx, parsed, strings.Trim(folder, "/")) {
		d, ok := nameDistance(strings.ToLower(name), strings.ToLower(f.Filename))
		if ok && f.URI != uri && (bestDist < 0 || d < bestDist) {
			best, bestDist = f.URI, d
		}
	}
	return best
}

// nameDistance is how far apart two file names are, and whether that is near:
// one name under another extension, or a few letters different.
func nameDistance(want, have string) (int, bool) {
	stem := func(s string) string { return strings.TrimSuffix(s, path.Ext(s)) }
	if stem(want) == stem(have) {
		return 0, true
	}
	d := editdist.Between(want, have)
	return d, d <= max(1, len(stem(want))/3)
}

// readable is the files directly in a folder that the author can read.
func (r *refusals) readable(ctx context.Context, at resource.ParsedURI, folder string) []resource.Resource {
	lister, ok := r.d.resources.(Lister)
	lib := resource.ScopeFilter{Scope: at.Scope, ScopeID: at.ScopeID}
	if !ok || !resource.CanSeeLibrary(r.claims, lib) {
		return nil
	}
	key := strings.Join([]string{string(at.Scope), at.ScopeID, folder}, "/")
	if files, done := r.folders[key]; done {
		return files
	}
	page, _, err := lister.List(ctx, resource.Filter{
		Scopes: []resource.ScopeFilter{lib}, Path: folder, Direct: true, Sort: resource.SortName, Limit: suggestFiles,
	})
	if err != nil {
		slog.WarnContext(ctx, "resource reference: listing a folder for a suggestion failed", "error", logsan.SanitizeForLog(err.Error()))
	}
	files := make([]resource.Resource, 0, len(page))
	for i := range page {
		if strings.Trim(page[i].Path, "/") == folder && resource.CanAccessResource(r.claims, &page[i]) {
			files = append(files, page[i])
		}
	}
	if r.folders == nil {
		r.folders = map[string][]resource.Resource{}
	}
	r.folders[key] = files
	return files
}
