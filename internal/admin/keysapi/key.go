package keysapi

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
)

// PersonaRef is a persona by name.
type PersonaRef struct {
	Name        string `json:"name" example:"sales"`
	DisplayName string `json:"display_name" example:"Sales"`
}

// Access is what a key can do.
type Access struct {
	Personas []PersonaRef `json:"personas"`
	personaaccess.Use
	// Administrator is a key that can do everything here.
	Administrator bool `json:"administrator,omitempty"`
	// Nothing says why it can use nothing, absent when it can use something.
	Nothing string `json:"nothing,omitempty" enums:"no_persona,owner_no_persona,external_persona,owner_unknown,not_confirmed"`
}

// Owner is the person a key belongs to.
type Owner struct {
	Email     string `json:"email" example:"dana@example.com"`
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`
	NoAccess  bool   `json:"no_access,omitempty"`
}

// Key is one key. It never holds its value, which the platform does not have.
type Key struct {
	// ID is this key's own: a key made later under the same name has another.
	// Absent for a key of the configuration file.
	ID   string `json:"id,omitempty" example:"0e7c4f0a-1f0e-4a5e-8a53-1f2f3f1c9a10"`
	Name string `json:"name" example:"nightly-export"`
	// Label is the name its owner chose, of a key somebody made for
	// themselves.
	Label       string `json:"label" example:"nightly-export"`
	Description string `json:"description"`
	BelongsTo   string `json:"belongs_to" enums:"person,program"`
	Owner       *Owner `json:"owner,omitempty"`
	// Contact is whom to ask about a program's key.
	Contact string `json:"contact,omitempty" example:"exports@example.com"`
	// Roles are the key's own; empty on a person's key that has what they have.
	Roles     []string   `json:"roles"`
	Access    Access     `json:"access"`
	State     string     `json:"state" enums:"ended,owner_no_access,nothing,ends_soon,works"`
	SetIn     string     `json:"set_in" enums:"portal,file"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Attributes are the fixed values the key carries.
	Attributes map[string]string `json:"attributes,omitempty"`
	LastUsedAt *time.Time        `json:"last_used_at,omitempty"`
	// UseKnownSince is from when uses are recorded, absent when that is all of
	// the key's time: with no last use it may then have been used before.
	UseKnownSince *time.Time `json:"use_known_since,omitempty"`
	// Calls is how many calls were made with it in the last 7 days.
	Calls int `json:"calls" example:"312"`
	// CreatedAt and CreatedBy are absent for a key of the configuration file.
	CreatedAt *time.Time `json:"created_at,omitempty"`
	CreatedBy string     `json:"created_by,omitempty"`
	// Self marks a key its owner made in their own settings.
	Self      bool       `json:"made_by_owner,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	UpdatedBy string     `json:"updated_by,omitempty"`
	// Version goes back in If-Match with a change.
	Version string `json:"version,omitempty" example:"1798112000000000"`
	// Reserved marks a key that is named like one a person makes themselves
	// and is not one. It was made before such names were refused.
	Reserved bool `json:"reserved_name,omitempty"`
	// Address is what a program's key acts under here: shares and projects are
	// given to it.
	Address string `json:"address,omitempty" example:"nightly-export@apikey.local"`
	// Attention is what an administrator should look at. unconfirmed: a person's
	// key that works for nobody, because it was made while their address was
	// not verified. was_contact: a program's key from before v1.200.0 that has a
	// contact address; it acts as itself. Both end with POST
	// /admin/api-keys/{name}/confirm, or when the key is deleted.
	Attention string `json:"attention,omitempty" enums:"unconfirmed,was_contact"`
}
