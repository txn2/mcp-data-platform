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
	l.Pre = "It does not work until you do."
	if c.Escalated {
		still := count(c.EscalatedAfterHours, "hour")
		l = needsSignIn(c, "still needs a new sign-in")
		l.Subject = "Still not working: the connection " + connectionName(c)
		l.Pre = "Nobody has signed in again for " + still + "."
		l.Paras = []para{say(f.full(c.AuthorizedBy) + " signed this connection in and was told " + still +
			" ago that its access ended. Nobody has signed in again since, so you get this email too.")}
	} else {
		l.Paras = []para{say("The access of this connection ended" + moment(c, f) + ended(c))}
	}
	l.Paras = append(l.Paras, stops("Until someone signs in again, nothing that uses this connection works,",
		" automations included. Nothing else has to be changed."))
	if answered(c) {
		l.After = []string{"Answer of " + server(c) + ": " + c.Reason}
	}
	return l
}

func needsSignIn(c *notification.ConnectionAuth, state string) letter {
	return letter{
		Subject: signInAgain + ": the connection " + connectionName(c), Heading: quoted(c.Name) + " " + state,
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
		return ". It could not be renewed, because the service gave nothing to renew it with."
	case reasonRefreshExpired:
		return ". It could no longer be renewed, because the time for that had passed."
	}
	return ", and " + server(c) + " refused to renew it."
}

// endingLetter is the email some days before a sign-in ends (#3462).
func endingLetter(c *notification.ConnectionAuth, f facts) letter {
	l := needsSignIn(c, "needs a new sign-in soon")
	l.Subject = "Sign in again before " + f.day(c.EndsAt) + ": the connection " + connectionName(c)
	l.Pre = "After that it stops working."
	l.Paras = []para{
		say(f.full(c.AuthorizedBy) + " signed this connection in to " + server(c) + ". That ends " + f.on(c.EndsAt) + ", and it cannot be renewed."),
		stops("Then nothing that uses this connection works,", " automations included, until someone signs in again. "+
			"Signing in before that keeps it working. Nothing else has to be changed."),
	}
	return l
}

// refusedLetter is a connection whose signed request for access is refused
// (#1734): there is nobody to sign in, and the cause is on the other side.
func refusedLetter(c *notification.ConnectionAuth, f facts) letter {
	l := needsSignIn(c, "gets no access")
	l.Subject = "Not working: the connection " + connectionName(c)
	l.Button, l.Do = "Open the connection", "Open it"
	l.Pre = serverFirst(c) + " turned it down."
	first := serverFirst(c) + " turned this connection down" + moment(c, f) + "."
	l.Quote = cut(firstOf(c.Description, c.Reason), quoteLength)
	if l.Quote != "" {
		first += " It said:"
	}
	if c.Description != "" && c.Reason != "" {
		l.After = []string{"Answer of " + server(c) + ": " + c.Reason}
	}
	l.Paras = []para{say(first)}
	l.More = []para{
		say("Signing in again does not help here. The usual reasons are on the other side: the key or the user is not approved there. " +
			"Or the clock of one of the two is wrong."),
		say("The portal tries again each time the connection is used."),
	}
	return l
}
