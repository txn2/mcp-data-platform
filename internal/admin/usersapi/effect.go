package usersapi

// Checked says what addresses are.
type Checked struct {
	// New can be added, Wrong are not whole addresses.
	New     []string `json:"new"`
	Wrong   []string `json:"wrong"`
	Already []Known  `json:"already"`
}

// Lists are what is gained and lost by a change.
type Lists struct {
	Gains []string `json:"gains"`
	Loses []string `json:"loses"`
}

// Effect is what a change does for one user when it counts: as if No access
// was cleared and their address confirmed.
type Effect struct {
	// Before and After are the personas they have, the first deciding.
	Before []Held `json:"before"`
	After  []Held `json:"after"`
	// Tools, Connections and Portal are what they can use more and less.
	Tools       Lists `json:"tools"`
	Connections Lists `json:"connections"`
	Portal      Lists `json:"portal"`
	// Roles says what each role that is added or removed gives.
	Roles []RoleEffect `json:"roles"`
}

// RoleEffect is what a role gives, of itself.
type RoleEffect struct {
	Role string `json:"role" example:"finance"`
	// Gives are its personas; First is the one that comes first for this user
	// and so is theirs in their place.
	Gives []Ref `json:"gives"`
	First *Ref  `json:"first,omitempty"`
	// Automations are shared with it, by name, at most 50.
	Automations []string `json:"automations"`
}

// Check is what a change would do.
type Check struct {
	// Refused says why it cannot be made, empty when it can.
	Refused string `json:"refused,omitempty"`
	// Changes counts the users it changes something for.
	Changes int `json:"changes" example:"3"`
	// Of the users: External have only their external persona, whatever is
	// added. NoAccess is set for some, so the change counts when it is
	// cleared. NotConfirmed have an address their sign-in does not confirm, so
	// that nothing added here counts. NotSignedIn have not signed in yet.
	External     int `json:"external"`
	NoAccess     int `json:"no_access"`
	NotConfirmed int `json:"not_confirmed"`
	NotSignedIn  int `json:"not_signed_in"`
	// MakesAdministrators counts those who could administer afterwards and
	// cannot now.
	MakesAdministrators int `json:"makes_administrators"`
	// Effect is there for one user.
	Effect *Effect `json:"effect,omitempty"`
}
