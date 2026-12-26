package notifyrender

import (
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Reasons an access ended without the other side being asked.
const (
	reasonNoRefreshToken = "no_refresh_token"
	reasonRefreshExpired = "refresh_expired"
)

// signInAgain is what a connection's emails ask for.
const signInAgain = "Sign in again"

// connectionLetter is a connection that no longer has access (#1694), one
// whose access ends soon (#3462), or one that is refused it (#1734).
func connectionLetter(n notification.Notification, f facts) letter {
	c := n.Payload.Connection
	if c == nil {
		c = &notification.ConnectionAuth{}
	}
	switch {
	case !c.EndsAt.IsZero():
		return endingLetter(c, f)
	case c.SignedAssertion:
		return refusedLetter(c, f)
	}
	l := needsSignIn(c, "needs a new sign-in")
	l.Pre = "The connection does not work until you sign in again."
	if c.Escalated {
		still := count(c.EscalatedAfterHours, "hour")
		l = needsSignIn(c, "still needs a new sign-in")
		l.Subject = "Reminder: sign in again to the connection " + connectionName(c)
		l.Pre = "The connection has not worked for " + still + "."
		l.Paras = []para{say(f.full(c.AuthorizedBy) + " set up this connection and was notified " + still +
			" ago that its access ended. No one has signed in again since then.")}
	} else {
		l.Paras = []para{say("The access of this connection expired" + moment(c, f) + ended(c))}
	}
	l.Paras = append(l.Paras, stops("Everything that uses this connection will fail until someone signs in again,",
		" including automations. No other changes are needed."))
	if answered(c) {
		l.After = []string{"Response from " + server(c) + ": " + c.Reason}
	}
	return l
}

func needsSignIn(c *notification.ConnectionAuth, state string) letter {
	return letter{
		Subject: signInAgain + " to the connection " + connectionName(c), Heading: quoted(c.Name) + " " + state,
		Line: "The connection " + connectionName(c) + " " + state, Button: signInAgain, Do: signInAgain, Needs: true,
	}
}

func connectionName(c *notification.ConnectionAuth) string { return titled(c.Name, shorterName) }

func stops(strong, rest string) para { return say(bold(strong), rest) }

// moment is when an access ended, with a leading space, or nothing.
func moment(c *notification.ConnectionAuth, f facts) string {
	if c.RevokedAt.IsZero() {
		return ""
	}
	return " " + f.on(c.RevokedAt)
}

// answered reports whether the other side was asked and said something.
func answered(c *notification.ConnectionAuth) bool {
	return c.Reason != "" && c.Reason != reasonNoRefreshToken && c.Reason != reasonRefreshExpired
}

// server is the other side's name.
func server(c *notification.ConnectionAuth) string { return firstOf(c.IDPHost, "the service") }

// serverFirst is server at the start of a sentence.
func serverFirst(c *notification.ConnectionAuth) string {
	return firstOf(c.IDPHost, "The service")
}

// ended ends the sentence that says when an access ended with why.
func ended(c *notification.ConnectionAuth) string {
	switch c.Reason {
	case reasonNoRefreshToken:
		return ". It could not be renewed automatically, because the service did not issue a refresh token."
	case reasonRefreshExpired:
		return ". It could not be renewed automatically, because the refresh token has expired."
	}
	return ". " + serverFirst(c) + " refused to renew it."
}

// endingLetter is the email some days before a sign-in ends (#3462).
func endingLetter(c *notification.ConnectionAuth, f facts) letter {
	l := needsSignIn(c, "needs a new sign-in soon")
	l.Subject = "Sign in again before " + f.day(c.EndsAt) + " to keep the connection " + connectionName(c)
	l.Pre = "The connection stops working after that date."
	l.Paras = []para{
		say(f.full(c.AuthorizedBy) + " signed in to " + server(c) + " for this connection. The sign-in expires " + f.on(c.EndsAt) + " and cannot be renewed automatically."),
		stops("After that, everything that uses this connection will fail,", " including automations, until someone signs in again. "+
			"Sign in before then to avoid an interruption. No other changes are needed."),
	}
	return l
}

// refusedLetter is a connection whose signed request for access is refused
// (#1734): there is nobody to sign in, and the cause is on the other side.
func refusedLetter(c *notification.ConnectionAuth, f facts) letter {
	l := needsSignIn(c, "was refused access")
	l.Subject = "Access refused for the connection " + connectionName(c)
	l.Button, l.Do = "Open connection", "Open"
	l.Pre = serverFirst(c) + " refused access."
	first := serverFirst(c) + " refused access for this connection" + moment(c, f) + "."
	l.Quote = cut(firstOf(c.Description, c.Reason), quoteLength)
	if l.Quote != "" {
		first += " The response was:"
	}
	if c.Description != "" && c.Reason != "" {
		l.After = []string{"Response from " + server(c) + ": " + c.Reason}
	}
	l.Paras = []para{say(first)}
	l.More = []para{
		say("Signing in again does not resolve this. Common causes are a key or user that has not been approved by the service, " +
			"or a server clock that is not set correctly."),
		say("The portal retries each time the connection is used."),
	}
	return l
}
