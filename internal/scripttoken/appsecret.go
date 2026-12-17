package scripttoken

import (
	"context"
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
)

// The members an application's script stores, deletes and asks after one of
// its secrets with (#3116). They are answered here, beside the token members,
// because they are bound to the run the same way: the binding says which
// application and which person the run is for.
const (
	CapabilitySecretPut    = "platform.secret_put"
	CapabilitySecretDelete = "platform.secret_delete"
	CapabilitySecretExists = "platform.secret_exists"
)

// RecordedSecret is what a recording keeps in place of the value a
// platform.secret_put stored, so no recording, replay or test holds it.
const RecordedSecret = "[secret]"

// The keys a secret member's arguments carry.
const (
	keySecretName   = "name"
	keySecretValue  = "value"
	keySecretKind   = "kind"
	keySecretPerson = "for_person"
)

// SecretRequest is one secret member's arguments.
type SecretRequest struct {
	// Name is the script's name for the secret, or its whole
	// app/<application>/<name>.
	Name string
	// Value and Kind are a put's: the value, and "value" or "totp".
	Value, Kind string
	// ForPerson stores, deletes or reads the one kept for the run's person.
	ForPerson bool
}

// AppSecrets keeps an application's secrets for its runs. Each answer says
// what is held and never holds a value.
type AppSecrets interface {
	Put(ctx context.Context, at Binding, req SecretRequest) (map[string]any, error)
	Delete(ctx context.Context, at Binding, req SecretRequest) (map[string]any, error)
	Exists(ctx context.Context, at Binding, req SecretRequest) (map[string]any, error)
}

// SetAppSecrets is what answers the secret members from here on. Nil
// answers them with a refusal.
func (i *Issuer) SetAppSecrets(a AppSecrets) {
	if i == nil {
		return
	}
	i.secrets.Store(&a)
}

// appSecret answers one secret member for the bound run.
func (b *bound) appSecret(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	p := b.issuer.secrets.Load()
	if p == nil || *p == nil {
		return nil, errors.New("this deployment stores no application secrets")
	}
	req := SecretRequest{}
	req.Name, _ = args[keySecretName].(string)
	req.Value, _ = args[keySecretValue].(string)
	req.Kind, _ = args[keySecretKind].(string)
	req.ForPerson, _ = args[keySecretPerson].(bool)
	switch name {
	case CapabilitySecretPut:
		return (*p).Put(ctx, b.at, req) //nolint:wrapcheck // the refusal names the secret
	case CapabilitySecretDelete:
		return (*p).Delete(ctx, b.at, req) //nolint:wrapcheck // the refusal names the secret
	}
	return (*p).Exists(ctx, b.at, req) //nolint:wrapcheck // the refusal names the secret
}

// Builtin is a member's function, as a run guards it.
type Builtin = func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)

// Members are every member this Host answers, each wrapped in guard: the
// token members, platform.decrypt and the secret members.
func (h Host) Members(guard func(Builtin) Builtin) starlark.StringDict {
	members := map[string]struct {
		capability string
		fn         Builtin
	}{
		"mint_token": {CapabilityMint, h.Mint}, "verify_token": {CapabilityVerify, h.Verify}, "decrypt": {CapabilityDecrypt, h.Decrypt},
		"secret_put": {CapabilitySecretPut, h.SecretPut}, "secret_delete": {CapabilitySecretDelete, h.SecretDelete},
		"secret_exists": {CapabilitySecretExists, h.SecretExists},
	}
	out := make(starlark.StringDict, len(members))
	for name, m := range members {
		out[name] = starlark.NewBuiltin(m.capability, guard(m.fn))
	}
	return out
}

// SecretPut is platform.secret_put(name, value, for_person=False,
// kind="value"): store one of the application's secrets, and answer its
// name for a {{secret:<name>}} placeholder, that it is set, by whom and
// when. The value is never answered, recorded or logged.
func (h Host) SecretPut(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name, value, kind string
	var forPerson bool
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "value", &value, "for_person?", &forPerson, "kind?", &kind); err != nil {
		return nil, fmt.Errorf(inBinding, b.Name(), err)
	}
	if err := h.refuseWrite(b.Name()); err != nil {
		return nil, err
	}
	return h.secretCall(b, CapabilitySecretPut, map[string]any{keySecretName: name, keySecretValue: value, keySecretKind: kind, keySecretPerson: forPerson})
}

// SecretDelete is platform.secret_delete(name, for_person=False): remove one
// of the application's secrets, answering whether one was there.
func (h Host) SecretDelete(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	var forPerson bool
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "for_person?", &forPerson); err != nil {
		return nil, fmt.Errorf(inBinding, b.Name(), err)
	}
	if err := h.refuseWrite(b.Name()); err != nil {
		return nil, err
	}
	return h.secretCall(b, CapabilitySecretDelete, map[string]any{keySecretName: name, keySecretPerson: forPerson})
}

// SecretExists is platform.secret_exists(name, for_person=False): whether one
// of the application's secrets is stored, who set it and when.
func (h Host) SecretExists(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	var forPerson bool
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "for_person?", &forPerson); err != nil {
		return nil, fmt.Errorf(inBinding, b.Name(), err)
	}
	return h.secretCall(b, CapabilitySecretExists, map[string]any{keySecretName: name, keySecretPerson: forPerson})
}

// refuseWrite refuses a write in a draft that may write nothing.
func (h Host) refuseWrite(member string) error {
	if h.RefuseWrites && !h.Testing {
		return fmt.Errorf("in %s: a draft that may not write stores and deletes no secret; allow writes to store one", member)
	}
	return nil
}

// secretCall sends one secret member and hands its answer to the script.
func (h Host) secretCall(b *starlark.Builtin, tool string, args map[string]any) (starlark.Value, error) {
	if name, _ := args[keySecretName].(string); name == "" {
		return nil, fmt.Errorf("in %s: name is empty; name the secret", b.Name())
	}
	if !h.Testing && h.Live == nil {
		return nil, fmt.Errorf("in %s: this run stores and reads no application secrets", b.Name())
	}
	out, err := h.call(tool, args)
	if err != nil {
		return nil, fmt.Errorf(inBinding, b.Name(), err)
	}
	v, err := starlarkconv.ResultToStarlark(out)
	if err != nil {
		return nil, fmt.Errorf(inBinding, b.Name(), err)
	}
	return v, nil
}
