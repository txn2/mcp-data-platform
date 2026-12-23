package connoauthapi

import (
	"context"
	"net/url"

	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
)

// signInIssuer is the authorization server a sign-in is started at and whether
// it always names itself in its answer (RFC 9207): known only for a client the
// platform registered itself (#3249).
func signInIssuer(cfg connoauth.Config) (issuer string, required bool) {
	if cfg.Registration == nil {
		return "", false
	}
	return cfg.Registration.Issuer, cfg.Registration.IssRequired
}

// answersFrom reports whether the callback's query came from the authorization
// server the sign-in was started at: the iss it carries is that server's, and
// it carries one when that server always does. A sign-in whose issuer is not
// known is not judged.
func answersFrom(pending *pkcestore.State, q url.Values) bool {
	if pending.Issuer == "" {
		return true
	}
	if !q.Has("iss") {
		return !pending.IssRequired
	}
	return q.Get("iss") == pending.Issuer
}

// codeInvalidClient is the authorization server's answer for a client it does
// not know (RFC 6749 section 5.2).
const codeInvalidClient = "invalid_client"

// clientForgotten reports whether the authorization server's last word on the
// connection's client was that it does not know it: nothing newer registered
// one or used it.
func (h *handler) clientForgotten(ctx context.Context, kind, name string) bool {
	if h.cfg.AuthEventStore == nil {
		return false
	}
	events, err := h.cfg.AuthEventStore.List(ctx, authevents.Filter{Kind: kind, Name: name, Limit: 30})
	if err != nil {
		return false
	}
	for _, ev := range events {
		switch ev.Type {
		case authevents.TypeClientRegistered, authevents.TypeConnectCompleted, authevents.TypeRefreshSucceeded:
			return false
		case authevents.TypeRefreshFailedRevoked, authevents.TypeTokenDeletedRevoked:
			return extractRevocationReason(ev) == codeInvalidClient
		}
	}
	return false
}
