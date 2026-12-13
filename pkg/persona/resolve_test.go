package persona

import "testing"

// One persona resolution and one admin rule everywhere (#2228).

func resolveRegistry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry()
	for _, p := range []*Persona{
		{Name: "admin", Roles: []string{"admin"}, Priority: 10},
		{Name: "ops", Roles: []string{"ops"}, Priority: 50},
		{Name: "beta", Roles: []string{"analyst"}, Priority: 5},
		{Name: "alpha", Roles: []string{"analyst"}, Priority: 5},
		{Name: "mapped", Roles: []string{"nobody-holds-this"}},
	} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestGetForRoles_ATieGoesToTheFirstNameOnEveryRequest(t *testing.T) {
	r := resolveRegistry(t)
	for range 50 {
		if p, _ := r.GetForRoles([]string{"analyst"}); p.Name != "alpha" {
			t.Fatalf("resolved %q, want alpha every time", p.Name)
		}
	}
}

func TestGetForRoles_AMappedRoleNamesItsPersonaFirst(t *testing.T) {
	r := resolveRegistry(t)
	r.SetRoleMapping(map[string]string{"sso-reader": "mapped", "sso-ghost": "missing"})
	if p, ok := r.GetForRoles([]string{"analyst", "sso-reader"}); !ok || p.Name != "mapped" {
		t.Errorf("resolved %v, want the mapped persona over role matching", p)
	}
	if p, _ := r.GetForRoles([]string{"sso-ghost", "analyst"}); p.Name != "alpha" {
		t.Errorf("a mapping to an unregistered persona resolved %q", p.Name)
	}
	var nilReg *Registry
	nilReg.SetRoleMapping(map[string]string{"a": "b"})
}

func TestAdminRule_IsTheResolvedPersona(t *testing.T) {
	r := resolveRegistry(t)
	isAdmin := r.AdminRule("admin")
	if !isAdmin([]string{"admin"}) {
		t.Error("a user resolving to the admin persona is not an administrator")
	}
	// Matching the admin persona's role is not enough when a higher-priority
	// persona also matches: the user resolves to ops.
	if isAdmin([]string{"admin", "ops"}) {
		t.Error("a user resolving to a higher-priority persona was made an administrator")
	}
	if isAdmin([]string{"analyst"}) || isAdmin(nil) {
		t.Error("a non-admin was made an administrator")
	}
	r.SetRoleMapping(map[string]string{"sso-root": "admin"})
	if !isAdmin([]string{"sso-root"}) {
		t.Error("a role mapped to the admin persona is not an administrator")
	}
	if r.AdminRule("")([]string{"admin"}) {
		t.Error("an empty admin persona made someone an administrator")
	}
	var nilReg *Registry
	if nilReg.AdminRule("admin")([]string{"admin"}) {
		t.Error("a nil registry made someone an administrator")
	}
}

func TestSharingAllowed_DefaultsOnAndReadsTheRegistry(t *testing.T) {
	var nilPersona *Persona
	if !nilPersona.SharingAllowed() || !(&Persona{}).SharingAllowed() {
		t.Error("an unset permission withheld sharing")
	}
	denied := false
	r := NewRegistry()
	if err := r.Register(&Persona{Name: "viewer", Roles: []string{"v"}, AllowSharing: &denied}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(&Persona{Name: "analyst", Roles: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	if r.SharingAllowed("viewer") || !r.SharingAllowed("analyst") || r.SharingAllowed("unknown") {
		t.Error("the registry read the permission wrong")
	}
	var nilReg *Registry
	if nilReg.SharingAllowed("analyst") {
		t.Error("a nil registry allowed sharing")
	}
}

// Earlier versions are off unless the persona turns them on (#2290).
func TestHistoryAllowed_DefaultsOffAndReadsTheRegistry(t *testing.T) {
	on := true
	r := NewRegistry()
	if err := r.Register(&Persona{Name: "editors", Roles: []string{"e"}, Portal: &PortalAccess{History: &on}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(&Persona{Name: "analyst", Roles: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	if !r.HistoryAllowed("editors") || r.HistoryAllowed("analyst") || r.HistoryAllowed("unknown") {
		t.Error("the registry read the setting wrong")
	}
	var nilReg *Registry
	if nilReg.HistoryAllowed("editors") {
		t.Error("a nil registry allowed earlier versions")
	}
}

func TestIsExternalRoles(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(&Persona{Name: "client-a", Roles: []string{"client-a"}, External: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(&Persona{Name: "staff", Roles: []string{"staff"}}); err != nil {
		t.Fatal(err)
	}
	if !r.IsExternalRoles([]string{"client-a"}) || r.IsExternalRoles([]string{"staff"}) || r.IsExternalRoles(nil) {
		t.Error("external read wrong")
	}
	var nilReg *Registry
	if nilReg.IsExternalRoles([]string{"client-a"}) {
		t.Error("a nil registry marked someone external")
	}
}

// Messaging people by name is off unless the persona turns it on, and an
// external persona never may (#3044).
func TestMessagingAllowed_DefaultsOffAndReadsTheRegistry(t *testing.T) {
	var nilPersona *Persona
	if nilPersona.MessagingAllowed() || (&Persona{}).MessagingAllowed() {
		t.Error("an unset permission allowed messaging")
	}
	if (&Persona{MessagePeople: true, External: true}).MessagingAllowed() {
		t.Error("an external persona may message people")
	}
	r := NewRegistry()
	if err := r.Register(&Persona{Name: "analyst", Roles: []string{"a"}, MessagePeople: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(&Persona{Name: "viewer", Roles: []string{"v"}}); err != nil {
		t.Fatal(err)
	}
	if !r.MessagingAllowed("analyst") || r.MessagingAllowed("viewer") || r.MessagingAllowed("unknown") {
		t.Error("the registry read the permission wrong")
	}
	var nilReg *Registry
	if nilReg.MessagingAllowed("analyst") {
		t.Error("a nil registry allowed messaging")
	}
	members := []*Persona{{Name: "viewer"}, {Name: "analyst", MessagePeople: true}}
	if !combine(members).MessagingAllowed() || combine(members[:1]).MessagingAllowed() {
		t.Error("a combined persona allows messaging when one of its members does")
	}
}
