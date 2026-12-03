//go:build integration

package acceptance

// Acceptance for #2883: a person signs in under more than one address.
//
// Each criterion makes a person in the platform with an assigned persona, a
// Keycloak account for their own address and a second Keycloak account (a
// different subject) for the address an administrator adds as their alias.
//
// Wire forms: the admin REST bodies are JSON objects: a person with email,
// first_name, last_name and personas; an address with address; Make primary
// with address; an API key with name and user_email; a share with
// shared_with_email and permission; a persona with roles, allow_tools,
// allow_connections and external. The person's own REST body is a JSON
// object with address (PUT /api/v1/portal/me/notify-to). save_asset takes
// name, content_type, content and description strings; manage_script takes
// command and name strings; platform_info takes no arguments. Each person
// signs in through the portal's browser sign-in and through the token
// endpoint's password grant, whose id_token an MCP client presents.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const purpose2883 = "Acceptance for #2883: an alias address signs in as the person it belongs to."

// person2883 is a person with an assigned persona, signed in under their own
// address, and the Keycloak account of an address not yet theirs.
type person2883 struct {
	t              *testing.T
	admin          *client
	stamp          string
	persona        string
	primary, alias string
	own            externalSession
}

func newPerson2883(t *testing.T, label string) *person2883 {
	t.Helper()
	admin := connect(t)
	p := &person2883{t: t, admin: admin, stamp: strings.ToLower(unique1579())}
	p.persona = "acc2883-" + label + "-" + p.stamp
	if code := admin.restJSON(http.MethodPost, "/api/v1/admin/personas", map[string]any{
		"name": p.persona, "display_name": "Acceptance 2883 " + label, "roles": []string{"dp_acc2883_" + p.stamp},
		"allow_tools": []string{"*"}, "allow_connections": []string{"*"},
	}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("creating persona %s: HTTP %d", p.persona, code)
	}
	t.Cleanup(func() {
		admin.rest(http.MethodDelete, "/api/v1/admin/personas/"+p.persona+"?confirm=true", http.NoBody)
	})
	p.primary = fmt.Sprintf("acc-2883-%s-%s@example.org", label, p.stamp)
	p.alias = fmt.Sprintf("acc-2883-%s-%s.lastname@example.org", label, p.stamp)
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": p.primary, "first_name": "Ada", "last_name": "Alias", "personas": []string{p.persona},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding %s: %d %v", p.primary, status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/users/"+p.primary, http.NoBody) })
	kcUser2883(t, p.primary, true, nil)
	kcUser2883(t, p.alias, true, nil)
	p.own = p.signIn(p.primary, p.primary)
	return p
}

// path is the person's admin route plus rest.
func (p *person2883) path(rest string) string {
	return "/api/v1/admin/people/" + url.PathEscape(p.primary) + rest
}

// addAlias adds the alias as the administrator and waits for every replica to
// resolve it.
func (p *person2883) addAlias() {
	p.t.Helper()
	if status, out := p.admin.rest(http.MethodPost, p.path("/addresses"), jsonBody(p.t, map[string]any{"address": p.alias})); status != http.StatusOK && status != http.StatusCreated {
		p.t.Fatalf("adding the alias: %d %v", status, out)
	}
}

// signIn signs address in through the browser and the token endpoint,
// waiting until the portal answers it as the person at want.
func (p *person2883) signIn(address, want string) externalSession {
	p.t.Helper()
	var s externalSession
	waitFor(p.t, address+" signing in as "+want, func() (bool, string) {
		s = signIn2290(p.t, address)
		_, me := s.do(p.t, http.MethodGet, "/api/v1/portal/me", nil)
		return me["email"] == want && me["persona"] == p.persona, asJSON(me)
	})
	return s
}

// me is GET /api/v1/portal/me through a bearer token on every replica; it
// fails unless each answers alike, and returns the last answer.
func me2883(t *testing.T, token string) (int, map[string]any) {
	t.Helper()
	var status int
	var me map[string]any
	for _, r := range replicas(t) {
		rc := &client{t: t, ctx: t.Context(), apiKey: token, base: r.base}
		status, me = rc.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	}
	return status, me
}

