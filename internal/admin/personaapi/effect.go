package personaapi

import (
	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
)

// Lists are what is gained and lost by a change.
type Lists struct {
	Gains []string `json:"gains"`
	Loses []string `json:"loses"`
}

// Effect is what a change would do.
type Effect struct {
	// Refused says why it cannot be saved, empty when it can.
	Refused string `json:"refused,omitempty"`
	// People have the persona afterwards.
	People int `json:"people" example:"31"`
	Moved
	// ByHand counts those added by hand among them.
	ByHand int `json:"by_hand" example:"5"`
	// Administrators are how many there are now and afterwards.
	AdministratorsNow   int `json:"administrators_now" example:"3"`
	AdministratorsAfter int `json:"administrators_after" example:"3"`
	// GivenBy are the roles of the persona afterwards.
	GivenBy []GivenBy `json:"given_by"`
	// Use is what its people can use afterwards, and what they gain and lose.
	Use         personaaccess.Use `json:"use"`
	Tools       Lists             `json:"tools"`
	Connections Lists             `json:"connections"`
	// BeforeAdministrator come before the administrator persona afterwards and
	// do not now.
	BeforeAdministrator []Ref `json:"before_administrator"`
	// Renumbered are other personas that get a new number to make place, and
	// FromFile those of them that then no longer follow the configuration file.
	Renumbered []Ref `json:"renumbered"`
	FromFile   []Ref `json:"from_file"`
}

// New is a new persona.
type New struct {
	Name        string `json:"name" example:"warehouse-team" validate:"required"`
	DisplayName string `json:"display_name" example:"Warehouse team" validate:"required"`
	Description string `json:"description"`
	For         string `json:"for" example:"internal"`
	// From is a persona whose rules, texts and portal settings it starts with.
	From  string   `json:"from,omitempty" example:"analyst"`
	Roles []string `json:"roles"`
}

// Available says whether a name can be used, and why not.
type Available struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"A persona with this name already exists."`
	// References are what an earlier persona of this name left behind and the
	// new one gets at once: the people it was given to by hand, shares,
	// automations and secrets. Left out when there is nothing.
	References *personaaccess.References `json:"references,omitempty"`
}

// PeopleInput are people to add.
type PeopleInput struct {
	People []string `json:"people" example:"dana@example.com" validate:"required"`
}
