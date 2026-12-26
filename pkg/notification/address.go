package notification

import (
	"fmt"
	"net/mail"
	"strings"
	"unicode"
)

// NormalizeAddress reduces an email address to its comparison and storage
// form: the bare address, lowercased, with any display name stripped.
// "Display Name <User@Example.com>" and " user@example.com " both yield
// "user@example.com". A value that does not parse as an address falls back to
// trimmed-and-lowercased, so a malformed address still compares equal to
// itself.
//
// Every address that reaches the queue passes through here, so the
// self-notification check, recipient de-duplication, and the preference
// lookup all agree on which strings name the same person regardless of the
// shape each store happens to hold.
func NormalizeAddress(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if addr, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(strings.TrimSpace(addr.Address))
	}
	return strings.ToLower(s)
}

// syntheticAPIKeyDomain is the domain pkg/auth mints an address in for an API
// key that configured none (auth.SyntheticEmailDomain). It is duplicated here
// rather than imported: pkg/notification is a lower-level domain than pkg/auth
// and must not depend on it for a string. A test asserts the two agree, so the
// copies cannot drift silently.
const syntheticAPIKeyDomain = "apikey.local"

// unverifiedDomain is auth.UnverifiedEmailDomain, for the same reason and with
// the same test: a person whose identity provider has not verified their
// address has one here, and mail to what they stated could reach somebody else.
const unverifiedDomain = "unverified.local"

// Deliverable reports whether an address is one the platform should ever try to
// send mail to (#1345).
//
// It is not a deliverability oracle and makes no claim about addresses in
// general: it recognizes the domains the platform mints for itself. An API key
// that is not a person's authenticates as name@apikey.local, which is an
// identity rather than a mailbox. That address becomes an asset's owner_email
// when an agent saves an asset under the key, and the owner is an unconditional
// recipient of feedback on their asset, so without this check every comment on
// an agent-produced asset queues a message no MX will ever accept -- five retry
// attempts, then a failed row that buries the genuine failures in the admin
// delivery history.
func Deliverable(addr string) bool {
	addr = NormalizeAddress(addr)
	if addr == "" {
		return false
	}
	at := strings.LastIndex(addr, "@")
	return at < 0 || addr[at+1:] != syntheticAPIKeyDomain && addr[at+1:] != unverifiedDomain
}

// MaxReplyToBytes bounds a Reply-To address: the longest path RFC 5321
// allows a mailbox (#2903).
const MaxReplyToBytes = 254

// ReplyToError is why a value cannot be a message's Reply-To. Its reason
// never repeats the value: a form visitor typed it, and it may hold the very
// line break that made it unusable.
type ReplyToError struct {
	// Reason completes "reply_to ...": "held a line break".
	Reason string
}

func (e *ReplyToError) Error() string { return "reply_to " + e.Reason }

// ReplyTo reads a value as a message's Reply-To: one bare address, with no
// display name, no angle brackets, no list, no line break and no character
// that is not printable, at most MaxReplyToBytes (#2903). The value often
// comes from a public form, and it is written into a mail header, so anything
// past one plain address is refused rather than repaired. An empty value is
// no Reply-To and no error.
func ReplyTo(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if reason := replyToShape(s); reason != "" {
		return "", &ReplyToError{Reason: reason}
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s {
		return "", &ReplyToError{Reason: "is not an email address"}
	}
	return s, nil
}

// replyToShape names what disqualifies a value before it is parsed, or
// returns empty.
func replyToShape(s string) string {
	switch {
	case strings.ContainsAny(s, "\r\n"):
		return "held a line break"
	case len(s) > MaxReplyToBytes:
		return fmt.Sprintf("is longer than %d characters", MaxReplyToBytes)
	case strings.ContainsAny(s, ",;"):
		return "held more than one address"
	case strings.ContainsAny(s, "<>\""):
		return "held a name or angle brackets; give the address alone"
	case strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0:
		return "held a character that is not printable"
	default:
		return ""
	}
}
