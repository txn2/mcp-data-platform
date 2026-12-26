// Package prompt provides prompt management for the MCP data platform.
// It defines the Store interface for prompt persistence and the Prompt type
// that represents a user-managed MCP prompt.
package prompt

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// maxNameLength is the maximum allowed length for a prompt name.
const maxNameLength = 128

// maxTags and maxTagLength bound a prompt's tag list, mirroring the limits
// applied to assets and managed resources so tag input is uniformly bounded.
const (
	maxTags      = 20
	maxTagLength = 100
)

// validNamePattern matches lowercase letters, digits, hyphens, and underscores.
var validNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// validScopes is the set of allowed scope values for database-stored prompts.
var validScopes = map[string]bool{
	ScopeGlobal:   true,
	ScopePersona:  true,
	ScopePersonal: true,
}

// ValidateName checks that a prompt name is well-formed.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if len(name) > maxNameLength {
		return fmt.Errorf("name must be at most %d characters", maxNameLength)
	}
	if !validNamePattern.MatchString(name) {
		return errors.New("name must contain only lowercase letters, digits, hyphens, and underscores")
	}
	return nil
}

// ValidateTags checks that a prompt's tag list is within bounds.
func ValidateTags(tags []string) error {
	if len(tags) > maxTags {
		return fmt.Errorf("too many tags: %d (max %d)", len(tags), maxTags)
	}
	for _, t := range tags {
		if len(t) > maxTagLength {
			return fmt.Errorf("tag exceeds %d characters", maxTagLength)
		}
	}
	return nil
}

// ValidateScope checks that a scope value is allowed for database-stored prompts.
func ValidateScope(scope string) error {
	if !validScopes[scope] {
		return fmt.Errorf("invalid scope %q: must be global, persona, or personal", scope)
	}
	return nil
}

// Scope constants define prompt visibility levels.
const (
	ScopeGlobal   = "global"
	ScopePersona  = "persona"
	ScopePersonal = "personal"
)

// Source constants define prompt origins.
const (
	SourceOperator = "operator"
	SourceAgent    = "agent"
	SourceSystem   = "system"
)

// Status constants define the prompt promotion lifecycle. A prompt starts as
// draft, becomes approved (on admin promotion to persona/global scope), and may
// later be deprecated or superseded by a replacement. An administrator can put
// either back in use (#3451).
const (
	StatusDraft      = "draft"
	StatusApproved   = "approved"
	StatusDeprecated = "deprecated"
	StatusSuperseded = "superseded"
)

// validStatuses is the set of allowed status values.
var validStatuses = map[string]bool{
	StatusDraft:      true,
	StatusApproved:   true,
	StatusDeprecated: true,
	StatusSuperseded: true,
}

// validStatusTransitions defines the allowed status transitions. It follows the
// same validated-transition-graph pattern as the knowledge-insight lifecycle,
// but with prompt-specific states.
var validStatusTransitions = map[string]map[string]bool{
	StatusDraft:      {StatusApproved: true, StatusSuperseded: true},
	StatusApproved:   {StatusDeprecated: true, StatusSuperseded: true},
	StatusDeprecated: {StatusApproved: true, StatusSuperseded: true},
	StatusSuperseded: {StatusApproved: true},
}

// ValidateStatus checks that a status value is recognized.
func ValidateStatus(status string) error {
	if !validStatuses[status] {
		return fmt.Errorf("invalid status %q: must be draft, approved, deprecated, or superseded", status)
	}
	return nil
}

// ValidateStatusTransition checks whether a status transition is allowed.
func ValidateStatusTransition(from, to string) error {
	allowed, ok := validStatusTransitions[from]
	if !ok || !allowed[to] {
		return fmt.Errorf("invalid status transition from %q to %q", from, to)
	}
	return nil
}

// ApplyStatusTransition validates and applies a status change to the prompt,
// stamping the lifecycle metadata. A no-op when newStatus is empty or unchanged.
// Approval (-> approved) requires isAdmin; supersededBy is recorded when moving
// to superseded. now is passed in for testability. Returns an error on an
// invalid or unauthorized transition. Shared by the manage_prompt tool and the
// admin API so both enforce the lifecycle identically.
func (p *Prompt) ApplyStatusTransition(newStatus, supersededBy, actorEmail string, isAdmin bool, now time.Time) error {
	if newStatus == "" || newStatus == p.Status {
		return nil
	}
	if err := ValidateStatus(newStatus); err != nil {
		return err
	}
	if err := ValidateStatusTransition(p.Status, newStatus); err != nil {
		return err
	}
	if newStatus == StatusApproved && !isAdmin {
		return errors.New("only admins can approve a prompt")
	}
	switch newStatus {
	case StatusApproved:
		p.ApprovedBy = actorEmail
		p.ApprovedAt = &now
		p.DeprecatedAt = nil
		p.SupersededBy, p.SupersededByID = "", ""
	case StatusDeprecated:
		p.DeprecatedAt = &now
	case StatusSuperseded:
		p.SupersededBy = supersededBy
	}
	p.Status = newStatus
	return nil
}

