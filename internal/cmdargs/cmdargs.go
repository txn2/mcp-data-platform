// Package cmdargs refuses an argument that the command of a call does not read
// (#3688). A tool with one input for many commands publishes every argument to
// all of them, so an argument of another command passes the schema; ignored, it
// leaves the caller believing that it had its effect.
package cmdargs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Table is the commands that read each argument, by the argument's name.
type Table map[string][]string

// Refusal is why a call of command cannot be answered as it was sent, "" when
// the command reads all that raw holds. It names arguments and never a value:
// one can hold what is private. An argument sent as null is not sent, and one
// the table does not know is the schema's to refuse.
func (t Table) Refusal(command string, raw json.RawMessage) string {
	var sent map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &sent) != nil {
		return ""
	}
	var said []string
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		commands, known := t[name]
		if !known || slices.Contains(commands, command) || bytes.Equal(bytes.TrimSpace(sent[name]), []byte("null")) {
			continue
		}
		said = append(said, fmt.Sprintf("%s does not take %s, which is for %s", command, name, listed(commands)))
	}
	if len(said) == 0 {
		return ""
	}
	return strings.Join(said, "; ") + ". Nothing was done: send the call again without it."
}

// Only is Refusal for one command of a tool that keeps no table: reads is what
// the command takes, and schema every argument the tool publishes. One that
// neither names is the schema's to refuse.
func Only(command string, reads, schema []string, raw json.RawMessage) string {
	var sent map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &sent) != nil {
		return ""
	}
	var extra []string
	for name, value := range sent {
		if slices.Contains(schema, name) && !slices.Contains(reads, name) && !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			extra = append(extra, name)
		}
	}
	if len(extra) == 0 {
		return ""
	}
	return fmt.Sprintf("%s does not take %s; it takes %s. Nothing was done: send the call again without it.", command, listed(extra), listed(reads))
}

// listed is names as a sentence lists them.
func listed(names []string) string {
	names = slices.Sorted(slices.Values(names))
	last := len(names) - 1
	if last < 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}
