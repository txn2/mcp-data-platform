package secretref

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// lookup knows two secrets and refuses every other name by name.
func lookup(name string) (string, error) {
	switch name {
	case "portal_password":
		return `pa"ss w/rd`, nil
	case "token":
		return "tok-123456", nil
	}
	return "", errors.New("no secret named " + name)
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{"portal_password": true, "a.b-c": true, "9x": true, "": false, "Upper": false, "-lead": false, "has space": false, strings.Repeat("a", 64): false} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) = %v", name, !want)
		}
	}
}

func TestFill(t *testing.T) {
	got, err := Fill(`{"text": "{{secret:portal_password}}", "t": "Bearer {{secret:token}}"}`, lookup, JSONString)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"text": "pa\"ss w/rd", "t": "Bearer tok-123456"}`; got != want {
		t.Errorf("Fill = %s, want %s", got, want)
	}
	if got, _ := Fill("plain", lookup, Raw); got != "plain" {
		t.Error("text without a placeholder changed")
	}
	if _, err := Fill("{{secret:nope}}", lookup, Raw); err == nil || err.Error() != "no secret named nope" {
		t.Errorf("unknown name: %v", err)
	}
	for _, bad := range []string{"{{secret:Bad}}", "{{secret:x", "{{secret:}}", "a {{secret:token}} {{secret:"} {
		if _, err := Fill(bad, lookup, Raw); !errors.Is(err, ErrMalformed) {
			t.Errorf("Fill(%q) err = %v, want malformed", bad, err)
		}
	}
}

func TestFillPath(t *testing.T) {
	got, err := FillPath("/users/%7B%7Bsecret:token%7D%7D/x/{{secret:portal_password}}", lookup)
	if err != nil {
		t.Fatal(err)
	}
	if want := "/users/tok-123456/x/pa%22ss%20w%2Frd"; got != want {
		t.Errorf("FillPath = %s, want %s", got, want)
	}
	if _, err := FillPath("/a/%7B%7Bsecret:nope%7D%7D", lookup); err == nil {
		t.Error("unknown escaped name was filled")
	}
}

func TestFillValueCopies(t *testing.T) {
	in := map[string]any{"user": "u", "{{secret:token}}": []any{"{{secret:portal_password}}", 3, map[string]any{"k": "{{secret:token}}"}}}
	out, err := FillValue(in, lookup)
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := out.(map[string]any)
	list, _ := filled["tok-123456"].([]any)
	nested, _ := list[2].(map[string]any)
	if list[0] != `pa"ss w/rd` || list[1] != 3 || nested["k"] != "tok-123456" {
		t.Errorf("FillValue = %v", out)
	}
	if kept, _ := in["{{secret:token}}"].([]any); kept[0] != "{{secret:portal_password}}" {
		t.Error("FillValue changed the caller's value")
	}
	for _, bad := range []any{map[string]any{"{{secret:nope}}": 1}, map[string]any{"k": "{{secret:nope}}"}, []any{"{{secret:nope}}"}} {
		if _, err := FillValue(bad, lookup); err == nil {
			t.Errorf("FillValue(%v) filled an unknown name", bad)
		}
	}
	m, err := FillStrings(map[string]string{"X-Key": "{{secret:token}}"}, lookup)
	if err != nil || m["X-Key"] != "tok-123456" {
		t.Errorf("FillStrings = %v, %v", m, err)
	}
	if m, err := FillStrings(nil, lookup); err != nil || len(m) != 0 {
		t.Error("FillStrings(nil)")
	}
	if _, err := FillStrings(map[string]string{"k": "{{secret:nope}}"}, lookup); err == nil {
		t.Error("FillStrings filled an unknown name")
	}
}

