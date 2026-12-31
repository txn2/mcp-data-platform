package apigateway

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// SetSecrets installs the stored secrets a request's {{secret:<name>}}
// placeholders are filled from (#2051). Without it a request that names one
// is refused, never sent with the placeholder in it.
func (t *Toolkit) SetSecrets(src secretstore.Source) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.secrets = src
	if cs, ok := src.(connectionSecrets); ok {
		t.bindKeySecrets(cs.ConnectionValue)
	}
}

// SetConnectionSecrets wires the stored-secret read alone that a connection
// whose Google service account key is a stored secret mints its tokens through,
// for settings that are tried: no call of theirs names a secret.
func (t *Toolkit) SetConnectionSecrets(read upstreamauth.ConnectionSecrets) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bindKeySecrets(read)
}

// bindKeySecrets binds read to every served connection, and to those added
// later. A source that cannot answer it leaves the authenticator to refuse
// naming the secret (#2061). The caller holds mu.
func (t *Toolkit) bindKeySecrets(read upstreamauth.ConnectionSecrets) {
	t.keySecrets = read
	for name, c := range t.connections {
		upstreamauth.BindKeySecrets(c.auth, read, name)
	}
}

// SetFiles installs the stored files a call's body may name (#3201). Without
// it a call that names one is refused.
func (t *Toolkit) SetFiles(files *requestbody.Files) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files = files
}

func (t *Toolkit) storedFiles() *requestbody.Files {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.files
}

// callMeta is the _meta a call was sent with.
func callMeta(req *mcp.CallToolRequest) map[string]any {
	if req == nil || req.Params == nil {
		return nil
	}
	return req.Params.Meta
}

// connectionSecrets is the read of a secret a connection's own configuration
// names, which the store answers (secretstore.Store.ConnectionValue).
type connectionSecrets interface {
	ConnectionValue(ctx context.Context, name, connection string) (string, error)
}

// cfgKeyFillSecrets turns off the fill of a call's placeholders on one
// connection (Config.FillSecrets).
const cfgKeyFillSecrets = "fill_secrets"

// secretLookupKey carries a call's lookup on its context.
type secretLookupKey struct{}

// withSecrets prepares ctx for one call through connection: the lookup its
// placeholders are filled through, scoped to the connection and the calling
// persona, and the Redactor its response passes through.
func (t *Toolkit) withSecrets(ctx context.Context, connection string) context.Context {
	t.mu.RLock()
	src := t.secrets
	t.mu.RUnlock()
	ctx, _ = secretref.WithRedactor(ctx)
	if src == nil {
		return ctx
	}
	return context.WithValue(ctx, secretLookupKey{}, src.Lookup(ctx, connection, mcpcontext.GetPersona(ctx)))
}

// errSecretsUnavailable refuses a placeholder where nothing can fill it.
var errSecretsUnavailable = errors.New("apigateway: this request references a stored secret ({{secret:<name>}}), and " + secretref.Unavailable + "; a placeholder is never sent as written")

// fillSecrets returns a copy of in with every placeholder in its path, the
// query written after it, query_params, headers and body filled in, each value
// recorded with the call's Redactor. in itself keeps its placeholders, so whatever is built from it
// afterwards (the export arguments, the next page's arguments) never holds
// a value.
func fillSecrets(ctx context.Context, in InvokeInput) (InvokeInput, error) {
	lookup, _ := ctx.Value(secretLookupKey{}).(secretref.Lookup)
	record := secretref.FromContext(ctx).Recording(func(name string) (string, error) {
		if lookup == nil {
			return "", errSecretsUnavailable
		}
		v, err := lookup(name)
		if err != nil {
			return "", fmt.Errorf("apigateway: %w; nothing was sent", err)
		}
		return v, nil
	})
	ct, _ := requestbody.CallerContentType(in.Headers)
	req, err := secretref.FillRequest(secretref.Request{Path: in.Path, RawQuery: in.rawQuery, Headers: in.Headers, Query: in.Query, Body: in.Body, ContentType: ct}, record)
	if err != nil {
		return in, err
	}
	out := in
	out.Path, out.rawQuery = req.Path, req.RawQuery
	out.Headers, out.Query, out.Body = req.Headers, req.Query, req.Body
	return out, nil
}

// redactedError is err with every secret value this call sent replaced, for
// an error raised after the request was filled.
func redactedError(ctx context.Context, err error) error {
	r := secretref.FromContext(ctx)
	if err == nil || r.Empty() {
		return err
	}
	return errors.New(r.Error(err))
}