func (p *person2883) asset(c *client, label string) string {
	p.t.Helper()
	saved := c.call("save_asset", map[string]any{
		"name": "acc-2883 " + label + " " + p.stamp, "content_type": "text/html",
		"content": "<p>acc-2883</p>", "description": "Acceptance #2883.", "purpose": purpose2883,
	})
	id, _ := saved["asset_id"].(string)
	if id == "" {
		p.t.Fatalf("save_asset answered no id: %v", saved)
	}
	p.t.Cleanup(func() { _, _, _ = p.admin.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

func (p *person2883) share(assetID, with string) {
	p.t.Helper()
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares", jsonBody(p.t, map[string]any{
		"shared_with_email": with, "permission": "viewer",
	})); status != http.StatusCreated {
		p.t.Fatalf("sharing %s with %s: %d %v", assetID, with, status, out)
	}
}

func opens2883(t *testing.T, s externalSession, assetID string) (bool, map[string]any) {
	t.Helper()
	status, out := s.do(t, http.MethodGet, "/api/v1/portal/assets/"+assetID, nil)
	return status == http.StatusOK, out
}

// kcRoles2883 creates realm roles and returns their representations; each is
// removed when the test ends.
func kcRoles2883(t *testing.T, roles ...string) []any {
	t.Helper()
	token := kcAdminToken2061(t)
	reps := []any{}
	for _, role := range roles {
		if status, out := kcAdmin2061(t, token, http.MethodPost, "/roles", map[string]any{"name": role}); status != http.StatusCreated {
			t.Fatalf("creating the Keycloak role %s: %d %s", role, status, out)
		}
		t.Cleanup(func() { kcAdmin2061(t, kcAdminToken2061(t), http.MethodDelete, "/roles/"+role, nil) })
		_, raw := kcAdmin2061(t, token, http.MethodGet, "/roles/"+role, nil)
		var rep map[string]any
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatalf("reading the Keycloak role %s: %s", role, raw)
		}
		reps = append(reps, rep)
	}
	return reps
}

// kcUser2883 creates a Keycloak account for email holding roles, removed when
// the test ends.
func kcUser2883(t *testing.T, email string, verified bool, roles []any) {
	t.Helper()
	token := kcAdminToken2061(t)
	if status, out := kcAdmin2061(t, token, http.MethodPost, "/users", map[string]any{
		"username": email, "email": email, "enabled": true, "emailVerified": verified,
		"firstName": "Acceptance", "lastName": "Alias",
		"credentials": []any{map[string]any{"type": "password", "value": issue2290Password, "temporary": false}},
	}); status != http.StatusCreated {
		t.Fatalf("creating the Keycloak user %s: %d %s", email, status, out)
	}
	_, out := kcAdmin2061(t, token, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(email), nil)
	var users []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &users); err != nil || len(users) != 1 {
		t.Fatalf("finding the Keycloak user %s: %s", email, out)
	}
	t.Cleanup(func() { kcAdmin2061(t, kcAdminToken2061(t), http.MethodDelete, "/users/"+users[0].ID, nil) })
	if len(roles) > 0 {
		if status, out := kcAdmin2061(t, token, http.MethodPost, "/users/"+users[0].ID+"/role-mappings/realm", roles); status != http.StatusNoContent {
			t.Fatalf("giving %s its roles: %d %s", email, status, out)
		}
	}
}

