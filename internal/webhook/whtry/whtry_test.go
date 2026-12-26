package whtry

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

const (
	secret = "s3cret-of-the-sender"
	body   = `{"id":"evt_1","type":"order.created","order":{"no":"A-1001"}}`
)

var now = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func mac(h func() hash.Hash, key, text string) []byte {
	m := hmac.New(h, []byte(key))
	_, _ = m.Write([]byte(text))
	return m.Sum(nil)
}

func hmacSource() whsource.Source {
	return whsource.Source{
		Auth:   whsource.Auth{Mode: whsource.AuthHMAC, Secret: secret, SignatureHeader: "X-Signature", Signed: "body"},
		Config: whsource.Config{EventIDPath: "$.id", EventTypePath: "$.type", KeyPath: "$.order.no"},
	}
}

func check(t *testing.T, src whsource.Source, text string) Result {
	t.Helper()
	got, err := Request(src, Read(text), now)
	require.NoError(t, err)
	assert.False(t, got.AgeChecked)
	return got
}

// TestRequest_Accepted (#3491): the example passes through the checks of a real
// request, its age left out, and shows the event it makes.
func TestRequest_Accepted(t *testing.T) {
	sig := hex.EncodeToString(mac(sha256.New, secret, body))
	for name, text := range map[string]string{
		"headers and body":          "X-Signature: " + sig + "\nContent-Type: application/json\n\n" + body,
		"with the request line":     "POST /hooks/orders HTTP/1.1\r\nX-Signature: " + sig + "\r\n\r\n" + body,
		"a line break was appended": "X-Signature: " + sig + "\n\n" + body + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, hmacSource(), text)
			assert.Equal(t, StateAccepted, got.State, got.Reason)
			require.Len(t, got.Events, 1)
			assert.Equal(t, 1, got.Total)
			e := got.Events[0]
			assert.Equal(t, []string{"evt_1", "order.created", "A-1001"}, []string{e.ID, e.Type, e.Key})
			assert.JSONEq(t, body, string(e.Payload))
		})
	}
	old := hmacSource()
	old.Auth.Signed, old.Auth.TimestampHeader, old.Auth.ToleranceSeconds = "timestamp.body", "X-Timestamp", 60
	got := check(t, old, "X-Timestamp: 1600000000\nX-Signature: "+hex.EncodeToString(mac(sha256.New, secret, "1600000000."+body))+"\n\n"+body)
	assert.Equal(t, StateAccepted, got.State, "an example of 2020 is judged by its signature")
}

