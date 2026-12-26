package viewsapi

import (
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// ViewsResponse is a list of views.
type ViewsResponse struct {
	Views []views.View `json:"views"`
}

// CreateRequest is a new view's definition.
type CreateRequest struct {
	Name        string        `json:"name" example:"Deprecated finance reports"`
	Description string        `json:"description,omitempty" example:"Everything finance marked deprecated"`
	Filters     views.Filters `json:"filters"`
	// List is the view as the request for GET /portal/assets/list it stands
	// for, in place of filters and sort (#3358).
	List *views.ListRequest `json:"list,omitempty"`
	// Sort is column[:dir]: updated_at, created_at, name, size_bytes, kind,
	// owner, status, opens or last_opened, asc or desc (default
	// updated_at:desc).
	Sort string `json:"sort,omitempty" example:"updated_at:desc"`
	// Layout is grid (the default), table, board_status or board_tag.
	Layout views.Layout `json:"layout,omitempty" example:"grid"`
}

// UpdateRequest changes a view's definition; an absent field is kept.
type UpdateRequest struct {
	Name        *string        `json:"name,omitempty" example:"Deprecated finance reports"`
	Description *string        `json:"description,omitempty"`
	Filters     *views.Filters `json:"filters,omitempty"`
	// List replaces filters and sort, as in CreateRequest.
	List   *views.ListRequest `json:"list,omitempty"`
	Sort   *string            `json:"sort,omitempty" example:"name:asc"`
	Layout *views.Layout      `json:"layout,omitempty" example:"board_status"`
}

// ShareRequest shares a view with one audience: a person (by user id or
// address), a persona, or everyone signed in whose persona is not external.
type ShareRequest struct {
	SharedWithUserID  string `json:"shared_with_user_id,omitempty"`
	SharedWithEmail   string `json:"shared_with_email,omitempty" example:"bob@example.com"`
	SharedWithPersona string `json:"shared_with_persona,omitempty" example:"finance"`
	Everyone          bool   `json:"everyone,omitempty"`
	// Permission is viewer (the default) or editor.
	Permission views.Permission `json:"permission,omitempty" example:"viewer"`
}

// SharesResponse is a view's active shares.
type SharesResponse struct {
	Shares []views.Share `json:"shares"`
}
