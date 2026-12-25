package httpjson

import "errors"

// ErrSignInUnavailable is a request whose credential could not be checked. It
// is answered 503, so that a client tries again rather than dropping its
// sign-in.
var ErrSignInUnavailable = errors.New("your sign-in could not be checked just now; try again in a moment")
