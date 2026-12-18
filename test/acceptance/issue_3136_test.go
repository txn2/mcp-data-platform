//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3136: the DNS instructions an administrator writes carry
// placeholders, filled in for the domain being added wherever it is added
// (the portal's Add domain, Admin > Domains, manage_site), with a prompt for
// the person's DNS provider's assistant; text with no placeholders reads as
// written; with none saved there is no prompt anywhere.
//
// Wire forms: dns_instructions is a string and domain_addresses a JSON array
// of strings in the settings PUT's object. The admin preview POST takes
// hostname as a string, with text (a string) and domain_addresses (an array)
// each sent and left out. The portal fill route takes hostname as a query
// string. manage_site takes command, site, environment and hostname as
// strings, sent as literal tools/call params.

const template3136 = "In the DNS for {{zone}}, create an **A** record named `{{name}}` with the value `{{address4}}`, " +
	"and **AAAA** `{{address6}}`. For {{domain}}, also point `{{www}}` at it."

// fill3136 is the template filled in for a name under example.test with the
// test's addresses: what every surface must answer.
func fill3136(name string) string {
	return "In the DNS for example.test, create an **A** record named `" + name + "` with the value `198.51.100.20`, " +
		"and **AAAA** `2001:db8::20`. For " + name + ".example.test, also point `www." + name + ".example.test` at it."
}

// setup3136 saves the template and the addresses, putting back what the
// deployment had when the test ends.
func setup3136(t *testing.T, text string) {
	t.Helper()
	keep3045(t)
	keep3137(t)
	save3137(t, []string{"198.51.100.20", "2001:db8::20"}, []string{"198.51.100.20", "2001:db8::20"})
	// Admin > Domains answers the text filled in plain words (no domain is
	// named there), so each replica is waited on for that form.
	save3045(t, map[string]any{field3045: text}, plainWords3136(text))
}

// plainWords3136 is text as a surface naming no domain answers it: each
// placeholder in plain words, the addresses the test saved.
func plainWords3136(text string) string {
	return strings.NewReplacer(
		"{{domain}}", "the domain you add", "{{zone}}", "your domain", "{{name}}", "the name",
		"{{www}}", "www.the domain you add", "{{address4}}", "198.51.100.20", "{{address6}}", "2001:db8::20",
	).Replace(text)
}

func prompt3136(t *testing.T, where string, got map[string]any, filled string) {
	t.Helper()
	p, _ := got["dns_prompt"].(string)
	for _, want := range []string{"example.test", filled, "MX", "CAA"} {
		if !strings.Contains(p, want) {
			t.Errorf("%s: dns_prompt does not carry %q: %q", where, want, p)
		}
	}
}

// TestIssue3136_AddingADomainAnswersTheInstructionsFilledInAndAPrompt:
// add_domain (a site's and an application's), the portal's Add domain and its
// fill route, and Admin > Domains' preview each answer the text filled in for
// the domain with the prompt; get answers the plain-words text at the top and
// the filled text for the domain not yet served in domain_dns; a hostname not
// valid yet is filled with plain words and has no prompt; someone who only
// views the site is answered none of it.
func TestIssue3136_AddingADomainAnswersTheInstructionsFilledInAndAPrompt(t *testing.T) {
	setup3136(t, template3136)
	stamp := unique1579()
	s := newSite2559(t, keyEngineer2559)
	owner, admin := connectAs(t, keyEngineer2559), connect(t)

	a := "acc3136a-" + stamp
	got := owner.call("manage_site", map[string]any{"command": "add_domain", "site": s.name, "environment": "prod", "hostname": a + ".example.test"})
	if got[field3045] != fill3136(a) {
		t.Errorf("add_domain answered %v", got[field3045])
	}
	prompt3136(t, "add_domain", got, fill3136(a))

	app := "acc3136-" + stamp
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance 3136"})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "name": app})
	})
	b := "acc3136b-" + stamp
	if got := admin.call("manage_site", map[string]any{"command": "add_domain", "application": app, "hostname": b + ".example.test"}); got[field3045] != fill3136(b) {
		t.Errorf("add_domain for an application answered %v", got[field3045])
	}

	c := "acc3136c-" + stamp
	status, made := rest2559(t, keyEngineer2559, http.MethodPost, s.path("/domains"), map[string]any{"hostname": c + ".example.test", "environment": "prod"})
	if status != http.StatusCreated || made[field3045] != fill3136(c) {
		t.Errorf("the portal's Add domain answered %d %v", status, made["_raw"])
	}
	prompt3136(t, "the portal's Add domain", made, fill3136(c))

	typed := "acc3136d-" + stamp
	status, fill := rest2559(t, keyEngineer2559, http.MethodGet, s.path("/dns-instructions?hostname="+url.QueryEscape(typed+".example.test")), nil)
	if status != http.StatusOK || fill[field3045] != fill3136(typed) {
		t.Errorf("the fill route answered %d %v", status, fill["_raw"])
	}
	prompt3136(t, "the fill route", fill, fill3136(typed))
	_, half := rest2559(t, keyEngineer2559, http.MethodGet, s.path("/dns-instructions?hostname=shop"), nil)
	if txt, _ := half[field3045].(string); !strings.Contains(txt, "your domain") || half["dns_prompt"] != nil {
		t.Errorf("a hostname not valid yet answered %v", half["_raw"])
	}

	got = owner.call("manage_site", map[string]any{"command": "get", "site": s.name})
	if txt, _ := got[field3045].(string); !strings.Contains(txt, "the domain you add") {
		t.Errorf("get's dns_instructions are not in plain words: %q", txt)
	}
	per, _ := got["domain_dns"].(map[string]any)
	if g, _ := per[a+".example.test"].(map[string]any); g[field3045] != fill3136(a) {
		t.Errorf("get's domain_dns for %s answered %v", a, per)
	}
	_, one := rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil)
	if per, _ := one["domain_dns"].(map[string]any); per[c+".example.test"] == nil {
		t.Errorf("the portal's site carries no domain_dns for %s: %v", c, one["domain_dns"])
	}

	status, shared := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"email": emailDirector2559, "level": "view"})
	want2559(t, "sharing the site to view", status, http.StatusOK, shared)
	if status, _ := rest2559(t, keyDirector2559, http.MethodGet, s.path("/dns-instructions?hostname=x.example.test"), nil); status == http.StatusOK {
		t.Error("someone who only views the site was answered the fill route")
	}
	_, body, _ := connectAs(t, keyDirector2559).callRaw("manage_site", map[string]any{"command": "get", "site": s.name})
	if strings.Contains(body, "domain_dns") || strings.Contains(body, "198.51.100.20") {
		t.Error("get, for a viewer, carries the instructions")
	}
}

