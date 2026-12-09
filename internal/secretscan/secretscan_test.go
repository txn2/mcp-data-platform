package secretscan

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
)

const planted = "s3cr3t-Value_with/odd+chars&="

func known(context.Context) ([]string, error) { return []string{planted, "short"}, nil }

func TestScan_FindsAKnownValueInEveryEncoding(t *testing.T) {
	d := Detector{Known: known}
	js, _ := json.Marshal(planted)
	for name, form := range map[string]string{
		"as written":   planted,
		"base64":       base64.StdEncoding.EncodeToString([]byte(planted)),
		"base64url":    base64.RawURLEncoding.EncodeToString([]byte(planted)),
		"hex":          hex.EncodeToString([]byte(planted)),
		"url-escaped":  url.QueryEscape(planted),
		"json-escaped": strings.Trim(string(js), `"`),
	} {
		got, err := d.Scan(context.Background(), []Field{{Name: "blocked_by", Value: "the call failed with " + form + " in it"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Field != "blocked_by" || got[0].Kind != KindKnown {
			t.Errorf("%s: findings = %+v", name, got)
		}
		for _, f := range got {
			if strings.Contains(f.Field+f.Kind, planted) {
				t.Errorf("%s: a finding repeats the value", name)
			}
		}
	}
	if got, _ := d.Scan(context.Background(), []Field{{Name: "x", Value: "a short word"}}); len(got) != 0 {
		t.Errorf("a short stored value matched prose: %+v", got)
	}
}

func TestScan_Shapes(t *testing.T) {
	d := Detector{}
	for kind, text := range map[string]string{
		KindPrivateKey: "-----BEGIN RSA PRIVATE KEY-----\nMIIE...",
		KindBearer:     "sent Authorization: Bearer abcdefghijklmnopqrstuvwx",
		KindToken:      "token ghp_abcdefghijklmnopqrstuvwxyz0123",
		KindJWT:        "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		KindURLCreds:   "postgres://admin:hunter22@db:5432/x",
		KindAssignment: "set password=hunter22x and retry",
	} {
		got, err := d.Scan(context.Background(), []Field{{Name: "f", Value: text}})
		if err != nil || len(got) != 1 || got[0].Kind != kind {
			t.Errorf("%s: findings = %+v %v", kind, got, err)
		}
	}
	for _, clean := range []string{"", "list the assets shared with me", "the password field is required", "https://example.com/docs"} {
		if got, _ := d.Scan(context.Background(), []Field{{Name: "f", Value: clean}}); len(got) != 0 {
			t.Errorf("%q flagged: %+v", clean, got)
		}
	}
}

func TestScan_KnownErrorRefuses(t *testing.T) {
	d := Detector{Known: func(context.Context) ([]string, error) { return nil, errors.New("store down") }}
	if _, err := d.Scan(context.Background(), []Field{{Name: "f", Value: "x"}}); err == nil {
		t.Error("a failed read of the known values was not reported")
	}
}

func TestRedact_ReplacesEachShape(t *testing.T) {
	const r = "[REDACTED]"
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n-----END PRIVATE KEY-----"
	cases := map[string]struct{ in, want string }{
		"a private key and its body":        {"key: " + pem + " done", "key: " + r + " done"},
		"a private key cut before END":      {"-----BEGIN RSA PRIVATE KEY-----\nMIIEvQIBADANBgkq", r},
		"a bearer token":                    {"Authorization: Bearer abcdefghijklmnopqrstuvwx", "Authorization: " + r},
		"a provider token":                  {"use ghp_abcdefghijklmnopqrstuvwxyz0123 now", "use " + r + " now"},
		"a signed web token":                {"eyJhbGciOiJIUzI1.eyJzdWIiOiIxMjM0.SflKxwRJSMeKKF2QT4f", r},
		"credentials in a URL":              {"postgres://ann:hunter22@db/x", "postgres://%5BREDACTED%5D@db/x"},
		"an assignment":                     {"note password=hunter22x end", "note " + r + " end"},
		"a value its key already hid":       {"api_key=" + r, "api_key=" + r},
		"text holding no credential":        {"billing code NW-204", "billing code NW-204"},
		"a stored secret's placeholder":     {"Authorization: Bearer {{secret:stripe-key}}", "Authorization: Bearer {{secret:stripe-key}}"},
		"an authenticator placeholder":      {"password={{totp:okta-seed}}", "password={{totp:okta-seed}}"},
		"a credential beside a placeholder": {"password=hunter22x then {{secret:k}}", r + " then {{secret:k}}"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, changed := Redact(c.in, r)
			if got != c.want {
				t.Errorf("Redact(%q) = %q, want %q", c.in, got, c.want)
			}
			if changed != (c.in != c.want) {
				t.Errorf("changed = %v", changed)
			}
		})
	}
}

// BenchmarkRedact_LargeBody is a 2 MB request body with no credential, the
// size #2970's criteria send.
func BenchmarkRedact_LargeBody(b *testing.B) {
	body := strings.Repeat(`{"name":"widget","count":12,"notes":"plain text"}`, 2_000_000/50)
	b.ResetTimer()
	for b.Loop() {
		_, _ = Redact(body, "[REDACTED]")
	}
}
