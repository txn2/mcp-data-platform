package hostlist

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

var payments = List{BaseURL: "https://invoices.example.com/v1", Hosts: Normalize([]string{"payouts.example.com", " Disputes.Example.com"})}

func TestNormalize(t *testing.T) {
	if Normalize(nil) != nil {
		t.Error("no hosts must be nil")
	}
	if strings.Join(payments.Hosts, ",") != "payouts.example.com,disputes.example.com" {
		t.Errorf("hosts = %v", payments.Hosts)
	}
}

func TestValidate(t *testing.T) {
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = string(rune('a'+i)) + ".example.com"
	}
	with := func(base string, hosts ...string) List { return List{BaseURL: base, Hosts: hosts} }
	const b = "https://invoices.example.com"
	for want, l := range map[string]List{
		"without https://":          with(b, "https://payouts.example.com"),
		"a port or a path":          with(b, "payouts.example.com/v2"),
		"wildcards are not allowed": with(b, "*.example.com"),
		"remove the port":           with(b, "payouts.example.com:8443"),
		"without a user name":       with(b, "me@payouts.example.com"),
		"is not a hostname":         with(b, "pay_outs.example.com"),
		"base URL's host already":   with(b, "invoices.example.com"),
		"listed twice":              with(b, "a.example.com", "a.example.com"),
		"10.0.0.7\" is a private":   with(b, "10.0.0.7"),
		"internal\" is a private":   with(b, "billing.internal"),
		"at most 10":                with(b, eleven...),
		"needs an https base_url":   with("http://invoices.example.com", "a.example.com"),
		"https base_url":            with("https://%zz", "a.example.com"),
	} {
		if err := l.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v; want %q", l.Hosts, err, want)
		}
	}
	for _, l := range []List{
		{BaseURL: b},
		payments,
		with("https://localhost:8443", "127.0.0.1", "::1", "billing.internal"),
		with(b, "8.8.8.8", "payouts.example.com."),
	} {
		if err := l.Validate(); err != nil {
			t.Errorf("%v: %v", l.Hosts, err)
		}
	}
}

func TestResolve(t *testing.T) {
	for _, tc := range []struct {
		path, host, wantHost, wantPath, wantErr string
	}{
		{path: "/invoices", wantPath: "/invoices"},
		{path: "https://payouts.example.com/v1/payouts", wantHost: "payouts.example.com", wantPath: "/payouts"},
		// The path is the one that was written: an encoded slash does not
		// become a segment because something else in it had to be encoded.
		{path: "https://payouts.example.com/v1/files/a%2Fb c", wantHost: "payouts.example.com", wantPath: "/files/a%2Fb%20c"},
		{path: "https://payouts.example.com/v1/jobs/7%3Ax:run", wantHost: "payouts.example.com", wantPath: "/jobs/7%3Ax:run"},
		{path: "https://PAYOUTS.example.com:443/v1", wantHost: "payouts.example.com", wantPath: "/"},
		{path: "https://invoices.example.com/v1/x", wantPath: "/x"},
		{path: "/disputes", host: "Disputes.example.com", wantHost: "disputes.example.com", wantPath: "/disputes"},
		{path: "/x", host: "invoices.example.com", wantPath: "/x"},
		{path: "https://evil.example.net/v1/x", wantErr: "allowed hosts: invoices.example.com, payouts.example.com, disputes.example.com"},
		{path: "/x", host: "evil.example.net", wantErr: "is not one this connection may call"},
		// A host off the list is refused as one whatever its scheme or port.
		{path: "http://evil.example.net:8080/v1/x", wantErr: "allowed hosts: invoices.example.com"},
		{path: "http://payouts.example.com/v1/x", wantErr: "must use https://"},
		{path: "https://payouts.example.com:8443/v1/x", wantErr: "must use port 443"},
		{path: "https://me:pw@payouts.example.com/v1/x", wantErr: "user name or password"},
		{path: "https://payouts.example.com/v1x/x", wantErr: "must start with the base URL's path"},
		{path: "https://payouts.example.com/v1/x", host: "disputes.example.com", wantErr: "differ"},
		{path: "https://%zz", wantErr: "does not parse"},
	} {
		host, path, err := payments.Resolve(tc.host, tc.path)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s %s: err = %v; want %q", tc.path, tc.host, err, tc.wantErr)
			}
			continue
		}
		if err != nil || host != tc.wantHost || path != tc.wantPath {
			t.Errorf("%s %s = %q %q, %v; want %q %q", tc.path, tc.host, host, path, err, tc.wantHost, tc.wantPath)
		}
	}
	// A base URL with no path takes any path; one that does not parse refuses
	// a whole URL.
	if _, path, err := (List{BaseURL: "https://a.example.com", Hosts: []string{"b.example.com"}}).Resolve("", "https://b.example.com"); err != nil || path != "/" {
		t.Errorf("no base path = %q, %v", path, err)
	}
	if _, _, err := (List{BaseURL: "https://%zz"}).Resolve("", "https://b.example.com/x"); err == nil {
		t.Error("a base URL that does not parse must refuse a whole URL")
	}
}

