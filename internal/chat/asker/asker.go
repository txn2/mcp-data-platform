// Package asker is who asks for something of a chat: a person by themselves, their
// assistant, or a program with their key (#3602, #3603, #3605).
package asker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Asker is who asks.
type Asker struct {
	// Email is their address, in lower case.
	Email string
	// Themselves is set where they signed in themselves, which their chats with people
	// open for.
	Themselves bool
	// With is what writes for them, "" for themselves.
	With string
	// GoesOn is set where they told what writes for them to go on.
	GoesOn bool
}

// Who is refused.
var (
	ErrNoAddress = errors.New("chats are for people: this sign-in has no address")
	// ErrByTool answers a tool that is not manage_chat, and an automation.
	ErrByTool = errors.New("chats are read and written with manage_chat, by a person's own assistant; an automation or another tool does neither")
)

// What a message says it was sent with.
const (
	// AnAssistant is where the assistant gave no name.
	AnAssistant = "an assistant"
	// AProgram is a program with a person's key.
	AProgram = "an API key"
)

// maxClient is how long the name of an assistant is that a message shows.
const maxClient = 60

// Via says that a request is made by manage_chat, and how its caller signed in. A
// request served in this process carries it in its context, where nothing that
// arrives over the network can put it.
type Via struct {
	// Client is what the assistant calls itself, "" where it does not say.
	Client string
	// AuthType and KeyID are how the caller of the tool signed in.
	AuthType, KeyID string
	GoesOn          bool
}

type viaKey struct{}

// WithVia returns ctx for a request that manage_chat makes.
func WithVia(ctx context.Context, v Via) context.Context {
	return context.WithValue(ctx, viaKey{}, v)
}

// Of is who makes the request on ctx, which the portal's gate admitted.
func Of(ctx context.Context, db *sql.DB) (Asker, error) {
	u := access.GetUser(ctx)
	if u == nil || strings.TrimSpace(u.Email) == "" {
		return Asker{}, ErrNoAddress
	}
	signedIn, key := u.AuthType, u.APIKeyID
	via, viaTool := ctx.Value(viaKey{}).(Via)
	if selfcall.ByRun(ctx) || selfcall.ByTool(ctx) && !viaTool {
		return Asker{}, ErrByTool
	}
	a := Asker{Email: strings.ToLower(strings.TrimSpace(u.Email))}
	if viaTool {
		signedIn, key, a.GoesOn = via.AuthType, via.KeyID, via.GoesOn
		a.With = clientName(via.Client)
	}
	if access.InPerson(ctx) != "" {
		a.Themselves = true
		return a, nil
	}
	if !viaTool {
		a.With = AProgram
	}
	var err error
	a.Themselves, err = signedInThemselves(ctx, db, a.Email, signedIn, key)
	return a, err
}

// Assistant reports whether the person's assistant asks, and not a program or they.
func (a Asker) Assistant() bool { return a.With != "" && a.With != AProgram }

func clientName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, name)), " ")
	if name == "" || strings.EqualFold(name, AProgram) {
		return AnAssistant
	}
	if r := []rune(name); len(r) > maxClient {
		return string(r[:maxClient])
	}
	return name
}

// signedInThemselves reports whether a sign-in, other than one in a browser, is the
// person's own. An API key is where they made it for themselves: one that an
// administrator made or renewed for them is the administrator's, and one of the
// configuration file is nobody's. Any way to sign in that is not named here is not
// their own.
func signedInThemselves(ctx context.Context, db *sql.DB, email, authType, keyID string) (bool, error) {
	switch authType {
	case middleware.AuthTypeOIDC, middleware.AuthTypeOAuth:
		return true, nil
	case middleware.AuthTypeAPIKey:
		if keyID == "" {
			return false, nil
		}
		return madeOwnKey(ctx, db, email, keyID)
	}
	return false, nil
}

// madeOwnKeySQL leaves out a key that is older than the person: somebody else had their
// address before them, and made it.
const madeOwnKeySQL = `SELECT EXISTS (SELECT 1 FROM api_keys k JOIN users u ON u.email = $2
	WHERE k.id::TEXT = $1 AND LOWER(k.user_email) = $2 AND LOWER(k.created_by) = $2 AND k.created_at >= u.created_at)`

func madeOwnKey(ctx context.Context, db *sql.DB, email, keyID string) (bool, error) {
	var own bool
	if err := db.QueryRowContext(ctx, madeOwnKeySQL, keyID, email).Scan(&own); err != nil {
		return false, fmt.Errorf("reading who made an API key: %w", err)
	}
	return own, nil
}