// ApproveOnAdminCreate marks a newly created shared (global or persona) prompt
// as approved, stamping the creating admin as its approver. An admin creating a
// shared prompt is the approver: landing it as draft would make it browseable
// but unsearchable, with no approve affordance on the surface the creator is
// standing on (#1124). A no-op for personal prompts (they publish through the
// promotion flow) and system rows (read-only config mirrors whose lifecycle is
// not admin-managed). Callers must only invoke it for admin actors; it is
// shared by the manage_prompt tool and the admin REST API so both land the same
// lifecycle state.
func (p *Prompt) ApproveOnAdminCreate(actorEmail string, now time.Time) {
	if p.Scope != ScopeGlobal && p.Scope != ScopePersona {
		return
	}
	if p.Source == SourceSystem {
		return
	}
	p.Status = StatusApproved
	p.ApprovedBy = actorEmail
	p.ApprovedAt = &now
}

// ApplyPromotionRequest records an owner's request to promote a personal prompt
// into a shared scope. The prompt must be personal; the target must be persona
// (with at least one persona) or global. It only sets the request signal; the
// scope does not change until an admin approves (see ApprovePromotion).
func (p *Prompt) ApplyPromotionRequest(requestedScope string, requestedPersonas []string) error {
	if p.Scope != ScopePersonal {
		return errors.New("only personal prompts can request promotion")
	}
	if p.Status == StatusDeprecated || p.Status == StatusSuperseded {
		return fmt.Errorf("cannot request promotion of a %s prompt", p.Status)
	}
	if requestedScope != ScopePersona && requestedScope != ScopeGlobal {
		return fmt.Errorf("requested scope must be %q or %q", ScopePersona, ScopeGlobal)
	}
	if requestedScope == ScopePersona && len(requestedPersonas) == 0 {
		return errors.New("persona promotion requires at least one persona")
	}
	p.ReviewRequested = true
	p.Refusal, p.RefusedBy, p.RefusedAt = "", "", nil
	p.RequestedScope = requestedScope
	if requestedScope == ScopePersona {
		p.RequestedPersonas = append([]string(nil), requestedPersonas...)
	} else {
		p.RequestedPersonas = []string{}
	}
	return nil
}

// ApprovePromotion applies a pending promotion request: it moves the prompt to
// the requested scope/personas, marks it approved (stamping the admin), and
// clears the request signal. Returns an error if there is no pending request or
// the prompt is no longer personal (its scope changed out from under the
// request). The caller is responsible for checking the target shared name is free.
func (p *Prompt) ApprovePromotion(actorEmail string, now time.Time) error {
	if !p.ReviewRequested {
		return errors.New("prompt has no pending promotion request")
	}
	if p.Scope != ScopePersonal {
		// The scope was changed (e.g. via a direct admin edit) after the request
		// was filed; the stale request must not silently re-scope it.
		p.clearPromotionRequest()
		return errors.New("prompt is no longer personal; promotion request is stale")
	}
	if p.RequestedScope != ScopePersona && p.RequestedScope != ScopeGlobal {
		return fmt.Errorf("invalid requested scope %q", p.RequestedScope)
	}
	p.Scope = p.RequestedScope
	if p.Scope == ScopePersona {
		p.Personas = append([]string(nil), p.RequestedPersonas...)
	} else {
		p.Personas = []string{}
	}
	// Promotion produces a freshly approved shared prompt; clear any stale
	// deprecation/supersede markers carried from the personal record.
	p.Status = StatusApproved
	p.ApprovedBy = actorEmail
	p.ApprovedAt = &now
	p.DeprecatedAt = nil
	p.SupersededBy, p.SupersededByID = "", ""
	p.clearPromotionRequest()
	return nil
}

// RefusePromotion ends a pending request with who refused it and why.
func (p *Prompt) RefusePromotion(by, reason string, now time.Time) {
	p.clearPromotionRequest()
	p.Refusal, p.RefusedBy, p.RefusedAt = reason, by, &now
}

// RejectPromotion clears a pending promotion request, leaving the prompt
// personal and otherwise unchanged.
func (p *Prompt) RejectPromotion() {
	p.clearPromotionRequest()
}

