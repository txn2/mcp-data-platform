package connoauth

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// A connection's OAuth client id and secret may name a stored secret as
// {{secret:<name>}} under the authorization_code grant too (#3016): saved
// and read back as written, and filled each time a token request is made,
// from the secret as it is stored at that moment. The filled values exist
// only in the request being built: they are recorded on a Redactor so an
// identity provider that echoes either in its error is redacted before the
// error is returned, logged or shown.

// errUnknownFillTarget refuses a client id or secret naming a stored secret
// when nothing says which connection it is filled for.
var errUnknownFillTarget = errors.New("names a stored secret, and the connection it is filled for is not known; a placeholder is never sent as written")

// FillClient fills a client id and secret that name stored secrets, for
// connection. A value naming none is returned as it is. The refusal names
// the secret and the connection, never a value.
func FillClient(ctx context.Context, connection, id, secret string) (filledID, filledSecret string, err error) {
	if !secretref.HasPlaceholder(id) && !secretref.HasPlaceholder(secret) {
		return id, secret, nil
	}
	if connection == "" {
		return "", "", fmt.Errorf("connoauth: the OAuth client %w", errUnknownFillTarget)
	}
	if filledID, err = secretref.FillConnection(ctx, connection, id, secretref.Raw); err != nil {
		return "", "", fmt.Errorf("connoauth: %s: %w", ConfigKeyClientID, err)
	}
	if filledSecret, err = secretref.FillConnection(ctx, connection, secret, secretref.Raw); err != nil {
		return "", "", fmt.Errorf("connoauth: %s: %w", ConfigKeyClientSecret, err)
	}
	return filledID, filledSecret, nil
}

// filled is c with its client id and secret filled for one token request,
// and the context whose Redactor recorded the values.
func (c Config) filled(ctx context.Context) (context.Context, Config, error) {
	ctx, r := redacting(ctx)
	var err error
	if c.ClientID, c.ClientSecret, err = FillClient(ctx, c.SecretsFor, c.ClientID, c.ClientSecret); err != nil {
		return ctx, Config{}, err
	}
	// A secret written in the connection's own config is recorded as one
	// filled from a stored secret is, so a provider that echoes it is
	// redacted before its refusal is logged, returned or shown (#3238).
	r.AddCredential(ConfigKeyClientSecret, c.ClientSecret)
	return ctx, c, nil
}

// redacting is ctx with a Redactor the fill records its values on: the
// caller's, or a new one.
func redacting(ctx context.Context) (context.Context, *secretref.Redactor) {
	if r := secretref.FromContext(ctx); r != nil {
		return ctx, r
	}
	return secretref.WithRedactor(ctx)
}

// redactedError is an error whose message has every value its Redactor
// recorded replaced. Unwrap keeps errors.Is and errors.As working on the
// classified error beneath, whose fields are codes, not echoed text.
type redactedError struct {
	err error
	r   *secretref.Redactor
}

func (e redactedError) Error() string { return e.r.Error(e.err) }

func (e redactedError) Unwrap() error { return e.err }

// redacted wraps err so its message never carries a value ctx's Redactor
// recorded; nil stays nil.
func redacted(ctx context.Context, err error) error {
	r := secretref.FromContext(ctx)
	if err == nil || r == nil || r.Empty() {
		return err
	}
	return redactedError{err: err, r: r}
}
