package several

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// MaxScripts is how many scripts one call takes, named or found by
// application.
const MaxScripts = 20

// Named are the arguments that name several scripts, which manage_script's
// input embeds.
type Named struct {
	Names   Names `json:"names,omitempty"`
	Scripts List  `json:"scripts,omitempty"`
}

// Given reports whether a call names several scripts at all.
func (n Named) Given() bool { return n.Names != nil || n.Scripts != nil }

// Names is a list of scripts by name or reference as a caller sends it: an
// array, a string holding the array as JSON, or one name.
type Names []string

// UnmarshalJSON reads any of the three.
func (n *Names) UnmarshalJSON(raw []byte) error {
	raw, one := listText(raw)
	if one != "" {
		*n = Names{one}
		return nil
	}
	if err := json.Unmarshal(raw, (*[]string)(n)); err != nil {
		return fmt.Errorf(`names is a list of script names, such as ["orders-rollup", "orders-export"]: %w`, err)
	}
	return nil
}

// Entry is one script of a patch with edits of its own.
type Entry struct {
	Name        string           `json:"name"`
	OwnerEmail  string           `json:"owner_email,omitempty"`
	Edits       []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion int              `json:"base_version,omitempty"`
}

// List is a list of scripts each with its own edits: an array, or a string
// holding the array as JSON.
type List []Entry

// UnmarshalJSON reads either.
func (l *List) UnmarshalJSON(raw []byte) error {
	raw, _ = listText(raw)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode((*[]Entry)(l))
	if err == nil && dec.More() {
		err = errors.New("there is more after the list")
	}
	if err != nil {
		return fmt.Errorf(`scripts is a list of scripts each with its own edits, such as [{"name": "orders-rollup", "edits": [...]}]: %w`, err)
	}
	return nil
}

// listText is the JSON of a list, taken out of the string that may hold it,
// or the one word a string that holds no list is.
func listText(raw []byte) (list []byte, one string) {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return raw, ""
	}
	if text = strings.TrimSpace(text); strings.HasPrefix(text, "[") {
		return []byte(text), ""
	}
	return raw, text
}

// Properties are the arguments' schemas, for manage_script's own.
func Properties() map[string]any {
	const typ, desc, prop, items, text = "type", "description", "properties", "items", "string"
	list := []string{"array", text}
	return map[string]any{
		"names": map[string]any{
			typ: list, items: map[string]any{typ: text},
			desc: fmt.Sprintf("For locate and patch in place of name: up to %d scripts, by name or mcp:script:<id>, as a list or the list as a string of JSON. "+
				"locate answers the matches grouped by script, with their total; limit holds over the whole call. "+
				"patch makes the same edits to every one with one change_summary and user_agreed: each passes the gates of its own patch, and either all are saved or none is. "+
				"The answer says which would be refused and why, and dry_run saves nothing. A refused call keeps no pending change: send it whole again.", MaxScripts),
		},
		fieldScripts: map[string]any{
			typ: list, items: map[string]any{
				typ: "object", "required": []string{fieldName}, "additionalProperties": false,
				prop: map[string]any{
					fieldName: map[string]any{typ: text}, "owner_email": map[string]any{typ: text},
					"base_version": map[string]any{typ: "integer"},
					"edits":        textpatch.PropertiesMap()["edits"],
				},
			},
			desc: "For patch and locate in place of names: the scripts, each with edits of its own, such as [{\"name\": \"orders-rollup\", \"edits\": [...]}], as a list or the list as a string of JSON.",
		},
	}
}
