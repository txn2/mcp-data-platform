//go:build integration

package acceptance

// Acceptance for #2902: roles assigned to a person in Admin > Users, so an
// automation granted to a role their identity provider does not send can
// reach them.
//
// Each criterion signs a Keycloak person in (org2882's personas, #2269's
// people) and changes their roles through the admin API while they stay
// signed in.
//
// Wire forms: a role add is a JSON object with role, a string, sent as
// written and with surrounding spaces; the check takes role as a query
// parameter; a remove names the role in the path. personas is a JSON object
// with personas, an array of strings; the personas setting is an object with
// combine; a script grant is an object with principal_kind and principal
// strings; a run is an object whose params is an object. manage_script takes
// command, name, source and description strings. The browser criterion types
// the role into the portal's dialog.

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// source2902 is an automation that does nothing but succeed.
const source2902 = `
def main():
    """Hands back that it ran."""
    platform.result({"ran": True})
`

// holder2902 gives role to a person of its own: access is given to a role that
// somebody has, and a name nobody has is refused.
func holder2902(t *testing.T, admin *client, role string) {
	t.Helper()
	email := fmt.Sprintf("acc-2902-holder-%d@example.org", time.Now().UnixNano())
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people",
		jsonBody(t, map[string]any{"email": email, "first_name": "Hanna", "last_name": "Holder"})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding %s: %d %v", email, status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people/"+url.PathEscape(email)+"/roles",
		jsonBody(t, map[string]any{"role": role})); status != http.StatusOK {
		t.Fatalf("giving %s to %s: %d %v", role, email, status, out)
	}
}

// script2902 saves an automation owned by admin, grants it to role, and
// returns its name and id.
func script2902(t *testing.T, admin *client, role string) (name, id string) {
	t.Helper()
	holder2902(t, admin, role)
	name = fmt.Sprintf("acc-2902-%d", time.Now().UnixNano())
	admin.saveScript(map[string]any{
		"command": "create", "name": name, "source": source2902,
		"description": "Acceptance #2902: an automation granted to a role.",
	}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	got := admin.call("manage_script", map[string]any{"command": "get", "name": name})
	id, _ = got["id"].(string)
	if id == "" {
		t.Fatalf("the automation has no id: %v", got)
	}
	if status, out := admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/grants",
		jsonBody(t, map[string]any{"principal_kind": "role", "principal": role})); status != http.StatusCreated {
		t.Fatalf("granting the automation to %s: %d %v", role, status, out)
	}
	return name, id
}

// runs2902 waits until c's run of the automation answers want: 200 once the
// role reaches it, 404 while it does not.
func runs2902(t *testing.T, c *client, id string, want int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("a run of the automation answering %d", want), func() (bool, string) {
		status, out := c.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/runs?wait=60",
			jsonBody(t, map[string]any{"params": map[string]any{}}))
		if want == http.StatusOK {
			return status == want && out["status"] == "succeeded", fmt.Sprintf("%d %v", status, out["status"])
		}
		return status == want, fmt.Sprint(status)
	})
}

// meRoles2902 is the roles /portal/me says c presents.
func meRoles2902(t *testing.T, c *client) []string {
	t.Helper()
	_, me := c.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	raw, _ := me["roles"].([]any)
	out := []string{}
	for _, r := range raw {
		out = append(out, fmt.Sprint(r))
	}
	return out
}

func assignedRoles2902(detail map[string]any) []string {
	out := []string{}
	rows, _ := detail["assigned_roles"].([]any)
	for _, r := range rows {
		if m, _ := r.(map[string]any); m != nil {
			out = append(out, fmt.Sprint(m["role"]))
		}
	}
	return out
}

// A person whose persona is assigned in the platform is given a role in
// Admin > Users: the check names the automation granted to it and says
// personas are assigned to them; on their next request, with no new sign-in, they
// present the role beside their persona and run the automation, and their
// persona is unchanged. Removing the role takes the automation away. Both
// changes are audited.
func TestIssue2902_ARoleAssignedToAManagedPersonReachesWhatItIsGranted(t *testing.T) {
	o := newOrg2882(t)
	role := "acc2902-reports-" + o.stamp
	name, id := script2902(t, o.admin, role)
	p := o.kcPerson2269("managed", true, o.salesRole)
	s := signIn2290(t, p.email)
	o.assign2269(p, o.csr)
	awaitPersona2269(t, s, o.both())
	c := connectAs(t, s.idToken)
	runs2902(t, c, id, http.StatusNotFound)

	status, check := o.admin.rest(http.MethodGet, p.path("/roles/check?role="+url.QueryEscape(role)), http.NoBody)
	automations, _ := check["automations"].([]any)
	if status != http.StatusOK || check["personas_assigned"] != true || len(automations) != 1 || automations[0] != name {
		t.Errorf("the check answered %d %v; want personas_assigned and the automation %s", status, check, name)
	}
	if personas, _ := check["personas"].([]any); len(personas) != 0 {
		t.Errorf("the check names personas %v for a role no persona lists", personas)
	}
	if folders, _ := check["persona_folders"].([]any); len(folders) != 0 {
		t.Errorf("the check names persona folders %v for a role no persona lists", folders)
	}

	start := time.Now().Add(-time.Second)
	status, detail := o.admin.rest(http.MethodPost, p.path("/roles"), jsonBody(t, map[string]any{"role": " " + role + " "}))
	if status != http.StatusOK || !slices.Equal(assignedRoles2902(detail), []string{role}) {
		t.Fatalf("assigning %s answered %d %v", role, status, detail)
	}
	if got := personaRefNames2882(detail["personas"]); !slices.Equal(got, []string{o.sales, o.csr}) {
		t.Errorf("after the role the person holds %v; want their role's %s and the assigned %s", got, o.sales, o.csr)
	}
	waitFor(t, p.email+" presenting "+role+" with no new sign-in", func() (bool, string) {
		roles := meRoles2902(t, c)
		return slices.Contains(roles, role), fmt.Sprint(roles)
	})
	if got := persona2269(t, s); got != o.both() {
		t.Errorf("after the role the portal resolves %s; want %s", got, o.both())
	}
	runs2902(t, c, id, http.StatusOK)
	awaitAudit2269(t, start, "people.add_role", p.email, role)

	status, detail = o.admin.rest(http.MethodDelete, p.path("/roles/"+url.PathEscape(role)), http.NoBody)
	if status != http.StatusOK || len(assignedRoles2902(detail)) != 0 {
		t.Fatalf("removing %s answered %d %v", role, status, detail)
	}
	runs2902(t, c, id, http.StatusNotFound)
	awaitAudit2269(t, start, "people.remove_role", p.email, role)
}

