package scripttoken

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

const secretValue = "zd-token-123456"

// keeper answers the secret members as the application secret service does,
// recording what it was asked.
type keeper struct {
	at   Binding
	req  SecretRequest
	call string
	err  error
}

func (k *keeper) answer(call string, at Binding, req SecretRequest) (map[string]any, error) {
	k.call, k.at, k.req = call, at, req
	if k.err != nil {
		return nil, k.err
	}
	return map[string]any{"name": "app/support/" + req.Name, "set": true, "for_person": req.ForPerson}, nil
}

func (k *keeper) Put(_ context.Context, at Binding, req SecretRequest) (map[string]any, error) {
	return k.answer("put", at, req)
}

func (k *keeper) Delete(_ context.Context, at Binding, req SecretRequest) (map[string]any, error) {
	return k.answer("delete", at, req)
}

func (k *keeper) Exists(_ context.Context, at Binding, req SecretRequest) (map[string]any, error) {
	return k.answer("exists", at, req)
}

// execMembers runs src with every member Host answers bound to h.
func execMembers(t *testing.T, h Host, src string) (starlark.Value, error) {
	t.Helper()
	guard := func(fn Builtin) Builtin { return fn }
	env := starlark.StringDict{"platform": &starlarkstruct.Module{Name: "platform", Members: h.Members(guard)}}
	globals, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "t.star", src, env)
	if err != nil {
		return nil, err //nolint:wrapcheck // the test reads the binding's error
	}
	return globals["result"], nil
}

func TestMembersNameEveryCapability(t *testing.T) {
	members := Host{}.Members(func(fn Builtin) Builtin { return fn })
	for name, capability := range map[string]string{
		"mint_token": CapabilityMint, "verify_token": CapabilityVerify, "decrypt": CapabilityDecrypt,
		"secret_put": CapabilitySecretPut, "secret_delete": CapabilitySecretDelete, "secret_exists": CapabilitySecretExists,
	} {
		b, ok := members[name].(*starlark.Builtin)
		require.True(t, ok, name)
		assert.Equal(t, capability, b.Name(), name)
	}
}

// #3116: a run's secret_put reaches the service bound to the run, and its
// recording keeps "[secret]" in place of the value.
func TestSecretPutIsBoundAndNeverRecorded(t *testing.T) {
	k := &keeper{}
	iss := issuer(nil)
	iss.SetAppSecrets(k)
	var recorded []map[string]any
	h := Host{
		Ctx: context.Background(), Live: iss.Bind(Binding{ScriptID: "scr_1", Script: "scr_1", Person: "lee@example.com"}, []string{"sales"}),
		Record: func(_ string, args, out map[string]any, _ error) { recorded = append(recorded, args, out) },
	}
	v, err := execMembers(t, h, `result = platform.secret_put("ticket-key", "`+secretValue+`", for_person = True)`)
	require.NoError(t, err)
	assert.Equal(t, "put", k.call)
	assert.Equal(t, SecretRequest{Name: "ticket-key", Value: secretValue, ForPerson: true}, k.req)
	assert.Equal(t, "lee@example.com", k.at.Person)
	assert.NotContains(t, v.String(), secretValue)
	assert.Contains(t, v.String(), `"set": True`)
	require.Len(t, recorded, 2)
	assert.Equal(t, RecordedSecret, recorded[0][keySecretValue])
	assert.NotContains(t, fmt.Sprint(recorded), secretValue, "no recording holds the value")

	_, err = execMembers(t, h, `result = platform.secret_exists("ticket-key")`)
	require.NoError(t, err)
	assert.Equal(t, "exists", k.call)
	_, err = execMembers(t, h, `result = platform.secret_delete("ticket-key", for_person = True)`)
	require.NoError(t, err)
	assert.Equal(t, "delete", k.call)
	assert.True(t, k.req.ForPerson)

	k.err = errors.New("application support declares no connection")
	_, err = execMembers(t, h, `result = platform.secret_put("ticket-key", "`+secretValue+`")`)
	require.ErrorContains(t, err, "declares no connection")
}

func TestSecretMembersRefusals(t *testing.T) {
	iss := issuer(nil)
	live := Host{Ctx: context.Background(), Live: iss.Bind(Binding{ScriptID: "s"}, []string{"sales"})}
	_, err := execMembers(t, live, `result = platform.secret_put("k", "`+secretValue+`")`)
	require.ErrorContains(t, err, "stores no application secrets")

	draft := live
	draft.RefuseWrites = true
	_, err = execMembers(t, draft, `result = platform.secret_put("k", "`+secretValue+`")`)
	require.ErrorContains(t, err, "a draft that may not write")
	_, err = execMembers(t, draft, `result = platform.secret_delete("k")`)
	require.ErrorContains(t, err, "a draft that may not write")

	_, err = execMembers(t, Host{}, `result = platform.secret_exists("k")`)
	require.ErrorContains(t, err, "stores and reads no application secrets")
	_, err = execMembers(t, live, `result = platform.secret_exists("")`)
	require.ErrorContains(t, err, "name is empty")
	for _, src := range []string{`result = platform.secret_put("k")`, `result = platform.secret_delete()`, `result = platform.secret_exists(1)`} {
		_, err = execMembers(t, live, src)
		require.Error(t, err, src)
	}

	var nilIssuer *Issuer
	nilIssuer.SetAppSecrets(&keeper{})
}

func TestSecretPutInATestAnswersFromTheReplay(t *testing.T) {
	replay := &fakeCaller{out: map[string]any{"name": "app/support/k", "set": true}}
	h := Host{Ctx: context.Background(), Testing: true, Replay: replay, RefuseWrites: true}
	_, err := execMembers(t, h, `result = platform.secret_put("k", "`+secretValue+`")`)
	require.NoError(t, err)
	assert.Equal(t, CapabilitySecretPut, replay.name)
	assert.Equal(t, RecordedSecret, replay.args[keySecretValue], "a replay is matched on the recorded form, never the value")
}

func TestRecordedArgsLeaveOtherCallsAlone(t *testing.T) {
	args := map[string]any{"name": "k"}
	assert.Equal(t, args, recordedArgs(CapabilitySecretExists, args))
	assert.Equal(t, map[string]any{"token": RecordedToken}, recordedArgs(CapabilityVerify, map[string]any{"token": "t"}))
}
