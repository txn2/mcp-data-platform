// Package accessreq is the request for access a signed-in person makes from
// a link to an asset, collection or prompt they cannot open (#2090), and the
// owner's answer to it. Approving creates an ordinary person share, so the
// link the requester followed opens with no further step; declining closes
// the request. A request can also be for the portal or one of its sections
// (#3434): administrators answer it, and what it asks for they give on the
// person's own page. A requester has one pending request per item at a time, asks a
// few times a day at most, and a request expires after the access_requests
// setting's period.
package accessreq

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Statuses.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusDeclined = "declined"
	// StatusWithdrawn is a request its sender took back (#3306).
	StatusWithdrawn = "withdrawn"
	// StatusExpired is a request that ended without an answer: a pending one
	// past its expiry reads as expired, and is stored so when its sender asks
	// again.
	StatusExpired = "expired"
)

// Target types.
const (
	TargetAsset      = "asset"
	TargetCollection = "collection"
	TargetPrompt     = "prompt"
	// TargetResource is a managed resource, a file (#2258).
	TargetResource = "resource"
	// TargetPortal is the portal itself: a new account without any access, or
	// a person who needs more than they have (#3434).
	TargetPortal = "portal"
	// TargetSection is one section of the portal; its id is the section's.
	TargetSection = "section"
	// TargetSite is a site, asked for from its own address (#3535), and for
	// the environment there.
	TargetSite = "site"
)

// What a request wants. An item is wanted to look at or to change; the portal
// by somebody without access, or by somebody who asks for more.
const (
	WantView = "viewer"
	WantEdit = "editor"
	WantMore = "more"
)

// SettingsSection is the platform_settings section holding Settings.
const SettingsSection = "access_requests"

// Defaults and bounds.
const (
	DefaultExpireDays = 14
	maxExpireDays     = 365
	// MaxPerDay is how many requests one person makes for one item in a day.
	MaxPerDay     = 3
	maxMessageLen = 1000
	// maxReasonLen bounds why a request was declined, in characters.
	maxReasonLen = 500
	// listMax is how many waiting requests the list answers.
	listMax = 200
)

// Errors a caller maps to a status.
var (
	ErrNotFound = errors.New("access request not found")
	ErrTooMany  = errors.New("you asked for this three times today; you can ask again tomorrow")
	// ErrNoEnvironment is a site without the environment that was asked for.
	ErrNoEnvironment = errors.New("the site does not have this environment any more, so the request can only be declined")
	// ErrHasAccess refuses a request for an item the person already opens.
	ErrHasAccess = errors.New("you already have access to this")
)

// AnsweredError refuses to answer, or to take back, a request that no longer
// waits. It says who ended it and when, so the page can.
type AnsweredError struct{ Request Request }

// Error implements error.
func (e *AnsweredError) Error() string {
	switch e.Request.Status {
	case StatusApproved, StatusDeclined:
		return "this request was already " + e.Request.Status
	case StatusWithdrawn:
		return "this request was withdrawn"
	}
	return "this request has expired"
}

// Request is one request for access.
type Request struct {
	ID         string `json:"id"`
	TargetType string `json:"target_type" example:"asset"`
	TargetID   string `json:"target_id"`
	// Environment is the one of a site.
	Environment    string `json:"environment,omitempty" example:"prod"`
	RequesterID    string `json:"requester_id"`
	RequesterEmail string `json:"requester_email"`
	OwnerEmail     string `json:"owner_email"`
	Message        string `json:"message,omitempty"`
	// Wanted is viewer to look or editor to change; more is a person with
	// access to the portal who needs more of it. Empty on a request made
	// before it was asked.
	Wanted     string `json:"wanted,omitempty" example:"viewer"`
	Status     string `json:"status" example:"pending"`
	Permission string `json:"permission,omitempty" example:"viewer"`
	// Reason is why it was declined, for the requester.
	Reason    string     `json:"reason,omitempty"`
	DecidedBy string     `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	ShareID   string     `json:"share_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	// TargetName is the item's name, filled for its owner.
	TargetName string `json:"target_name,omitempty"`
	// Gone is an item that was deleted since: the request can only be
	// declined.
	Gone bool `json:"gone,omitempty"`
	// owner owns the item now, for a request read with its item.
	owner string
}

// Settings is the stored configuration.
type Settings struct {
	// RevealNames shows the item's name on the page a person who cannot
	// open it sees; otherwise the page has a generic title.
	RevealNames bool `json:"reveal_names" example:"false"`
	// ExpireDays is how long a request waits for an answer.
	ExpireDays int `json:"expire_days" example:"14"`
}

// Defaults is the configuration before an administrator writes the section.
func Defaults() Settings { return Settings{ExpireDays: DefaultExpireDays} }

// Validate refuses a period out of range.
func (s Settings) Validate() error {
	if s.ExpireDays < 1 || s.ExpireDays > maxExpireDays {
		return fmt.Errorf("expire_days must be between 1 and %d", maxExpireDays)
	}
	return nil
}

// CleanMessage trims a requester's note and refuses one too long.
func CleanMessage(m string) (string, error) { return clean(m, "message", maxMessageLen) }

// clean trims text and refuses more than limit characters of it.
func clean(text, field string, limit int) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > limit {
		return "", fmt.Errorf("the %s is longer than %d characters", field, limit)
	}
	return text, nil
}

// reported is the request's status as read now: a pending request past its
// expiry is expired.
func (r *Request) reported(now time.Time) {
	if r.Status == StatusPending && !now.Before(r.ExpiresAt) {
		r.Status = StatusExpired
	}
}
