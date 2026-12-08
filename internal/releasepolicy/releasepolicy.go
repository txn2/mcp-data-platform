// Package releasepolicy is who may release into an environment (#2938): the
// one setting a site's and an application's environments share, under one
// name and with the same two choices.
package releasepolicy

import (
	"errors"
	"fmt"
)

// The choices of who may release.
const (
	// Anyone is everyone who manages the site or application, with the
	// agents and scripts acting for them.
	Anyone = "anyone"
	// People is people alone: an agent's or a script's release waits on one.
	People = "people"
)

// Key is the setting's name on every surface.
const Key = "who_may_release"

// Description is the setting as a tool's schema describes it.
const Description = "who releases into the environment. anyone: everyone who manages it, agents and scripts included. people: an agent's or " +
	"a script's release waits on a person. An agent may set people; only an administrator sets anyone, in the portal."

// Choices are the values, for a schema's enum.
func Choices() []string { return []string{Anyone, People} }

// ErrNotAgent refuses an agent opening an environment to agents.
var ErrNotAgent = errors.New(Key + " anyone is set by an administrator in the portal, never from an agent's session")

// ErrNotAdmin refuses anyone else opening an environment to agents.
var ErrNotAdmin = errors.New("only an administrator lets agents and scripts release into an environment")

// Check refuses a value that is neither choice.
func Check(v string) error {
	if v != Anyone && v != People {
		return fmt.Errorf(Key+" is %s or %s, not %q", Anyone, People, v)
	}
	return nil
}

// MayChange refuses a change from one choice to another by someone who may
// not make it: anyone who may change the environment may restrict it to
// people, and only an administrator acting themselves opens it. Setting what
// is already set is allowed.
func MayChange(from, to string, admin, agent bool) error {
	switch {
	case to != Anyone || from == Anyone:
		return nil
	case agent:
		return ErrNotAgent
	case !admin:
		return ErrNotAdmin
	}
	return nil
}
