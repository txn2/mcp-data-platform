package accessreq

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// The bodies the routes read and write.

// Page is what the page a person who cannot open an item shows.
type Page struct {
	// HasAccess is true when the person already opens the item.
	HasAccess bool `json:"has_access"`
	// CanEdit is true when they also change it.
	CanEdit bool `json:"can_edit"`
	// Name is the item's name, only when the deployment reveals names.
	Name string `json:"name,omitempty"`
	// OwnerEmail is who a request goes to, empty for a file when a person of an
	// external persona asks, who are not told whose it is.
	OwnerEmail string `json:"owner_email"`
	// OwnerLeft is an owner who no longer signs in: an administrator answers.
	OwnerLeft bool `json:"owner_left,omitempty"`
	// Pending is the person's live request for the item, if any.
	Pending *Request `json:"pending,omitempty"`
	// Last is their newest request when it was declined or ended without an
	// answer.
	Last *Request `json:"last,omitempty"`
	// AskedToday is how often they asked in the last 24 hours, and CanAsk
	// whether they can now.
	AskedToday int  `json:"asked_today" example:"1"`
	CanAsk     bool `json:"can_ask" example:"true"`
}

// OpenRequest is the body of a request for access.
type OpenRequest struct {
	Message string `json:"message,omitempty" example:"I need this for the quarterly review"`
	// Wanted is viewer to look at the item, the default, or editor to change
	// it too.
	Wanted string `json:"wanted,omitempty" example:"viewer"`
}

// PortalRequest is the body of a request for the portal or a section.
type PortalRequest struct {
	Section string `json:"section,omitempty" example:"automations"`
	Message string `json:"message,omitempty" example:"I join the finance team in January"`
}

// DecideRequest is the body of an approval.
type DecideRequest struct {
	// Permission is viewer or editor.
	Permission string `json:"permission" example:"viewer"`
}

// DeclineRequest is the optional body of a decline.
type DeclineRequest struct {
	Reason string `json:"reason,omitempty" example:"These numbers are only for the finance team"`
}

// Answer is a request that was answered or taken back, and how to undo that.
type Answer struct {
	*Request
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Answered refuses to answer a request that no longer waits, with what became
// of it.
type Answered struct {
	httpjson.ProblemDetail
	Outcome   string     `json:"outcome" example:"approved"`
	DecidedBy string     `json:"decided_by,omitempty" example:"dana@example.com"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// RequestList is an owner's waiting requests.
type RequestList struct {
	Requests []Request `json:"requests"`
	// Total counts all of them; at most 200 are listed.
	Total int `json:"total" example:"3"`
}
