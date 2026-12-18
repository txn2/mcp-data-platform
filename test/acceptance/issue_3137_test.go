//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3137: an administrator saves the Domain addresses site
// domains point at, under Admin > Settings > Sites; the certificate check
// compares a domain that is not served with them, and with none saved makes
// no comparison, never taking the portal's own hostname for them.
//
// Wire forms: domain_addresses is a JSON array of strings in the settings
// PUT's object: addresses (IPv4 and IPv6, one written non-canonically and one
// twice), [] and the key left out are each sent, and a hostname in it is sent
// to be refused. manage_site takes command and site as strings, sent as
// literal tools/call params. On the dev stack no domain resolves to a public
// address, so the certificate reached through the real surface is not_served
// (a name under .example.test) or private (*.internal); that an issued
// certificate never carries the comparison is proved by sitecert's
// TestPointAt.

const field3137 = "domain_addresses"

// save3137 saves the Domain addresses (nil leaves the key out) and waits for
// every replica to answer want on the administrators' domain list.
func save3137(t *testing.T, addrs any, want []string) {
	t.Helper()
	status, got := rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{field3137: addrs}))
	want2559(t, "saving the Domain addresses", status, http.StatusOK, got)
	for _, rep := range replicas(t) {
		pollUntil(t, "the Domain addresses on "+rep.name, pollFor2518, func() (bool, string) {
			_, list := restOn2559(t, rep.base, keyAdmin2559, http.MethodGet, "/api/v1/admin/sites/domains", nil)
			return slices.Equal(strs3137(list[field3137]), want), "not the saved addresses"
		})
	}
}

// keep3137 puts back the addresses the deployment had when the test ends.
func keep3137(t *testing.T) {
	t.Helper()
	before := strs3137(settings3045With(t, nil)[field3137])
	t.Cleanup(func() {
		_, _ = rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{field3137: before}))
	})
}

func strs3137(v any) []string {
	out := []string{}
	items, _ := v.([]any)
	for _, it := range items {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestIssue3137_TheAddressesAreSavedCanonicalAndAHostnameIsRefused: saved
// addresses read back canonical, sorted and each once; a hostname is refused
// with the reason and changes nothing; a save that leaves them out keeps
// them; [] clears them.
func TestIssue3137_TheAddressesAreSavedCanonicalAndAHostnameIsRefused(t *testing.T) {
	keep3137(t)
	want := []string{"198.51.100.20", "2001:db8::20"}
	save3137(t, []string{"2001:DB8:0::20", "198.51.100.20", "198.51.100.20"}, want)
	_, got := rest2559(t, keyAdmin2559, http.MethodGet, settings3045, nil)
	if !slices.Equal(strs3137(got[field3137]), want) {
		t.Fatalf("read back %v", got["_raw"])
	}

	status, refused := rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{field3137: []string{"edge.example.net"}}))
	raw, _ := refused["_raw"].(string)
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "not an IP address") {
		t.Fatalf("a hostname answered %d %s", status, raw)
	}
	save3137(t, nil, want)
	save3137(t, []string{}, []string{})
	if status, got := rest2559(t, keyEngineer2559, http.MethodPut, settings3045, map[string]any{field3137: []string{"198.51.100.1"}}); status != http.StatusForbidden {
		t.Errorf("someone who is not an administrator saved them: %d %v", status, got["_raw"])
	}
}

// TestIssue3137_ACertificateIsComparedOnlyWithTheSavedAddresses: with none
// saved, a domain not served answers no expected anywhere (the portal's site,
// Admin > Domains, manage_site domains); once saved, the same stored
// certificate answers them as expected on each, at once and with no new
// check; a private name never does; cleared again, expected is gone.
func TestIssue3137_ACertificateIsComparedOnlyWithTheSavedAddresses(t *testing.T) {
	keep3137(t)
	save3137(t, []string{}, []string{})
	s := newSite3114(t)
	if c := s.certOf(t, s.unresolved); c["state"] != "not_served" || c["expected"] != nil {
		t.Fatalf("with no Domain addresses the portal answered %v", c)
	}
	owner := connectAs(t, keyEngineer2559)
	expectedOn := func() map[string]any {
		t.Helper()
		_, site := rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil)
		_, admin := rest2559(t, keyAdmin2559, http.MethodGet, "/api/v1/admin/sites/domains", nil)
		tool := owner.call("manage_site", map[string]any{"command": "domains", "site": s.name})
		return map[string]any{
			"portal":           certIn3114(site["domains"], s.unresolved)["expected"],
			"admin":            certIn3114(admin["addresses"], s.unresolved)["expected"],
			"manage_site":      certIn3114(tool["domains"], s.unresolved)["expected"],
			"private (portal)": certIn3114(site["domains"], s.private)["expected"],
			"private (admin)":  certIn3114(admin["addresses"], s.private)["expected"],
			"private (manage)": certIn3114(tool["domains"], s.private)["expected"],
		}
	}
	for where, v := range expectedOn() {
		if v != nil {
			t.Errorf("with no Domain addresses %s answered expected %v", where, v)
		}
	}

	want := []string{"198.51.100.20", "2001:db8::20"}
	save3137(t, want, want)
	for where, v := range expectedOn() {
		private := strings.HasPrefix(where, "private")
		if private && v != nil {
			t.Errorf("%s answered expected %v", where, v)
		}
		if !private && !slices.Equal(strs3137(v), want) {
			t.Errorf("%s answered expected %v, want %v", where, v, want)
		}
	}

	save3137(t, []string{}, []string{})
	for where, v := range expectedOn() {
		if v != nil {
			t.Errorf("cleared, %s still answered expected %v", where, v)
		}
	}
}
