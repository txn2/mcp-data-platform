// Package views is the portal's saved views (#2505): a named set of filters
// over assets that keeps itself current as assets are added. A view stores a
// definition, never a list of assets. It is run for the person opening it,
// under the portal's reach rule (internal/portal/reachstore), so sharing a
// view grants nothing: two people opening one view see the assets each of
// them can open, and the counts of those alone.
//
// A view is its owner's. The owner (or an administrator) shares it with a
// person, a persona or everyone signed in, as viewer (reads the definition and
// runs it) or editor (also changes its name, description, filters, sort and
// layout). Only the owner or an administrator shares or deletes it. The
// definition itself, filter values included, is visible to everyone it is
// shared with.
package views

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Layout is how a view lays its assets out.
type Layout string

// The layouts a view takes.
const (
	LayoutGrid        Layout = "grid"
	LayoutTable       Layout = "table"
	LayoutBoardStatus Layout = "board_status"
	LayoutBoardTag    Layout = "board_tag"
)

// IsBoard reports a layout grouped into columns.
func (l Layout) IsBoard() bool { return l == LayoutBoardStatus || l == LayoutBoardTag }

// Permission is what a person may do with a view.
type Permission string

// The permissions a view grants. PermissionNone is no access at all.
const (
	PermissionNone   Permission = ""
	PermissionViewer Permission = "viewer"
	PermissionEditor Permission = "editor"
	PermissionOwner  Permission = "owner"
)

// CanEdit reports a permission that may change the definition.
func (p Permission) CanEdit() bool { return p == PermissionEditor || p == PermissionOwner }

// Filters is a view's definition of which assets it shows: the portal's
// listing filters, and the further filters a view adds (AssetNarrow).
type Filters struct {
	// Scope is mine, shared or all (the default): which of the assets the
	// person opening the view can open it reads.
	Scope portaldomain.Scope `json:"scope,omitempty" example:"all"`
	// Query ranks and filters by relevance, as the portal's search does.
	Query string `json:"q,omitempty" example:"quarterly revenue"`
	// Tags keeps assets carrying every one of these tags.
	Tags []string `json:"tags,omitempty"`
	// Authors keeps assets owned by any of these addresses.
	Authors []string `json:"authors,omitempty"`
	// Status is draft, published, deprecated, or none for assets with none.
	Status string `json:"status,omitempty" example:"deprecated"`
	// Verified keeps assets carrying an unexpired verification.
	Verified bool `json:"verified,omitempty"`
	portaldomain.AssetNarrow
	// More are the other filters of GET /portal/assets/list by name, such as
	// kind, tag, project or several statuses (#3358). A filter one of the
	// fields above can hold is kept there.
	More map[string][]string `json:"more,omitempty"`
	// Attributes are filters by attribute, as the list's attr takes them.
	Attributes []string `json:"attributes,omitempty"`
}

// View is one saved view.
type View struct {
	ID          string    `json:"id" example:"view_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	OwnerID     string    `json:"owner_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerEmail  string    `json:"owner_email" example:"jane@example.com"`
	Name        string    `json:"name" example:"Deprecated finance reports"`
	Description string    `json:"description" example:"Everything finance marked deprecated"`
	Filters     Filters   `json:"filters"`
	Sort        string    `json:"sort" example:"updated_at:desc"`
	Layout      Layout    `json:"layout" example:"grid"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Permission is the caller's: owner, editor or viewer.
	Permission Permission `json:"permission" example:"owner"`
	// Shares is who the view is shared with, on the owner's and an
	// administrator's reads only.
	Shares []Share `json:"shares,omitempty"`
	// List is the view as a request for GET /portal/assets/list, as its reader
	// may read it (#3359). The portal's routes answer it.
	List *ListRequest `json:"list,omitempty"`
}

// Share is one audience a view is shared with: a person (by id or address),
// a persona, or everyone signed in.
type Share struct {
	ID                string     `json:"id" example:"vsh_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	ViewID            string     `json:"view_id" example:"view_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	SharedWithUserID  string     `json:"shared_with_user_id,omitempty"`
	SharedWithEmail   string     `json:"shared_with_email,omitempty" example:"bob@example.com"`
	SharedWithPersona string     `json:"shared_with_persona,omitempty" example:"finance"`
	Everyone          bool       `json:"everyone,omitempty"`
	Permission        Permission `json:"permission" example:"viewer"`
	CreatedBy         string     `json:"created_by,omitempty" example:"jane@example.com"`
	CreatedAt         time.Time  `json:"created_at"`
}

// Limits on a view's definition.
const (
	MaxNameLen        = 200
	MaxDescriptionLen = 2000
	MaxQueryLen       = 500
	MaxListLen        = 50
	MaxValueLen       = 500
)

