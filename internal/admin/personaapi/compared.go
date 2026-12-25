package personaapi

import (
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Compared is one of two personas side by side.
type Compared struct {
	Row
	Rank        Place                `json:"rank"`
	Tools       []string             `json:"tools"`
	Connections []string             `json:"connections"`
	Portal      persona.PortalAccess `json:"portal"`
	Sharing     bool                 `json:"sharing"`
	Messages    bool                 `json:"messages"`
	APIRules    int                  `json:"api_rules"`
	// OwnDescription and OwnInstructions say whether it has texts of its own.
	OwnDescription  bool `json:"own_description"`
	OwnInstructions bool `json:"own_instructions"`
}

// Place is where a persona stands in the order that decides.
type Place struct {
	Position int `json:"position" example:"4"`
	Of       int `json:"of" example:"8"`
}

// Comparison is two personas side by side.
type Comparison struct {
	A Compared `json:"a"`
	B Compared `json:"b"`
}