// Signing in as the alias opens the person's assets, scripts and shares under
// their personas, as their own subject; what the alias creates is theirs, and
// an asset shared to the alias opens under either address.
func TestIssue2883_TheAliasSignsInAsThePerson(t *testing.T) {
	p := newPerson2883(t, "in")
	ownMCP := connectAs(t, p.own.idToken)
	mine := p.asset(ownMCP, "own")
	script := "acc2883_" + strings.ReplaceAll(p.stamp, "-", "_")
	ownMCP.saveScript(map[string]any{"command": "create", "name": script, "source": "def main():\n    \"\"\"Returns one.\"\"\"\n    return 1\n"}, nil)
	t.Cleanup(func() {
		_, _, _ = p.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": script})
	})
	sharedToPrimary := p.asset(p.admin, "to-primary")
	p.share(sharedToPrimary, p.primary)

	p.addAlias()
	alias := p.signIn(p.alias, p.primary)
	if alias.userID != p.own.userID {
		t.Errorf("the alias signed in as subject %q, want the person's own %q", alias.userID, p.own.userID)
	}
	for label, id := range map[string]string{"their own asset": mine, "an asset shared with their own address": sharedToPrimary} {
		if ok, out := opens2883(t, alias, id); !ok {
			t.Errorf("the alias opening %s: %v", label, out)
		}
	}
	aliasMCP := connectAs(t, alias.idToken)
	if got := aliasMCP.call("manage_script", map[string]any{"command": "get", "name": script}); got["name"] != script {
		t.Errorf("the alias reading the person's script: %v", got)
	}

	sharedToAlias := p.asset(p.admin, "to-alias")
	p.share(sharedToAlias, p.alias)
	for label, s := range map[string]externalSession{"their own address": p.own, "the alias": alias} {
		if ok, out := opens2883(t, s, sharedToAlias); !ok {
			t.Errorf("an asset shared with the alias does not open under %s: %v", label, out)
		}
	}

	created := p.asset(aliasMCP, "by-alias")
	_, out := p.own.do(t, http.MethodGet, "/api/v1/portal/assets/"+created, nil)
	if raw := asJSON(out); !strings.Contains(raw, `"owner_email":"`+p.primary+`"`) {
		t.Errorf("an asset made under the alias is not owned by the person's own address: %s", firstRunes(raw, 500))
	}
}

// The audit row of a call through the alias records the person as the user
// and the alias as the address that signed in.
func TestIssue2883_TheAuditRowNamesThePersonAndTheAddressUsed(t *testing.T) {
	p := newPerson2883(t, "audit")
	p.addAlias()
	alias := p.signIn(p.alias, p.primary)
	c := connectAs(t, alias.idToken)
	c.call("platform_info", nil)
	db := devDB(t)
	waitFor(t, "an audit row of the alias's call", func() (bool, string) {
		var email, signedIn string
		err := db.QueryRowContext(t.Context(), `SELECT coalesce(user_email, ''), coalesce(signed_in_email, '') FROM audit_logs
			WHERE tool_name = 'platform_info' AND signed_in_email = $1 ORDER BY timestamp DESC LIMIT 1`, p.alias).Scan(&email, &signedIn)
		if err != nil {
			return false, err.Error()
		}
		return email == p.primary && signedIn == p.alias, email + " / " + signedIn
	})
}

// Adding an alias emails the person's own address; once they choose the alias
// for notifications, a notification goes there and not to their own address.
func TestIssue2883_MailGoesWhereThePersonChooses(t *testing.T) {
	p := newPerson2883(t, "mail")
	p.addAlias()
	issue2090WaitMail(t, p.primary, "An address was added to your account", 1)

	if status, out := p.own.do(t, http.MethodPut, "/api/v1/portal/me/notify-to", map[string]any{"address": p.alias}); status != http.StatusOK {
		t.Fatalf("choosing the alias for notifications: %d %v", status, out)
	}
	id := p.asset(p.admin, "notify")
	p.share(id, p.primary)
	title := "acc-2883 notify " + p.stamp
	issue2090WaitMail(t, p.alias, title, 1)
	if n := issue2090Mail(t, p.primary, title); n != 0 {
		t.Errorf("%d share email(s) reached the person's own address after they chose the alias", n)
	}
}

// A token for the alias whose email_verified is false does not reach the
// person, and after the alias is removed a session through it no longer does.
func TestIssue2883_AnUnverifiedOrRemovedAliasIsNotThePerson(t *testing.T) {
	p := newPerson2883(t, "gone")
	unverified := fmt.Sprintf("acc-2883-unverified-%s@example.org", p.stamp)
	kcUser2883(t, unverified, false, nil)
	if status, out := p.admin.rest(http.MethodPost, p.path("/addresses"), jsonBody(t, map[string]any{"address": unverified})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("adding the unverified address: %d %v", status, out)
	}
	p.addAlias()
	alias := p.signIn(p.alias, p.primary)

	token := issue1759SignIn(t, unverified, issue2290Password)
	if status, me := me2883(t, token); status == http.StatusOK && (me["email"] == p.primary || me["persona"] == p.persona) {
		t.Errorf("a token with email_verified false reached the person: %v", me)
	}

	if status, out := p.admin.rest(http.MethodDelete, p.path("/addresses/"+url.PathEscape(p.alias)), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("removing the alias: %d %v", status, out)
	}
	waitFor(t, "the alias's session no longer reaching the person", func() (bool, string) {
		status, me := alias.do(t, http.MethodGet, "/api/v1/portal/me", nil)
		return status != http.StatusOK || (me["email"] != p.primary && me["persona"] != p.persona), fmt.Sprint(status, " ", asJSON(me))
	})
}