// Validate checks a view's definition, filling in the defaults: grid layout,
// all scope, newest updated first.
func (v *View) Validate() error {
	v.Name = strings.TrimSpace(v.Name)
	v.Description = strings.TrimSpace(v.Description)
	if v.Name == "" {
		return ErrNameRequired
	}
	if utf8.RuneCountInString(v.Name) > MaxNameLen {
		return invalidf("the name can have up to %d characters", MaxNameLen)
	}
	if utf8.RuneCountInString(v.Description) > MaxDescriptionLen {
		return invalidf("the description can have up to %d characters", MaxDescriptionLen)
	}
	if v.Layout == "" {
		v.Layout = LayoutGrid
	}
	switch v.Layout {
	case LayoutGrid, LayoutTable, LayoutBoardStatus, LayoutBoardTag:
	default:
		return invalidf("layout must be grid, table, board_status or board_tag, not %q", v.Layout)
	}
	sort, err := NormalizeSort(v.Sort)
	if err != nil {
		return err
	}
	v.Sort = sort
	return v.Filters.validate()
}

// validate checks and normalizes the filters.
func (f *Filters) validate() error {
	f.fold()
	f.Scope = portaldomain.ParseScope(string(f.Scope), portaldomain.ScopeAll)
	f.Query = strings.TrimSpace(f.Query)
	if utf8.RuneCountInString(f.Query) > MaxQueryLen {
		return invalidf("the search text can have up to %d characters", MaxQueryLen)
	}
	f.Status = strings.ToLower(strings.TrimSpace(f.Status))
	if f.Status != "" && !portaldomain.ValidStatusFilter(f.Status) {
		return invalidf("status must be draft, published, deprecated or none, not %q", f.Status)
	}
	if err := f.validateLists(); err != nil {
		return err
	}
	f.CollectionID = strings.TrimSpace(f.CollectionID)
	f.SourceConnection = strings.TrimSpace(f.SourceConnection)
	f.SourceTarget = strings.TrimSpace(f.SourceTarget)
	for _, v := range []string{f.CollectionID, f.SourceConnection, f.SourceTarget} {
		if len(v) > MaxValueLen {
			return invalidf("a filter value is at most %d bytes", MaxValueLen)
		}
	}
	if err := checkRange("created", f.CreatedFrom, f.CreatedTo); err != nil {
		return err
	}
	return checkRange("updated", f.UpdatedFrom, f.UpdatedTo)
}

// validateLists normalizes the filters' lists and bounds their length and
// values.
func (f *Filters) validateLists() error {
	f.Authors = portaldomain.NormalizeOwners(f.Authors)
	f.Tags = trimList(f.Tags)
	f.ContentTypes = trimList(f.ContentTypes)
	for _, l := range []struct {
		name string
		list []string
	}{{"tags", f.Tags}, {"authors", f.Authors}, {"content types", f.ContentTypes}, {"attributes", f.Attributes}, {"kinds of filter", sortedNames(f.More)}, {"values of one filter", longest(f.More)}} {
		if len(l.list) > MaxListLen {
			return invalidf("a view names at most %d %s", MaxListLen, l.name)
		}
		for _, v := range l.list {
			if len(v) > MaxValueLen {
				return invalidf("a filter value is at most %d bytes", MaxValueLen)
			}
		}
	}
	return nil
}

func checkRange(what string, from, to *time.Time) error {
	if from != nil && to != nil && !to.After(*from) {
		return invalidf("the %s range ends before it starts", what)
	}
	return nil
}

func trimList(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// NormalizeSort reads a sort as column[:dir], defaulting to updated_at:desc.
// The column is one the asset listing sorts by, or another of the orders of
// GET /portal/assets/list (#3359).
func NormalizeSort(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return portaldomain.SortUpdatedAt + sortSep + sortDesc, nil
	}
	col, dir, _ := strings.Cut(raw, sortSep)
	if old, ok := oldSort[col]; ok {
		col = old
	}
	if _, ok := portaldomain.AssetSortColumns[col]; !ok && !moreSorts[col] {
		return "", invalidf("sort must be one of updated_at, created_at, name, size_bytes, kind, owner, status, opens or last_opened, not %q", col)
	}
	switch dir {
	case "":
		dir = sortDesc
	case sortAsc, sortDesc:
	default:
		return "", invalidf("sort direction must be asc or desc, not %q", dir)
	}
	return col + sortSep + dir, nil
}

// The directions a view's sort names, as written in the definition, and what
// separates a sort's column from its direction ("updated_at:desc").
const (
	sortAsc  = "asc"
	sortDesc = "desc"
	sortSep  = ":"
)

// SortParts splits a normalized sort into the listing's column and direction.
func SortParts(sort string) (by, dir string) {
	by, dir, _ = strings.Cut(sort, sortSep)
	return by, strings.ToUpper(dir)
}

// Filter is the listing filter a view runs for the person reach names: the
// view's filters under that person's reach, in the view's scope.
func (v *View) Filter(reach *portaldomain.Reach) portaldomain.AssetFilter {
	r := *reach
	r.Scope = portaldomain.ParseScope(string(v.Filters.Scope), portaldomain.ScopeAll)
	by, dir := SortParts(v.Sort)
	return portaldomain.AssetFilter{
		Reach:    &r,
		Owners:   v.Filters.Authors,
		Tags:     v.Filters.Tags,
		Status:   v.Filters.Status,
		Verified: v.Filters.Verified,
		Narrow:   v.Filters.AssetNarrow,
		SortBy:   by,
		SortDir:  dir,
	}
}
