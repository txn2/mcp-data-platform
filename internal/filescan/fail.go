package filescan

import (
	"context"
	"errors"
	"net"
	"syscall"
)

// FailKind is why a scanner did not answer (#3524). People are shown the kind
// and its sentence; the error itself stays in the log.
type FailKind string

// The kinds a failure is one of.
const (
	FailNoName      FailKind = "no_name"
	FailRefused     FailKind = "refused"
	FailTooLong     FailKind = "too_long"
	FailNotAScanner FailKind = "not_a_scanner"
	// FailOther is a failure that is none of those.
	FailOther FailKind = "other"
)

var failSentences = map[FailKind]string{
	FailNoName:      "There is no computer with this name.",
	FailRefused:     "Nothing answers at this address and port.",
	FailTooLong:     "The scanner took too long to answer.",
	FailNotAScanner: "Something answers there, but it is not the scanner ClamAV.",
	FailOther:       "The connection to the scanner failed.",
}

// Sentence is the kind in words for a person.
func (k FailKind) Sentence() string { return failSentences[k] }

// errNotClamd is another server at the address.
var errNotClamd = errors.New("what answers there is not clamd")

// failOf is why a ping failed.
func failOf(err error) FailKind {
	dns, isName := errors.AsType[*net.DNSError](err)
	n, isNet := errors.AsType[net.Error](err)
	switch {
	case errors.Is(err, errNotClamd):
		return FailNotAScanner
	case isName && dns.IsNotFound:
		return FailNoName
	case errors.Is(err, context.DeadlineExceeded), isNet && n.Timeout():
		return FailTooLong
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return FailRefused
	default:
		return FailOther
	}
}
