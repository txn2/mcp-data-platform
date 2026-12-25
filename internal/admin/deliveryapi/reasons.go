package deliveryapi

import (
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Reason is a kind of failure, in words for a person.
type Reason struct {
	Value string `json:"value" example:"no_answer"`
	Name  string `json:"name" example:"The mail server does not answer"`
	// Help is what to do about it.
	Help string `json:"help,omitempty" example:"Check the server in the settings, and whether it is running."`
	// Where is the place that helps: email, channels or person. Empty when
	// there is none.
	Where string `json:"where,omitempty" example:"email" enums:"email,channels,person"`

	// is the condition on a message's last error, more than one joined by OR.
	is []string
}

const (
	inEmail    = "email"
	inChannels = "channels"
	atPerson   = "person"

	// toChannel is a message to a channel's service. An email channel's
	// messages are addressed to people.
	toChannel = `n.recipient LIKE 'channel:%'`
)

// said is that a message's error holds a text, % standing for anything.
func said(text string) string { return "n.last_error LIKE " + pq.QuoteLiteral(text) }

func mailSaid(k mailfail.Kind) string { return said("%" + k.Sentence()) }

// Reasons are the kinds of failure. The first that fits is a message's. The
// texts a mail server gave are of messages that failed before the platform
// kept a sentence instead.
var Reasons = []Reason{
	{Value: "channel_gone", Name: "The channel was deleted", Help: "Choose another channel in the automation.", Where: inChannels, is: []string{said(`channel "%" no longer exists`)}},
	{Value: "channel_off", Name: "The channel is turned off", Help: "Turn the channel on, then send it again.", Where: inChannels, is: []string{said(`channel "%" is disabled`)}},
	{Value: "expired", Name: "Not sent within 7 days", Help: "It waited because no mail server was set up or turned on.", Where: inEmail, is: []string{said("not sent within % days")}},
	{Value: "file", Name: "A file in it was not found clean", Help: "Check the file, then send it again.", is: []string{said("attachment % was not sent: %")}},
	{
		Value: "channel_no_answer", Name: "The channel’s service does not answer", Help: "Check the connection that the channel uses.", Where: inChannels,
		is: []string{toChannel + " AND " + said("%reaching the upstream%")},
	},
	{Value: "channel_refused", Name: "The channel’s service refused it", Help: "Check the connection that the channel uses.", Where: inChannels, is: []string{toChannel}},
	{
		Value: "address", Name: "The mail server refused the address", Help: "Check the address in the person’s account.", Where: atPerson,
		is: []string{mailSaid(mailfail.Recipient), said("%: 550 5.1%")},
	},
	{Value: "sign_in", Name: "The mail server refused the sign-in", Help: "Enter the password of the mail server again.", Where: inEmail, is: []string{mailSaid(mailfail.SignIn), said("%: 535 %")}},
	{
		Value: "no_answer", Name: "The mail server does not answer", Help: "Check the server in the settings, and whether it is running.", Where: inEmail,
		is: []string{mailSaid(mailfail.Unreachable), mailSaid(mailfail.TooLong), said("%dial tcp%"), said("%i/o timeout%")},
	},
	{Value: "sender", Name: "The mail server refused the sender", Help: "Check the address that emails are sent from.", Where: inEmail, is: []string{mailSaid(mailfail.Sender)}},
	{Value: "encryption", Name: "The connection to the mail server could not be protected", Help: "Check the connection and the port in the settings.", Where: inEmail, is: []string{mailSaid(mailfail.Encryption)}},
	{Value: otherReason, Name: "Another reason", Help: "The log of the server says more."},
}

const otherReason = "other"

func reasonOf(value string) (Reason, bool) {
	for _, r := range Reasons {
		if r.Value == value {
			return r, true
		}
	}
	return Reason{}, false
}

// reasonSQL is the reason of a message's last error, empty for one without.
var reasonSQL = func() string {
	var b strings.Builder
	_, _ = b.WriteString("CASE WHEN n.last_error = '' THEN ''")
	for _, r := range Reasons {
		if len(r.is) > 0 {
			_, _ = b.WriteString(" WHEN " + strings.Join(r.is, " OR ") + " THEN " + pq.QuoteLiteral(r.Value))
		}
	}
	_, _ = b.WriteString(" ELSE '" + otherReason + "' END")
	return b.String()
}()

// failedFor is the reason of a message that was not sent, empty for another.
var failedFor = "CASE WHEN n.status = 'failed' THEN " + reasonSQL + " ELSE '' END"

// refusals are why a message cannot be sent again.
var refusals = map[string]string{
	"not_failed": "It did not fail.",
	"gone":       "Its channel was deleted.",
	"off":        "Its channel is turned off.",
	"no_access":  "The person has no access any more.",
	"message":    "The message it is about was deleted.",
	"decided":    "The request it is about was decided since.",
}

// refusalSQL is the key of refusals for a message, empty for one that can be
// sent again. A deleted message's text and an answered request must not go out
// late: the same rules hold for messages that still wait.
var refusalSQL = `CASE WHEN n.status <> 'failed' THEN 'not_failed'
	WHEN ` + toChannel + ` AND c.name IS NULL THEN 'gone'
	WHEN ` + toChannel + ` AND NOT c.enabled THEN 'off'
	WHEN COALESCE(u.no_access, FALSE) THEN 'no_access'
	WHEN COALESCE(n.payload->>'event_id', '') <> '' AND NOT EXISTS
		(SELECT 1 FROM portal_thread_events e WHERE e.id = n.payload->>'event_id' AND e.deleted_at IS NULL) THEN 'message'
	WHEN n.payload->>'kind' = '` + notification.KindApprovalRequest + `' AND NOT EXISTS
		(SELECT 1 FROM approval_requests a WHERE a.id = n.payload->>'item_id' AND a.status = 'pending') THEN 'decided'
	ELSE '' END`