// A person whose personas come from identity provider roles is given a role
// a persona lists: the check names that persona, and on their next request
// they hold it beside the one their identity provider's roles give, reaching
// both personas' connections. Removing it gives the first back alone.
func TestIssue2902_ARoleAssignedToAnIdentityProviderPersonGivesItsPersona(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	p := o.kcPerson2269("idp", true, o.csrRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.csr)
	c := connectAs(t, s.idToken)

	status, check := o.admin.rest(http.MethodGet, p.path("/roles/check?role="+url.QueryEscape(o.salesRole)), http.NoBody)
	if got := personaRefNames2882(check["personas"]); status != http.StatusOK || check["personas_assigned"] != false || !slices.Equal(got, []string{o.sales}) {
		t.Errorf("the check answered %d %v; want the persona %s", status, check, o.sales)
	}
	if got := personaRefNames2882(check["persona_folders"]); !slices.Equal(got, []string{o.sales}) {
		t.Errorf("the check names persona folders %v; want %s, the persona listing the role", got, o.sales)
	}

	if status, out := o.admin.rest(http.MethodPost, p.path("/roles"), jsonBody(t, map[string]any{"role": o.salesRole})); status != http.StatusOK {
		t.Fatalf("assigning %s answered %d %v", o.salesRole, status, out)
	}
	awaitPersona2269(t, s, o.both())
	o.reaches2269(c, true, true)

	if status, out := o.admin.rest(http.MethodDelete, p.path("/roles/"+url.PathEscape(o.salesRole)), http.NoBody); status != http.StatusOK {
		t.Fatalf("removing %s answered %d %v", o.salesRole, status, out)
	}
	awaitPersona2269(t, s, o.csr)
	o.reaches2269(c, false, true)
}

// A role carrying the prefix the platform marks assigned personas with is
// refused, by the check and the add alike, and so is one no identity provider
// would send; neither is stored.
func TestIssue2902_TheReservedPrefixIsNeverARole(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("reserved", true, o.csrRole)
	signIn2290(t, p.email)

	reserved := "platform-persona:" + o.sales
	status, check := o.admin.rest(http.MethodGet, p.path("/roles/check?role="+url.QueryEscape(reserved)), http.NoBody)
	refused, _ := check["refused"].(map[string]any)
	if status != http.StatusOK || refused["code"] != "reserved_role" {
		t.Errorf("the check of %s answered %d %v; want refused reserved_role", reserved, status, check)
	}
	for role, code := range map[string]string{reserved: "reserved_role", "two words": "role_shape"} {
		status, out := o.admin.rest(http.MethodPost, p.path("/roles"), jsonBody(t, map[string]any{"role": role}))
		if status != http.StatusBadRequest || out["code"] != code {
			t.Errorf("assigning %q answered %d %v; want 400 %s", role, status, out, code)
		}
	}
	_, detail := o.admin.rest(http.MethodGet, p.path(""), http.NoBody)
	if got := assignedRoles2902(detail); len(got) != 0 {
		t.Errorf("refused roles were stored: %v", got)
	}
}

// TestIssue2902_TheRolesCardAddsARole: in Admin > Users, the Add role dialog
// refuses the reserved prefix before Add, names the automation shared with
// the role and says the person's personas are assigned, and the added role is
// listed on the Roles card and presented by the person (ui/e2e/people-roles,
// the browser's own typing and clicks).
func TestIssue2902_TheRolesCardAddsARole(t *testing.T) {
	p := newPerson2883(t, "roles")
	role := "acc2902-card-" + p.stamp
	name, _ := script2902(t, p.admin, role)

	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/people-roles/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "PEOPLE_BASE_URL="+baseURL(), "PEOPLE_API_KEY="+devAPIKey(),
		"PEOPLE_PERSON="+p.primary, "PEOPLE_ROLE="+role, "PEOPLE_AUTOMATION="+name)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the dialog's browser case failed: %v", err)
	}
	_, detail := p.admin.rest(http.MethodGet, p.path(""), http.NoBody)
	if got := assignedRoles2902(detail); !slices.Equal(got, []string{role}) {
		t.Errorf("after the dialog the person's assigned roles are %v; want %s", got, role)
	}
	waitFor(t, p.primary+" presenting "+role, func() (bool, string) {
		_, me := p.own.do(t, http.MethodGet, "/api/v1/portal/me", nil)
		roles, _ := me["roles"].([]any)
		return slices.Contains(roles, any(role)), fmt.Sprint(roles)
	})
}