func TestBaseForAbsoluteOnServerHost(t *testing.T) {
	l := List{BaseURL: "https://localhost:8443/api", Hosts: []string{"::1", "127.0.0.1"}}
	for host, want := range map[string]string{
		"":          "https://localhost:8443/api",
		"LOCALHOST": "https://localhost:8443/api",
		"::1":       "https://[::1]:8443/api",
		"127.0.0.1": "https://127.0.0.1:8443/api",
	} {
		if got, err := l.BaseFor(host); err != nil || got != want {
			t.Errorf("BaseFor(%q) = %q, %v; want %q", host, got, err, want)
		}
	}
	noPort := List{BaseURL: "https://a.example.com", Hosts: []string{"::1"}}
	if got, _ := noPort.BaseFor("::1"); got != "https://[::1]" {
		t.Errorf("an IPv6 host with no port = %q", got)
	}
	if _, err := l.BaseFor("evil.example.net"); err == nil || !strings.Contains(err.Error(), "allowed hosts") {
		t.Errorf("an unlisted host = %v", err)
	}
	if _, err := (List{BaseURL: "https://%zz", Hosts: []string{"b.example.com"}}).BaseFor("b.example.com"); err == nil {
		t.Error("a base URL that does not parse must be refused")
	}
	if got := l.AbsoluteOn("127.0.0.1", "/x"); got != "https://127.0.0.1:8443/api/x" {
		t.Errorf("AbsoluteOn = %q", got)
	}
	if got := l.AbsoluteOn("evil.example.net", "/x"); got != "/x" {
		t.Errorf("AbsoluteOn unlisted = %q", got)
	}
	servers := openapi3.Servers{nil, {URL: "https://evil.example.net"}, {URL: "https://%zz"}, {URL: "https://PAYOUTS.example.com/v1"}}
	if got := payments.ServerHost(&servers); got != "payouts.example.com" {
		t.Errorf("ServerHost = %q", got)
	}
	if got := payments.ServerHost(nil); got != "" {
		t.Errorf("no servers = %q", got)
	}
	prefixed := payments
	prefixed.ErrPrefix = "apigateway: "
	for _, path := range []string{"https://evil.example.net/v1", "http://payouts.example.com/v1", "https://payouts.example.com/v1"} {
		if _, _, err := prefixed.Resolve("disputes.example.com", path); err == nil || !strings.HasPrefix(err.Error(), "apigateway: ") {
			t.Errorf("%s: %v; want the prefix", path, err)
		}
	}
	if _, err := (List{BaseURL: "https://%zz", Hosts: []string{"b.example.com"}, ErrPrefix: "apigateway: "}).BaseFor("b.example.com"); err == nil || !strings.HasPrefix(err.Error(), "apigateway: ") {
		t.Errorf("BaseFor = %v; want the prefix", err)
	}
	if got := (List{BaseURL: "https://%zz"}).BaseHost(); got != "" {
		t.Errorf("BaseHost of an unparsable URL = %q", got)
	}
	if got := effectivePort(&url.URL{Scheme: "http", Host: "a"}); got != "80" {
		t.Errorf("http default port = %q", got)
	}
}

// TestRefusalKeepsTheCallersPrefix: a refusal carries the prefix the caller
// set and still unwraps to the refusal itself.
func TestRefusalKeepsTheCallersPrefix(t *testing.T) {
	l := payments
	l.ErrPrefix = "apigateway: "
	err := l.refusal("evil.example.net")
	if !strings.HasPrefix(err.Error(), "apigateway: host \"evil.example.net\"") {
		t.Fatalf("refusal = %q", err)
	}
	inner := errors.Unwrap(err)
	if inner == nil || strings.HasPrefix(inner.Error(), "apigateway: ") {
		t.Errorf("unwrapped = %v", inner)
	}
}