// TestFillPath_APathParameterEncodedWhole: a placeholder given in path_params
// reaches the fill with its colon encoded too (#3727), and its value is encoded
// as the parameter's would be. One written in path by hand leaves a colon in
// the value readable, as a path written by hand is sent, and never lets the
// value end its segment, start a query or name a host.
func TestFillPath_APathParameterEncodedWhole(t *testing.T) {
	look := func(string) (string, error) { return "7:a@b/c?d", nil }
	for path, want := range map[string]string{
		"/v1/%7B%7Bsecret%3Atoken%7D%7D/x":           "/v1/7%3Aa%40b%2Fc%3Fd/x",
		"/v1/%7b%7btotp%3atoken%7d%7d":               "/v1/7%3Aa%40b%2Fc%3Fd",
		"/v1/%7B%7Bsecret%3Aapp%2Fcrm%2Ftoken%7D%7D": "/v1/7%3Aa%40b%2Fc%3Fd",
		"/bot{{secret:token}}/send":                  "/bot7:a%40b%2Fc%3Fd/send",
	} {
		if got, err := FillPath(path, look); err != nil || got != want {
			t.Errorf("FillPath(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

// TestFillQuery: a placeholder in a query written after a path is filled in
// either form, its value unable to start another parameter, and one that is
// malformed or not allowed fails the fill.
func TestFillQuery(t *testing.T) {
	look := func(name string) (string, error) {
		if name != "token" {
			return "", errors.New("no such secret")
		}
		return "a&b=c d#e", nil
	}
	for query, want := range map[string]string{
		"f=(id,l:(sku))&api_key={{secret:token}}&page=1": "f=(id,l:(sku))&api_key=a%26b%3Dc%20d%23e&page=1",
		"api_key=%7B%7Bsecret%3Atoken%7D%7D":             "api_key=a%26b%3Dc%20d%23e",
		"api_key=%7B%7Bsecret:token%7D%7D":               "api_key=a%26b%3Dc%20d%23e",
		"page=1":                                         "page=1",
		"":                                               "",
	} {
		if got, err := FillQuery(query, look); err != nil || got != want {
			t.Errorf("FillQuery(%q) = %q, %v; want %q", query, got, err, want)
		}
	}
	for _, bad := range []string{"k={{secret:other}}", "k=%7B%7Bsecret%3Aother%7D%7D", "k={{secret:token"} {
		if got, err := FillQuery(bad, look); err == nil {
			t.Errorf("FillQuery(%q) = %q; want it refused", bad, got)
		}
	}
}

// TestRedactor_EveryFormASentValueTakes: whichever way a value was written into
// the request's URL, an upstream that echoes the URL hands back no part of it.
func TestRedactor_EveryFormASentValueTakes(t *testing.T) {
	const value = "7:a b@c"
	r := &Redactor{}
	r.Add("token", value)
	path, err := FillPath("/%7B%7Bsecret%3Atoken%7D%7D/{{secret:token}}", func(string) (string, error) { return value, nil })
	if err != nil {
		t.Fatal(err)
	}
	query, err := FillQuery("k={{secret:token}}", func(string) (string, error) { return value, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.String(path+"?"+query), "/[REDACTED:token]/[REDACTED:token]?k=[REDACTED:token]"; got != want {
		t.Errorf("an echoed URL reads %q; want %q", got, want)
	}
}

func TestRedactor(t *testing.T) {
	var nilR *Redactor
	nilR.Add("x", "value!")
	if !nilR.Empty() || nilR.String("a") != "a" {
		t.Error("nil redactor")
	}
	r := &Redactor{}
	r.Add("pw", `pa"ss w/rd`)
	r.Add("pw", `pa"ss w/rd`)
	r.Add("empty", "")
	cases := map[string]string{
		`value=pa"ss w/rd;`:          "value=[REDACTED:pw];",
		`{"v":"pa\"ss w/rd"}`:        `{"v":"[REDACTED:pw]"}`,
		`q=pa%22ss+w%2Frd`:           "q=[REDACTED:pw]",
		`/p/pa%22ss%20w%2Frd`:        "/p/[REDACTED:pw]",
		`twice pa"ss w/rdpa"ss w/rd`: "twice [REDACTED:pw][REDACTED:pw]",
		`nothing to see`:             "nothing to see",
	}
	for in, want := range cases {
		if got := r.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
	h := map[string][]string{"X-Echo": {`pa"ss w/rd`}}
	r.Strings(h)
	if h["X-Echo"][0] != "[REDACTED:pw]" {
		t.Errorf("Strings = %v", h)
	}
	nilR.Strings(h)
	if r.Error(errors.New(`bad pa"ss w/rd`)) != "bad [REDACTED:pw]" || r.Error(nil) != "" {
		t.Error("Error")
	}
}

// TestReaderAcrossChunks feeds the stream one byte at a time, so every value
// straddles a read boundary.
func TestReaderAcrossChunks(t *testing.T) {
	r := &Redactor{}
	r.Add("token", "tok-123456")
	r.Add("pw", "secret-pw")
	body := strings.Repeat("x", 100) + "tok-123456 tok-12345 secret-pw" + strings.Repeat("y", 50000) + "tok-123"
	got, err := io.ReadAll(r.Reader(io.NopCloser(iotest.OneByteReader(strings.NewReader(body)))))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Repeat("x", 100) + "[REDACTED:token] tok-12345 [REDACTED:pw]" + strings.Repeat("y", 50000) + "tok-123"
	if string(got) != want {
		t.Errorf("stream redaction wrong; got %d bytes, want %d", len(got), len(want))
	}
	if err := r.Reader(io.NopCloser(strings.NewReader(""))).Close(); err != nil {
		t.Error(err)
	}
	empty := &Redactor{}
	src := io.NopCloser(strings.NewReader("a"))
	if empty.Reader(src) != src {
		t.Error("an empty redactor wrapped the stream")
	}
	_, err = io.ReadAll(r.Reader(io.NopCloser(iotest.ErrReader(errors.New("boom")))))
	if err == nil || err.Error() != "boom" {
		t.Errorf("stream error = %v", err)
	}
}

func TestContext(t *testing.T) {
	if FromContext(context.Background()) != nil {
		t.Error("a bare context carries a redactor")
	}
	ctx, r := WithRedactor(context.Background())
	if FromContext(ctx) != r {
		t.Error("FromContext")
	}
	if Redaction("x") != "[REDACTED:x]" {
		t.Error("Redaction")
	}
}

// TestRedactorEscapedSlash: JSON may write "/" as "\/" (PHP's and Java's
// encoders do), and an echo spelled so is redacted too (#3016).
func TestRedactorEscapedSlash(t *testing.T) {
	r := &Redactor{}
	r.Add("s", "a/b+c")
	got := r.String(`{"error_description":"bad a\/b+c and a/b+c"}`)
	if strings.Contains(got, `a\/b+c`) || strings.Contains(got, "a/b+c") {
		t.Fatalf("not redacted: %s", got)
	}
}

// TestRedactor_AddCredential: a credential is redacted as a secret is, and one
// too short to be a secret rewrites nothing.
func TestRedactor_AddCredential(t *testing.T) {
	t.Parallel()
	r := &Redactor{}
	r.AddCredential("short", "inval")
	r.AddCredential("oauth_client_secret", "sec/ret")
	r.AddCredential("shortest", "abc123") // exactly MinValueLength
	if got := r.String("code abc123"); got != "code [REDACTED:shortest]" {
		t.Fatalf("a credential of the shortest length: got %s", got)
	}
	if got := r.String(`invalid_client sec/ret sec\/ret sec%2Fret`); got != "invalid_client [REDACTED:oauth_client_secret] [REDACTED:oauth_client_secret] [REDACTED:oauth_client_secret]" {
		t.Fatalf("got %s", got)
	}
}
