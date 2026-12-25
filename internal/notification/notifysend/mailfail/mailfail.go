// Package mailfail names why a mail server did not take a message (#3504).
// People are shown the kind and its sentence. What the server answered stays in
// the log, which Raw reads it for.
package mailfail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/textproto"
	"strings"

	mail "github.com/wneessen/go-mail"
)

// Kind is why a message was not taken.
type Kind string

// The kinds a failure is one of.
const (
	Unreachable Kind = "unreachable"
	SignIn      Kind = "sign_in"
	Sender      Kind = "sender"
	Recipient   Kind = "recipient"
	Encryption  Kind = "encryption"
	TooLong     Kind = "too_long"
	// Other is a failure that is none of those.
	Other Kind = "other"
)

var sentences = map[Kind]string{
	Unreachable: "No mail server answers at this address and port.",
	SignIn:      "The mail server refused the sign-in name or the password.",
	Sender:      "The mail server does not let this sign-in send from this address.",
	Recipient:   "The mail server does not accept this recipient.",
	Encryption:  "The mail server and this platform could not agree on a protected connection. Check the connection and the port.",
	TooLong:     "The mail server took too long to answer.",
	Other:       "The mail server did not take the message.",
}

// Sentence is the kind in words for a person.
func (k Kind) Sentence() string {
	if s, ok := sentences[k]; ok {
		return s
	}
	return sentences[Other]
}

// Error is a failed send. Its text is the kind's sentence, so that whatever
// keeps or shows the text keeps and shows only that.
type Error struct {
	Kind  Kind
	cause error
}

func (e *Error) Error() string { return e.Kind.Sentence() }

// Unwrap is the error of the transport.
func (e *Error) Unwrap() error { return e.cause }

// Wrap names why err happened; nil stays nil.
func Wrap(err error) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: kindOf(err), cause: err}
}

// Raw is err for the log, with what the mail server answered.
func Raw(err error) string {
	if err == nil {
		return ""
	}
	if e, ok := errors.AsType[*Error](err); ok && e.cause != nil {
		return err.Error() + ": " + e.cause.Error()
	}
	return err.Error()
}

// Of is the kind of a failure whose text was kept, Other for one kept by an
// earlier version.
func Of(text string) Kind {
	for k, s := range sentences {
		if strings.HasSuffix(text, s) {
			return k
		}
	}
	return Other
}

// signInCodes are the answers of a server to a sign-in it refuses.
var signInCodes = map[int]bool{454: true, 530: true, 534: true, 535: true, 538: true}

func kindOf(err error) Kind {
	if send, ok := errors.AsType[*mail.SendError](err); ok {
		switch send.Reason {
		case mail.ErrGetSender, mail.ErrSMTPMailFrom:
			return Sender
		case mail.ErrGetRcpts, mail.ErrSMTPRcptTo:
			return Recipient
		}
		if timedOut(err) {
			return TooLong
		}
		return Other
	}
	return beforeSending(err)
}

// beforeSending is the kind of a failure to connect, to protect the
// connection or to sign in.
func beforeSending(err error) Kind {
	answer, answered := errors.AsType[*textproto.Error](err)
	op, isOp := errors.AsType[*net.OpError](err)
	_, isName := errors.AsType[*net.DNSError](err)
	switch {
	case encryption(err):
		return Encryption
	case answered && signInCodes[answer.Code], strings.Contains(err.Error(), "SMTP AUTH"):
		return SignIn
	case isName, isOp && op.Op == "dial":
		return Unreachable
	case timedOut(err):
		return TooLong
	default:
		return Other
	}
}

func encryption(err error) bool {
	_, record := errors.AsType[tls.RecordHeaderError](err)
	_, alert := errors.AsType[tls.AlertError](err)
	_, verify := errors.AsType[*tls.CertificateVerificationError](err)
	_, authority := errors.AsType[x509.UnknownAuthorityError](err)
	_, host := errors.AsType[x509.HostnameError](err)
	_, invalid := errors.AsType[x509.CertificateInvalidError](err)
	return record || alert || verify || authority || host || invalid || strings.Contains(err.Error(), "STARTTLS")
}

func timedOut(err error) bool {
	n, ok := errors.AsType[net.Error](err)
	return errors.Is(err, context.DeadlineExceeded) || ok && n.Timeout()
}
