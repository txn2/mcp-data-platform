package personaapi

import (
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// About is what a persona is.
type About struct {
	DisplayName string `json:"display_name" example:"Analyst"`
	Description string `json:"description"`
	// For is internal, external or program.
	For string `json:"for" example:"internal"`
}

// OwnText is a text of the persona and how it is used.
type OwnText struct {
	Mode string `json:"mode" example:"add"`
	Text string `json:"text"`
}

// Rules are the tool and connection rules.
type Rules struct {
	AllowTools       []string `json:"allow_tools"`
	DenyTools        []string `json:"deny_tools"`
	AllowConnections []string `json:"allow_connections"`
	DenyConnections  []string `json:"deny_connections"`
}

// Portal is what its people do in the portal and with others.
type Portal struct {
	Portal   persona.PortalAccess `json:"portal"`
	Sharing  bool                 `json:"sharing"`
	Messages bool                 `json:"messages"`
}

// Order is where the persona stands: after another, or first when After is
// empty.
type Order struct {
	After string `json:"after" example:"engineer"`
}
