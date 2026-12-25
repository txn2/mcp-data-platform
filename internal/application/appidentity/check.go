package appidentity

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// What a check of a sign-in service finds (#3372).
const (
	// CheckFound is an address a sign-in service answers at.
	CheckFound = "found"
	// CheckWorks is a client ID and a secret the service accepts.
	CheckWorks = "works"
	// CheckNoAnswer is an address no sign-in service answers at.
	CheckNoAnswer = "no_answer"
	// CheckPrivate is an address inside the network, which no request went to.
	CheckPrivate = "private_address"
	// CheckRefused is a client ID or a secret the service refuses.
	CheckRefused = "refused"
	// CheckUnclear is an answer that does not say.
	CheckUnclear = "unclear"
	// CheckNotSaved is a stored secret for a service this application has not
	// saved, which no request went to.
	CheckNotSaved = "not_saved"
)

// CheckIssuer reads the description of the sign-in service at issuer, and
// tells the host it was found at. It changes nothing.
func (s *Service) CheckIssuer(ctx context.Context, issuer string) (host, outcome string, err error) {
	p := Provider{Issuer: issuer}
	p.Normalize()
	for _, check := range []func() error{p.validIssuer, p.validFields} {
		if err := check(); err != nil {
			return "", "", err
		}
	}
	if _, err := s.keys.get(ctx, p.Issuer, true); err != nil {
		if inside(err) {
			return "", CheckPrivate, nil
		}
		return "", CheckNoAnswer, nil
	}
	return hostOf(p.Issuer), CheckFound, nil
}

// Trial is a client to try: p, whose stored secret a person using persona
// asks for, or Typed, the secret itself, which is kept nowhere.
type Trial struct {
	Provider

	Persona string
	Typed   string
}

// secretFor is the secret a trial sends. A stored one goes only to a service
// this application signs people in with already: saving it is what a person
// decides, or approves (#3584), and a test is no way past that.
func (s *Service) secretFor(ctx context.Context, actor application.Actor, t Trial) (secret, outcome string, err error) {
	if t.Typed != "" {
		return t.Typed, "", nil
	}
	saved, err := s.Store.Providers(ctx, t.ApplicationID)
	if err != nil {
		return "", "", err
	}
	if !slices.ContainsFunc(saved, func(p Provider) bool { return p.Issuer == t.Issuer }) {
		return "", CheckNotSaved, nil
	}
	secret, err = s.Secrets.UseValue(ctx, t.ClientSecret, SecretUse, t.Persona, actor.Admin)
	if err != nil {
		return "", "", refused("client_secret: %s", err.Error())
	}
	return secret, "", nil
}

// CheckClient asks the sign-in service whether it accepts the client ID and
// the secret of t. It trades a code that was never
// issued: a service that accepts the client refuses the code, and one that does
// not refuses the client (RFC 6749, 5.2). Nobody is signed in by it.
func (s *Service) CheckClient(ctx context.Context, actor application.Actor, p Trial) (string, error) {
	p.Normalize()
	if err := p.valid(); err != nil {
		return "", err
	}
	secret, outcome, err := s.secretFor(ctx, actor, p)
	if err != nil || outcome != "" {
		return outcome, err
	}
	return s.try(ctx, p, secret), nil
}

// try sends the service a code that was never issued, and is what came of it.
// A service that cannot be asked is an outcome too.
func (s *Service) try(ctx context.Context, p Trial, secret string) string {
	doc, err := s.keys.document(ctx, p.Issuer)
	switch {
	case err != nil && inside(err):
		return CheckPrivate
	case err != nil:
		return CheckNoAnswer
	}
	req, err := tokenRequest(ctx, grant{endpoint: doc.TokenEndpoint, clientID: p.ClientID, secret: secret, code: token(), verifier: token(), redirect: p.Issuer})
	if err != nil {
		return CheckNoAnswer
	}
	return s.tried(req)
}

// tried is what the answer to a code that was never issued says of the client.
func (s *Service) tried(req *http.Request) string {
	got, err := s.tokenAnswer(req)
	switch {
	case err != nil:
		return CheckNoAnswer
	case got.Error == "invalid_client" || got.Error == "unauthorized_client" || got.status == http.StatusUnauthorized:
		return CheckRefused
	case got.Error == errGrant:
		return CheckWorks
	}
	return CheckUnclear
}

// valid refuses a trial that names no client, no secret or no address.
func (t *Trial) valid() error {
	p := t.Provider
	if t.Typed != "" {
		if utf8.RuneCountInString(t.Typed) > maxField {
			return refused("typed_secret: up to %d characters are allowed", maxField)
		}
		p.ClientSecret = "typed" // the one field a typed secret stands in for
	}
	return p.Validate()
}

// inside reports an address the egress guard refused before a request left.
func inside(err error) bool {
	_, blocked := errors.AsType[*egressguard.BlockedError](err)
	return blocked
}