// TestRequest_FindsTheSignature (#3491): a request that does not fit the
// settings is tried with the usual ways to sign.
func TestRequest_FindsTheSignature(t *testing.T) {
	const at, id = "1766577600", "msg_7"
	hexOf := func(text string) string { return hex.EncodeToString(mac(sha256.New, secret, text)) }
	b64 := base64.StdEncoding.EncodeToString([]byte("a key of bytes"))
	for name, c := range map[string]struct {
		secret, head string
		want         Fit
	}{
		"a known sender": {secret, "X-Hub-Signature-256: sha256=" + hexOf(body), Fit{Sender: "github"}},
		"another header, with a prefix": {
			secret, "X-Acme-Sig: v1=" + hexOf(body),
			Fit{Algorithm: "sha256", SignatureHeader: "X-Acme-Sig", Encoding: "hex", Prefix: "v1=", Signed: "body"},
		},
		"sha1 in base64": {
			secret, "X-Acme-Sig: ewj7RtTFvDszY9KhvwqBSHZsjBo=", // body signed with secret
			Fit{Algorithm: "sha1", SignatureHeader: "X-Acme-Sig", Encoding: "base64", Signed: "body"},
		},
		"the time before the body": {
			secret, "X-When: " + at + "\nX-Acme-Sig: " + hexOf(at+":"+body),
			Fit{Algorithm: "sha256", SignatureHeader: "X-Acme-Sig", Encoding: "hex", Signed: "{timestamp}:{body}", TimestampHeader: "X-When"},
		},
		"an id and the time": {
			secret, "X-When: " + at + "\nX-Request-Id: " + id + "\nX-Acme-Sig: " + hexOf(id+"."+at+"."+body),
			Fit{Algorithm: "sha256", SignatureHeader: "X-Acme-Sig", Encoding: "hex", Signed: "id.timestamp.body", TimestampHeader: "X-When", IDHeader: "X-Request-Id"},
		},
		"the time in the signature's header": {
			secret, "Acme-Signature: t=" + at + ",v1=" + hexOf(at+"."+body),
			Fit{Algorithm: "sha256", SignatureHeader: "Acme-Signature", Encoding: "hex", Signed: "timestamp.body", HeaderFormat: "stripe"},
		},
		"a secret of bytes": {
			b64, "X-Acme-Sig: " + hex.EncodeToString(mac(sha256.New, "a key of bytes", body)),
			Fit{Algorithm: "sha256", SignatureHeader: "X-Acme-Sig", Encoding: "hex", Signed: "body", SecretEncoding: "base64"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := hmacSource()
			src.Auth.Secret = c.secret
			got := check(t, src, c.head+"\n\n"+body)
			assert.Equal(t, StateRefused, got.State)
			assert.NotEmpty(t, got.Reason)
			require.NotNil(t, got.Fits)
			assert.Equal(t, c.want, *got.Fits)
			assert.Len(t, got.Events, 1, "the events are shown whatever the signature says")
			assert.NotContains(t, fmt.Sprintf("%+v %+v", got, *got.Fits), c.secret)
		})
	}
	got := check(t, hmacSource(), "X-Acme-Sig: "+hex.EncodeToString(mac(sha256.New, "another", body))+"\n\n"+body)
	assert.Nil(t, got.Fits, "a signature made with another secret fits nothing")
	assert.Equal(t, "the signature header is missing", got.Reason)
}

func TestRequest_OtherAnswers(t *testing.T) {
	src := hmacSource()
	src.Auth.Secret = ""
	got := check(t, src, body)
	assert.Equal(t, StateNoSecret, got.State)
	assert.Len(t, got.Events, 1, "the body alone shows its events")

	token := whsource.Source{Auth: whsource.Auth{Mode: whsource.AuthPathToken, Secret: secret}}
	got = check(t, token, "POST /hooks/orders/"+secret+" HTTP/1.1\nContent-Type: application/json\n\n"+body)
	assert.Equal(t, StateAccepted, got.State)

	inBody := whsource.Source{Auth: whsource.Auth{Mode: whsource.AuthBodyToken, Secret: secret, TokenPath: "token"}}
	got = check(t, inBody, `{"token":"`+secret+`","text":"hello"}`)
	assert.Equal(t, StateAccepted, got.State)
	assert.NotContains(t, string(got.Events[0].Payload), secret, "the token is taken out as it is from a real event")

	basic := whsource.Source{Auth: whsource.Auth{Mode: whsource.AuthHeaderToken, Header: "X-Token", Secret: secret}}
	got = check(t, basic, "X-Token: "+secret+"\n\nnot json")
	assert.Equal(t, StateRefused, got.State)
	assert.Equal(t, got.Reason, got.EventsError)
	assert.Empty(t, got.Events)
	got = check(t, basic, "X-Token: "+secret)
	assert.Equal(t, "the example has no body", got.Reason)

	many := basic
	many.Config.Split = "$.items"
	got = check(t, many, "X-Token: "+secret+"\n\n{\"items\":["+strings.TrimSuffix(strings.Repeat(`{"a":1},`, 30), ",")+"]}")
	assert.Equal(t, 30, got.Total)
	assert.Len(t, got.Events, maxEvents)

	small := basic
	small.Config.MaxBodyBytes = 3
	assert.Contains(t, check(t, small, "X-Token: "+secret+"\n\n"+body).Reason, "larger")

	echo := whsource.Source{Auth: whsource.Auth{Preset: whsource.PresetSlack, Secret: secret}}
	got = check(t, echo, `{"type":"url_verification","challenge":"abc"}`)
	assert.Equal(t, StateSetup, got.State, "%+v", got)

	bad := basic
	bad.Config.KeyPath = "$[["
	_, err := Request(bad, Read(body), now)
	require.ErrorIs(t, err, whsource.ErrInvalid)
}
