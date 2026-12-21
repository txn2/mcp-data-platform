package secretref

import (
	"errors"
	"fmt"
	"sync"
)

// WaitingError refuses a use of a stored secret an administrator created and
// has not entered a value for (#3199). It is returned before anything is
// sent or opened, and names only the secret and the connection, so every
// surface can show it as it is.
type WaitingError struct {
	// Secret is the secret's name.
	Secret string
	// Connection is the connection that needs it, "" for a secret the
	// platform uses itself.
	Connection string
}

// Error implements error.
func (e *WaitingError) Error() string {
	if e.Connection == "" {
		return fmt.Sprintf("secret %s has no value yet. An administrator enters it under Admin, Secrets.", e.Secret)
	}
	return fmt.Sprintf("%s was not called: its secret %s has no value yet. An administrator enters it under Admin, Secrets.", e.Connection, e.Secret)
}

// Waiting is the refusal of a secret with no value in err's chain, without
// what each layer wrapped around it, or nil when err is something else.
func Waiting(err error) error {
	if w, ok := errors.AsType[*WaitingError](err); ok {
		return w
	}
	return nil
}

// Plain is err as its caller reads it: a refusal of a secret with no value yet
// without what each layer wrapped around it, since nothing those layers do
// was attempted, and any other error as it is.
func Plain(err error) error {
	if waiting := Waiting(err); waiting != nil {
		return waiting
	}
	return err
}

// WaitingConnections are the connections of one toolkit that has no client
// for them because a secret they name has no value yet. A kind that reads its
// credential once, as it builds its client, notes here what each build found,
// so a call naming the connection is told why it is not served rather than
// that it does not exist. The zero value is ready to use.
type WaitingConnections struct {
	mu     sync.RWMutex
	byName map[string]*WaitingError
}

// Note records what building name's client ended with: the secret it waits
// for when err is a WaitingError, and otherwise that it waits for none.
func (w *WaitingConnections) Note(name string, err error) {
	waiting, ok := errors.AsType[*WaitingError](err)
	w.mu.Lock()
	defer w.mu.Unlock()
	if !ok {
		delete(w.byName, name)
		return
	}
	if w.byName == nil {
		w.byName = make(map[string]*WaitingError)
	}
	w.byName[name] = waiting
}

// Of is the refusal of a call to name while it waits, nil when it does not.
func (w *WaitingConnections) Of(name string) error {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if err, ok := w.byName[name]; ok {
		return err
	}
	return nil
}