// clearPromotionRequest resets the promotion-request signal fields.
func (p *Prompt) clearPromotionRequest() {
	p.ReviewRequested = false
	p.RequestMessage, p.RequestedBy, p.RequestedAt, p.RequestedVersion = "", "", nil, 0
	p.RequestedScope = ""
	p.RequestedPersonas = []string{}
}

// Argument describes a prompt argument.
type Argument struct {
	Name        string `json:"name" example:"date"`
	Description string `json:"description" example:"The date to analyze (YYYY-MM-DD)"`
	Required    bool   `json:"required" example:"true"`
}

// Prompt represents a user-managed MCP prompt.
type Prompt struct {
	ID          string     `json:"id" example:"prompt_a1b2c3d4"`
	Name        string     `json:"name" example:"daily-sales-report"`
	DisplayName string     `json:"display_name" example:"Daily Sales Report"`
	Description string     `json:"description" example:"Generate a daily sales summary by region"`
	Content     string     `json:"content" example:"Analyze sales data for {{date}} grouped by region."`
	Arguments   []Argument `json:"arguments"`
	Category    string     `json:"category" example:"analysis"`
	Scope       string     `json:"scope" example:"persona"`
	Personas    []string   `json:"personas" example:"analyst,data-engineer"`
	OwnerEmail  string     `json:"owner_email" example:"admin@example.com"`
	Source      string     `json:"source" example:"database"`
	Enabled     bool       `json:"enabled" example:"true"`
	Tags        []string   `json:"tags" example:"sales,reporting"`

	// Promotion lifecycle.
	Status       string     `json:"status" example:"approved"`
	ApprovedBy   string     `json:"approved_by,omitempty" example:"admin@example.com"`
	ApprovedAt   *time.Time `json:"approved_at,omitempty"`
	DeprecatedAt *time.Time `json:"deprecated_at,omitempty"`
	SupersededBy string     `json:"superseded_by,omitempty" example:"daily-sales-report-v2"`

	// CollectionID places the prompt in at most one collection (#1010); empty
	// means uncollected. Placement is organizational metadata, not reviewable
	// substance: it is never versioned and changing it never triggers review.
	CollectionID string `json:"collection_id,omitempty" example:"col_a1b2c3d4"`

	// Version is the number of the snapshot the live row currently serves
	// (see VersionStore). Pending draft versions above this number exist in
	// the version history but are not served until approved.
	Version int `json:"version" example:"4"`

	// Serve-derived usage (see UsageReader). Populated only on read surfaces
	// wired to a usage reader (manage_prompt get, the prompt usage REST
	// endpoints); omitted elsewhere. Zero/absent means never served within the
	// audit retention window.
	RunCount  int64      `json:"run_count,omitempty" example:"37"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`

	// Promotion request: an owner asks to move a personal prompt into a shared
	// scope. ReviewRequested marks the prompt as pending in the admin queue;
	// RequestedScope/RequestedPersonas record the target. Cleared on approve or
	// reject (see ApplyPromotionRequest / ApprovePromotion).
	ReviewRequested   bool     `json:"review_requested" example:"false"`
	RequestedScope    string   `json:"requested_scope,omitempty" example:"persona"`
	RequestedPersonas []string `json:"requested_personas,omitempty" example:"analyst"`

	CreatedAt time.Time `json:"created_at" example:"2026-01-15T14:30:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-01-15T14:30:00Z"`

	// The words, the person and the time of the request, and the last refusal
	// of one (#3428). The database keeps the first three with the request and
	// clears them when it ends. They are the owner's and the administrators'
	// to read, so a page answers them on purpose and nothing encodes them.
	RequestMessage string     `json:"-"`
	RequestedBy    string     `json:"-"`
	RequestedAt    *time.Time `json:"-"`
	// RequestedVersion is the version that was offered, 0 without a request.
	// The database sets it when the request begins.
	RequestedVersion int        `json:"-"`
	Refusal          string     `json:"-"`
	RefusedBy        string     `json:"-"`
	RefusedAt        *time.Time `json:"-"`

	// SupersededByID is the prompt that took this one's place, which
	// SupersededBy only names.
	SupersededByID string `json:"-"`

	// Note is what the version a write makes is said to change (#3429). It is
	// the version's, so reading a prompt leaves it empty.
	Note string `json:"-"`
}