// An address the platform already knows is refused as an alias, naming what
// it found: a person who signed in and holds a bound key, an address with an
// active share, an external account, another person's own address and
// another person's alias. Only an administrator may add one.
func TestIssue2883_AKnownAddressIsRefusedSayingWhy(t *testing.T) {
	p := newPerson2883(t, "refuse")
	other := newPerson2883(t, "other")
	other.addAlias()

	keyName := "acc2883-bound-" + other.stamp
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": keyName, "user_email": other.primary})); status != http.StatusCreated {
		t.Fatalf("issuing a key for %s: %d %v", other.primary, status, out)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+keyName, http.NoBody) })

	shared := fmt.Sprintf("acc-2883-shared-%s@example.org", p.stamp)
	p.share(p.asset(p.admin, "shared"), shared)

	ext := newPersona2290(t, p.admin, "ext2883", map[string]any{"external": true})
	external := newPerson2290(t, p.admin, ext, "ext2883")

	for _, tc := range []struct {
		label, address string
		want           []string
	}{
		{"a person who signed in and holds a bound key", other.primary, []string{`"person":true`, `"signed_in":true`, `"bound_keys":1`}},
		{"another person's alias", other.alias, []string{`"alias":true`}},
		{"an address with an active share", shared, []string{`"shares":1`}},
		{"an external account", external.email, []string{`"person":true`}},
	} {
		status, out := p.admin.rest(http.MethodPost, p.path("/addresses"), jsonBody(t, map[string]any{"address": tc.address}))
		raw := asJSON(out)
		if status != http.StatusConflict {
			t.Errorf("%s: adding it answered %d %s, want 409", tc.label, status, raw)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(raw, w) {
				t.Errorf("%s: the refusal does not say %s: %s", tc.label, w, raw)
			}
		}
	}

	peer := &client{t: t, ctx: t.Context(), apiKey: devPeerAPIKey, base: baseURL()}
	if status, _ := peer.rest(http.MethodPost, p.path("/addresses"), jsonBody(t, map[string]any{"address": "acc-2883-nope-" + p.stamp + "@example.org"})); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a non-administrator adding an alias answered %d, want 403", status)
	}
}

// Make primary swaps which address is shown and emailed, and the person keeps
// every record.
func TestIssue2883_MakePrimarySwapsTheAddressesAndKeepsTheRecords(t *testing.T) {
	p := newPerson2883(t, "swap")
	mine := p.asset(connectAs(t, p.own.idToken), "kept")
	p.addAlias()
	if status, out := p.admin.rest(http.MethodPut, p.path("/primary"), jsonBody(t, map[string]any{"address": p.alias})); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Make primary: %d %v", status, out)
	}
	_, detail := p.admin.rest(http.MethodGet, p.path(""), http.NoBody)
	if detail["primary_email"] != p.alias || detail["email"] != p.primary {
		t.Errorf("after Make primary: email=%v primary_email=%v, want the record kept at %s and %s shown", detail["email"], detail["primary_email"], p.primary, p.alias)
	}
	aliases := asSlice2882(detail["aliases"])
	if len(aliases) != 1 || aliases[0] != p.primary {
		t.Errorf("after Make primary the person's other address is %v, want %s", aliases, p.primary)
	}
	for label, address := range map[string]string{"their first address": p.primary, "the address now primary": p.alias} {
		s := p.signIn(address, p.primary)
		if ok, out := opens2883(t, s, mine); !ok {
			t.Errorf("signed in under %s, the person cannot open what they made before: %v", label, out)
		}
	}
}
