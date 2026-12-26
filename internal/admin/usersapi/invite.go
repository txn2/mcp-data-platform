package usersapi

import (
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// NewUser is somebody to add.
type NewUser struct {
	Email     string `json:"email" example:"dana@example.com" validate:"required"`
	FirstName string `json:"first_name,omitempty" example:"Dana"`
	LastName  string `json:"last_name,omitempty" example:"Lund"`
}

// NewUsers are people to add, all with the same personas.
type NewUsers struct {
	Users    []NewUser `json:"users"`
	Personas []string  `json:"personas"`
}

// Added is who was added.
type Added struct {
	Added []User `json:"added"`
	// Already are those who were here, and stay as they are.
	Already []Known      `json:"already"`
	Undo    *undo.Ticket `json:"undo,omitempty"`
}

// Known is an address somebody here has.
type Known struct {
	// Asked is the address that was asked about.
	Asked string `json:"asked" example:"dana@example.com"`
	User  User   `json:"user"`
}

// Addresses are addresses to look up.
type Addresses struct {
	Emails []string `json:"emails" example:"dana@example.com"`
}