// TestIssue3136_ThePreviewFillsSavedOrUnsavedTextForAnAdministrator: the
// preview fills the saved text and addresses with none given, and the text
// and addresses given when they are; it saves nothing; it is refused to
// anyone not an administrator.
func TestIssue3136_ThePreviewFillsSavedOrUnsavedTextForAnAdministrator(t *testing.T) {
	setup3136(t, template3136)
	const route = "/api/v1/admin/sites/dns-instructions"
	status, saved := rest2559(t, keyAdmin2559, http.MethodPost, route, map[string]any{"hostname": "shop.example.test"})
	if status != http.StatusOK || saved[field3045] != fill3136("shop") {
		t.Errorf("the preview of the saved text answered %d %v", status, saved["_raw"])
	}
	prompt3136(t, "the preview", saved, fill3136("shop"))
	_, given := rest2559(t, keyAdmin2559, http.MethodPost, route, map[string]any{
		"hostname": "example.test", "text": "`{{name}}` in {{zone}} to {{address4}}", "domain_addresses": []string{"203.0.113.7"},
	})
	if given[field3045] != "`@` in example.test to 203.0.113.7" {
		t.Errorf("the preview of unsaved text answered %v", given["_raw"])
	}
	_, now := rest2559(t, keyAdmin2559, http.MethodGet, settings3045, nil)
	if now[field3045] != template3136 {
		t.Errorf("the preview changed the saved text: %v", now[field3045])
	}
	if status, _ := rest2559(t, keyEngineer2559, http.MethodPost, route, map[string]any{"hostname": "shop.example.test"}); status != http.StatusForbidden {
		t.Errorf("someone who is not an administrator was answered %d", status)
	}
}

// TestIssue3136_PlainTextReadsAsWrittenAndNoneMeansNoPrompt: text with no
// placeholders is answered as written, still with a prompt; with no text
// saved there is neither instructions nor a prompt on any surface.
func TestIssue3136_PlainTextReadsAsWrittenAndNoneMeansNoPrompt(t *testing.T) {
	plain := "Create a **CNAME** to `edge-" + unique1579() + ".example.net`."
	setup3136(t, plain)
	s := newSite2559(t, keyEngineer2559)
	owner := connectAs(t, keyEngineer2559)
	host := "acc3136p-" + unique1579() + ".example.test"
	got := owner.call("manage_site", map[string]any{"command": "add_domain", "site": s.name, "environment": "prod", "hostname": host})
	if got[field3045] != plain {
		t.Errorf("plain text answered %v", got[field3045])
	}
	if p, _ := got["dns_prompt"].(string); !strings.Contains(p, plain) {
		t.Errorf("the prompt does not carry the text as written: %q", p)
	}

	save3045(t, map[string]any{field3045: ""}, "")
	_, body, _ := owner.callRaw("manage_site", map[string]any{"command": "add_domain", "site": s.name, "environment": "prod", "hostname": "n-" + host})
	_, fill := rest2559(t, keyEngineer2559, http.MethodGet, s.path("/dns-instructions?hostname=x.example.test"), nil)
	_, one := rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil)
	for where, raw := range map[string]string{"add_domain": body, "the fill route": fill["_raw"].(string), "the portal's site": one["_raw"].(string)} { //nolint:errcheck,forcetypeassert // always the raw body
		if strings.Contains(raw, "dns_prompt") || strings.Contains(raw, field3045) || strings.Contains(raw, "domain_dns") {
			t.Errorf("%s, with none saved, carries instructions or a prompt: %s", where, raw)
		}
	}
}
