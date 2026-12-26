package views

import (
	"errors"
	"fmt"
)

// InvalidError is a definition or share refused for what it says. Its text
// names what is wrong, so the portal and an agent can show it as it is.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalidf(format string, args ...any) error {
	return &InvalidError{msg: fmt.Sprintf(format, args...)}
}

// Refusals a definition is checked against.
var (
	ErrNameRequired error = &InvalidError{msg: "enter a name for the view"}
	ErrNotFound           = errors.New("view not found")
)
