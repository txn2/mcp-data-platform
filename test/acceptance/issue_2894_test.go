//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Issue #2894: an alias is an address the person already receives things at.
// What was shared to it before it became theirs follows the person: an asset,
// a collection and a saved view shared to an address that never signed in
// open for the person, signed in under their own address, once an
// administrator adds the address as their alias, and not before. A key bound
// to the address authenticates as the person. A directory entry an
// administrator added for the address, never signed in, becomes the person.
// An address someone signed in with is refused naming the sign-in, and
// another person's address is refused naming that person; a refused add moves
// nothing. Check answers what an add would move, changing nothing, and the add
// records what moved in its audit row.
//
// Wire forms: the admin REST bodies are JSON objects: a person with email,
// first_name, last_name and personas; an address with address; an API key
// with name and user_email; a share with shared_with_email and permission; a
// saved view with name, layout and filters (an object). GET .../addresses/check
// takes address in the query. manage_asset takes action, name and sections (a
// list of objects); save_asset takes name, content_type, content and
// description strings. The dialog criterion runs in Chromium
// (ui/e2e/people-alias): the browser's own typing and clicks. No parameter
// touched admits a second form.

// addressCheck2894 is GET .../addresses/check for address, as the administrator.
func (p *person2883) addressCheck2894(address string) map[string]any {
	p.t.Helper()
	status, out := p.admin.rest(http.MethodGet, p.path("/addresses/check?address="+url.QueryEscape(address)), http.NoBody)
	if status != http.StatusOK {
		p.t.Fatalf("checking %s: %d %v", address, status, out)
	}
	return out
}

// collection2894 is a collection holding assetID, shared to with as a viewer.
func (p *person2883) collection2894(assetID, with string) string {
	p.t.Helper()
	coll := p.admin.call("manage_asset", map[string]any{
		"action": "create_collection", "name": "acc-2894 collection " + p.stamp,
		"sections": []any{map[string]any{"title": "Only", "items": []any{map[string]any{"asset_id": assetID}}}},
	})
	id, _ := coll["collection_id"].(string)
	p.t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/portal/collections/"+id, http.NoBody) })
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/portal/collections/"+id+"/shares", jsonBody(p.t, map[string]any{
		"shared_with_email": with, "permission": "viewer",
	})); status != http.StatusCreated {
		p.t.Fatalf("sharing the collection with %s: %d %v", with, status, out)
	}
	return id
}

// view2894 is a saved view shared to with as a viewer.
func (p *person2883) view2894(with string) string {
	p.t.Helper()
	id := view2505(p.t, p.admin, map[string]any{"name": "acc-2894 view " + p.stamp, "layout": "table", "filters": map[string]any{"tags": []any{"acc2894"}}})
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/portal/views/"+id+"/shares", jsonBody(p.t, map[string]any{
		"shared_with_email": with, "permission": "viewer",
	})); status != http.StatusCreated {
		p.t.Fatalf("sharing the view with %s: %d %v", with, status, out)
	}
	return id
}

// opens2894 reports whether s opens path through the portal.
func opens2894(t *testing.T, s externalSession, path string) bool {
	t.Helper()
	status, _ := s.do(t, http.MethodGet, path, nil)
	return status == http.StatusOK
}

// TestIssue2894_SharesToTheAddressFollowThePerson: an asset, a collection and
// a saved view shared to an address that never signed in do not open for the
// person until the address is their alias; Check names what will move before
// the add and changes nothing; then all three open under the person's own
// sign-in, and the add's audit row records what moved.
func TestIssue2894_SharesToTheAddressFollowThePerson(t *testing.T) {
	p := newPerson2883(t, "shares")
	assetID := p.asset(p.admin, "shared")
	p.share(assetID, p.alias)
	collID := p.collection2894(p.asset(p.admin, "in collection"), p.alias)
	viewID := p.view2894(p.alias)
	paths := map[string]string{
		"the asset":      "/api/v1/portal/assets/" + assetID,
		"the collection": "/api/v1/portal/collections/" + collID,
		"the view":       "/api/v1/portal/views/" + viewID,
	}
	for what, path := range paths {
		if opens2894(t, p.own, path) {
			t.Fatalf("%s opens for the person before the address is theirs", what)
		}
	}

	check := p.addressCheck2894(p.alias)
	moves := asMap(check["moves"])
	if check["refused"] != nil || moves["shares"] != float64(2) || moves["view_shares"] != float64(1) {
		t.Fatalf("Check names %v, want 2 shares and 1 view share", asJSON(check))
	}
	if again := asMap(p.addressCheck2894(p.alias)["moves"]); again["shares"] != float64(2) {
		t.Fatalf("a second Check finds %v: the first one moved something", asJSON(again))
	}

	start := time.Now().Add(-time.Second)
	p.addAlias()
	for what, path := range paths {
		waitFor(t, what+" opening for the person under their own address", func() (bool, string) {
			return opens2894(t, p.own, path), path
		})
	}
	awaitAudit2269(t, start, "people.add_address", p.primary, `"moved"`, `"shares": 2`)
}

