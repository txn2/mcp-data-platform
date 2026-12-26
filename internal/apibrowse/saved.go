package apibrowse

import (
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/callsent"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// Values are what a call sends; see callsent.
type Values = callsent.Values

// Saved is a call that worked and that somebody chose as an example.
type Saved struct {
	Name        string `json:"name" example:"Read an order for a complaint"`
	Description string `json:"description,omitempty" example:"Used to answer a customer."`
	CreatedBy   string `json:"created_by,omitempty" example:"jordan@example.com"`
	// Values are what the call sent, which the person who published it was
	// shown. Missing when they left them out, and for an example published
	// before they were asked.
	Values *Values `json:"values,omitempty"`
}

func saved(examples []catalog.Example, op Op) []Saved {
	out := make([]Saved, len(examples))
	for i, e := range examples {
		out[i] = Saved{
			Name: e.Name, Description: e.Description, CreatedBy: e.CreatedBy,
			Values: callsent.Kept(e.Sent, e.CallRecordID, op.Path),
		}
	}
	return out
}