// BaseVersion names the state p was read in, for a page that has it changed
// later (see internal/basedon).
func (p *Prompt) BaseVersion() string {
	return p.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

// ListFilter controls which prompts are returned by List.
type ListFilter struct {
	Scope           string   // "global", "persona", "personal", or "" for all
	Personas        []string // filter by persona membership (OR match)
	OwnerEmail      string   // filter by owner
	Enabled         *bool    // filter by enabled state
	Status          string   // filter by lifecycle status (draft, approved, ...); "" for all
	Search          string   // free-text search on name, display_name, description
	ReviewRequested *bool    // filter by pending promotion request (admin queue)
	Source          string   // include only this origin (operator, agent, system); "" for all
	ExcludeSource   string   // exclude this origin (e.g. "system" to hide ingested static prompts)
}

// ErrNameTaken marks a write whose name another prompt has in the same place:
// among one owner's prompts, or in the library.
var ErrNameTaken = errors.New("there is a prompt with this name, choose another one")

// Store defines the interface for prompt persistence.
type Store interface {
	// Create persists a new prompt.
	Create(ctx context.Context, p *Prompt) error

	// Get retrieves a non-personal (global or persona) prompt by name, which is
	// globally unique. Returns nil, nil if not found. Personal prompts are
	// per-owner and must be fetched with GetPersonal.
	Get(ctx context.Context, name string) (*Prompt, error)

	// GetPersonal retrieves a personal prompt by its owner and name. Personal
	// names are unique only within an owner, so the owner is required to
	// disambiguate. Returns nil, nil if not found.
	GetPersonal(ctx context.Context, ownerEmail, name string) (*Prompt, error)

	// ListPersonalByName retrieves every personal prompt with the given name,
	// across all owners. Personal names are unique only within an owner, so this
	// may return more than one row; callers with platform-wide visibility (an
	// admin resolving a prompt they did not author) use it to address a personal
	// prompt by name and to disambiguate by owner. Returns an empty slice if none
	// match.
	ListPersonalByName(ctx context.Context, name string) ([]Prompt, error)

	// GetByID retrieves a prompt by ID. Returns nil, nil if not found.
	GetByID(ctx context.Context, id string) (*Prompt, error)

	// Update modifies an existing prompt.
	Update(ctx context.Context, p *Prompt) error

	// Delete removes a prompt by name.
	Delete(ctx context.Context, name string) error

	// DeleteByID removes a prompt by ID.
	DeleteByID(ctx context.Context, id string) error

	// List returns prompts matching the filter.
	List(ctx context.Context, filter ListFilter) ([]Prompt, error)

	// Count returns the number of prompts matching the filter.
	Count(ctx context.Context, filter ListFilter) (int, error)
}

// LinkSuccessor finds the prompt that a change to superseded names, and keeps
// it with p. A change that names none is left as it is.
func LinkSuccessor(ctx context.Context, store Store, before, p *Prompt) error {
	if p.Status != StatusSuperseded || p.SupersededBy == "" || before.Status == StatusSuperseded {
		return nil
	}
	by, err := Successor(ctx, store, p, p.SupersededBy)
	if err != nil {
		return err
	}
	p.SupersededBy, p.SupersededByID = by.Name, by.ID
	return nil
}

// Successor is the prompt that takes the place of p, named by its id or its
// name (#3451): one of the library, or one of the same owner. It has to be
// approved, because the page of the old prompt sends people to it.
func Successor(ctx context.Context, store Store, p *Prompt, named string) (*Prompt, error) {
	found, err := lookUp(ctx, store, p.OwnerEmail, named)
	if err != nil {
		return nil, fmt.Errorf("reading the replacing prompt: %w", err)
	}
	switch {
	case found == nil || !openToAllOf(p, found):
		return nil, fmt.Errorf("there is no prompt %q that everyone who has this one can open: %w", named, ErrNoSuccessor)
	case found.ID == p.ID:
		return nil, fmt.Errorf("a prompt cannot replace itself: %w", ErrNoSuccessor)
	case found.Status != StatusApproved:
		return nil, fmt.Errorf("the prompt %q is not approved: %w", named, ErrNoSuccessor)
	}
	return found, nil
}

// lookUp finds a prompt by its name in the library, its name among those of
// owner, or its id.
func lookUp(ctx context.Context, store Store, owner, named string) (*Prompt, error) {
	found, err := store.Get(ctx, named)
	if err != nil || found != nil {
		return found, err
	}
	found, err = store.GetPersonal(ctx, owner, named)
	if err != nil || found != nil {
		return found, err
	}
	return store.GetByID(ctx, named)
}

// OwnedBy reports whether the prompt is the person's at an address, however
// either is written (#3617). A prompt without an owner is nobody's.
func (p *Prompt) OwnedBy(email string) bool { return user.SameAddress(p.OwnerEmail, email) }

// openToAllOf reports whether everyone who has p can open other: a personal
// prompt opens for its owner alone.
func openToAllOf(p, other *Prompt) bool {
	return other.Scope != ScopePersonal || p.Scope == ScopePersonal && other.OwnedBy(p.OwnerEmail)
}

// ErrNoSuccessor marks a replacing prompt that cannot take the place.
var ErrNoSuccessor = errors.New("choose an approved prompt")