// TestIssue2894_AKeyBoundToTheAddressIsThePerson: a key can be bound only to
// an address the platform has seen sign in, and such an address is never an
// alias; so the key bound to an alias is the one issued after the add, and it
// is bound to the person and authenticates as them.
func TestIssue2894_AKeyBoundToTheAddressIsThePerson(t *testing.T) {
	p := newPerson2883(t, "key")
	name := "acc2894-key-" + p.stamp
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name + "-early", "user_email": p.alias})); status != http.StatusBadRequest {
		t.Fatalf("a key bound to an address no one signed in with answered %d %v, want 400", status, out)
	}
	p.addAlias()
	status, key := p.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name, "user_email": p.alias}))
	if status != http.StatusCreated {
		t.Fatalf("issuing a key for the alias %s: %d %v", p.alias, status, key)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	waitFor(t, "the key answering as the person", func() (bool, string) {
		_, me := me2883(t, fmt.Sprint(key["key"]))
		return me["email"] == p.primary && me["persona"] == p.persona, asJSON(me)
	})
}

// TestIssue2894_AnAddedEntryThatNeverSignedInBecomesThePerson: an address an
// administrator added to Users that never signed in can be added as an alias,
// and Users no longer lists it as a person of its own.
func TestIssue2894_AnAddedEntryThatNeverSignedInBecomesThePerson(t *testing.T) {
	p := newPerson2883(t, "entry")
	if status, out := p.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": p.alias, "first_name": "Ada", "last_name": "Entry",
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding %s to Users: %d %v", p.alias, status, out)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+p.alias, http.NoBody) })
	if moves := asMap(p.addressCheck2894(p.alias)["moves"]); moves["directory_entry"] != true {
		t.Fatalf("Check does not name the directory entry: %v", asJSON(moves))
	}
	p.addAlias()
	status, out := p.admin.rest(http.MethodGet, "/api/v1/admin/people?q="+url.QueryEscape(p.stamp), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing people: %d %v", status, out)
	}
	people, _ := out["people"].([]any)
	for _, raw := range people {
		if row := asMap(raw); row["email"] == p.alias {
			t.Errorf("Users still lists %s as a person of its own: %v", p.alias, asJSON(row))
		}
	}
	if !strings.Contains(asJSON(out), p.alias) {
		t.Errorf("Users does not list %s as the person's address: %s", p.alias, firstRunes(asJSON(out), 600))
	}
}

// TestIssue2894_ARefusedAddMovesNothing: an address someone signed in with is
// refused naming the sign-in, and another person's address naming that
// person; the share addressed to the signed-in address stays theirs.
func TestIssue2894_ARefusedAddMovesNothing(t *testing.T) {
	p := newPerson2883(t, "refused")
	other := newPerson2883(t, "holder")
	other.addAlias()

	signedIn := p.alias
	signIn2290(t, signedIn)
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+signedIn, http.NoBody) })
	waitFor(t, signedIn+"'s sign-in recorded", func() (bool, string) {
		check := p.addressCheck2894(signedIn)
		return strings.Contains(asJSON(check["refused"]), "address_signed_in"), asJSON(check)
	})
	assetID := p.asset(p.admin, "to the signed-in address")
	p.share(assetID, signedIn)

	for _, tc := range []struct {
		label, address, code, says string
	}{
		{"an address someone signed in with", signedIn, "address_signed_in", "signed in"},
		{"another person's alias", other.alias, "address_held", other.primary},
	} {
		check := p.addressCheck2894(tc.address)
		if refused := asJSON(check["refused"]); !strings.Contains(refused, tc.code) || !strings.Contains(refused, tc.says) {
			t.Errorf("%s: Check answers %s, want %s naming %q", tc.label, asJSON(check), tc.code, tc.says)
		}
		status, out := p.admin.rest(http.MethodPost, p.path("/addresses"), jsonBody(t, map[string]any{"address": tc.address}))
		if raw := asJSON(out); status != http.StatusConflict || !strings.Contains(raw, tc.code) || !strings.Contains(raw, tc.says) {
			t.Errorf("%s: adding it answered %d %s", tc.label, status, raw)
		}
	}
	if opens, _ := opens2883(t, p.own, assetID); opens {
		t.Error("the share to the signed-in address moved to the person on a refused add")
	}
}

// TestIssue2894_TheDialogShowsWhatMovesBeforeAdd: in Admin > Users, the Add
// address dialog shows what is addressed to the address and will follow the
// person before the administrator confirms, refuses an address someone signed
// in with before Add, and adding it moves the shares with the alias.
func TestIssue2894_TheDialogShowsWhatMovesBeforeAdd(t *testing.T) {
	p := newPerson2883(t, "dialog")
	assetID := p.asset(p.admin, "for the dialog")
	p.share(assetID, p.alias)
	p.view2894(p.alias)
	other := newPerson2883(t, "dialogother")

	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/people-alias/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "PEOPLE_BASE_URL="+baseURL(), "PEOPLE_API_KEY="+devAPIKey(),
		"PEOPLE_PERSON="+p.primary, "PEOPLE_ALIAS="+p.alias, "PEOPLE_SIGNED_IN="+other.primary)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the dialog's browser case failed: %v", err)
	}
	waitFor(t, "the shared asset opening for the person after the dialog's add", func() (bool, string) {
		ok, _ := opens2883(t, p.own, assetID)
		return ok, assetID
	})
}
