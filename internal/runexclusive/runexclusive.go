// Package runexclusive is whether a script's runs may overlap: the setting
// a script carries and the run queue reads (#1986, #2209).
package runexclusive

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Mode is whether a script's runs may overlap (#1986, #2209): the
// setting a script carries and the run queue reads.
type Mode string

// The modes. The zero value is off.
const (
	// Off lets runs overlap.
	Off Mode = "off"
	// Refuse holds the script to one open run and refuses another.
	Refuse Mode = "refuse"
	// Queue accepts another run and holds it pending until no other
	// run of the script is running.
	Queue Mode = "queue"
)

// Parse reads a mode from any form a caller sends it in: the mode's
// name, or a boolean, which is what the setting was before it had a third
// value (true is refuse, false is off).
func Parse(v any) (Mode, error) {
	switch val := v.(type) {
	case bool:
		if val {
			return Refuse, nil
		}
		return Off, nil
	case string:
		switch m := Mode(strings.ToLower(strings.TrimSpace(val))); m {
		case Off, Refuse, Queue:
			return m, nil
		case "true":
			return Refuse, nil
		case "false", "":
			return Off, nil
		}
	}
	return "", fmt.Errorf(`exclusive must be "off", "refuse" or "queue" (true and false are read as refuse and off); got %v`, v)
}

// Or is the mode, with the zero value read as off.
func (m Mode) Or() Mode {
	if m == "" {
		return Off
	}
	return m
}

// UnmarshalJSON reads the mode in every form Parse takes.
func (m *Mode) UnmarshalJSON(b []byte) error {
	var raw any
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("exclusive: %w", err)
	}
	parsed, err := Parse(raw)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// MarshalJSON writes the mode's name, off for the zero value.
func (m Mode) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(m.Or())) //nolint:wrapcheck // a string always marshals
}
