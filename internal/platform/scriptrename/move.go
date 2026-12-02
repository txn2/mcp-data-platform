package scriptrename

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/persondecide"
)

// Move is an agent's rename as the person is asked about it.
type Move struct {
	ScriptID, From, To string
	// Stamp is approval.RenameStamp of the rename.
	Stamp   string
	Changes []string
}

// KeyPrefix is what every script rename's key starts with.
const KeyPrefix = "script_rename:"

// Key names the rename exactly.
func (m Move) Key() string { return KeyPrefix + m.Stamp }

// Question is what the person is asked.
func (m Move) Question() string {
	parts := append([]string{fmt.Sprintf("An agent asks to rename automation %s, a part of a released application, to %s.", m.From, m.To)}, m.Changes...)
	return strings.Join(append(parts, "Accept to rename it now."), " ")
}

// WaitingError is an agent's rename that waits on the person.
type WaitingError struct{ Move Move }

func (e *WaitingError) Error() string { return "APPROVAL_REQUIRED: " + e.Move.Question() }

// Waiting is the move, which is how internal/persondecide asks the person.
func (e *WaitingError) Waiting() persondecide.Move { return e.Move }

// Result is a rename carried out.
type Result struct {
	ID          string   `json:"id"`
	Name        string   `json:"name" example:"sync-invoices"`
	RenamedFrom string   `json:"renamed_from" example:"sync-invoices-dev"`
	Outputs     int      `json:"outputs" example:"4"`
	Changes     []string `json:"changes"`
}
