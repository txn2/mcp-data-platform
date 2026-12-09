package oauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// unsafeSchemes run or read something in the browser in place of opening the
// client the code is for.
var unsafeSchemes = map[string]bool{"javascript": true, "data": true, "vbscript": true, "file": true, "blob": true, "about": true, "view-source": true}

// CheckRedirectURI refuses a redirect URI an administrator may not register
// for a client: one a browser and a parser read differently, a pattern, plain
// http anywhere but the person's own machine, or a scheme that opens no client.
func CheckRedirectURI(uri string) error {
	u, ok := redirectShape(uri)
	switch {
	case !ok:
		return errors.New("it is not a full address such as https://app.example.com/callback, with no user name, fragment, space or backslash")
	case strings.Contains(uri, "*"):
		return errors.New("a redirect URI is one address: it cannot hold *")
	case u.Scheme == schemeHTTP && !isLoopbackURI(uri):
		return errors.New("it must start with https:// unless it is on localhost")
	case unsafeSchemes[strings.ToLower(u.Scheme)]:
		return fmt.Errorf("a %s: address cannot be a redirect URI", u.Scheme)
	}
	return nil
}

// ClientRevoked reports whether the client a token was issued to may no longer
// use it. A store that could not be read is an error, never an answer.
func (s *Server) ClientRevoked(ctx context.Context, clientID string) (bool, error) {
	_, err := s.storage.GetClient(ctx, clientID)
	if errors.Is(err, ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the client: %w", err)
	}
	return false, nil
}
