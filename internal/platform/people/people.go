// Package people is who a signed-in caller is (#2269, #2883): the addresses
// that sign in as one person, the personas an administrator assigned them, and
// whether they have been set to No access.
//
// Every sign-in passes through Resolver, at the one place each authentication
// path produces an identity: the token chain (wrapped inside the user
// directory's observer), the browser session's resolve hook, and the browser
// login callback. It runs in two steps around the directory's observer:
//
//  1. Canonical: an address stated as not verified is replaced by one that is
//     the person's alone (address.go), and a verified alias address becomes
//     the person's own address and subject, with what actually signed in kept
//     for the audit row. The directory then records the person, never the
//     alias.
//  2. Assign: a managed person's roles become the reserved roles naming their
//     assigned personas (persona.AssignedRole); a person set to No access, or a
//     managed person or alias reached by an unverified address, presents no
//     roles at all, which every surface treats as no access.
//
// The three tables are small and read on every request, so each replica holds
// them in memory: loaded at start, reloaded when PostgreSQL notifies that one
// changed (a trigger on each table), and on a poll as a backstop. Until the
// first load succeeds every caller resolves with no roles: a deployment that
// cannot read who is managed or refused does not guess.
package people

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// claimEmailVerified is the OIDC claim an identity provider states an address
// verified in; the browser session carries the same name.
const claimEmailVerified = "email_verified"

const claimEmail = "email"

// Snapshot is the state the resolver reads, keyed by the users directory's
// record address, normalized.
type Snapshot struct {
	// Aliases maps an alias address to the record address it signs in as.
	Aliases map[string]string
	// Subjects maps a record address that has aliases to the subject the
	// person's own sign-ins present, when the platform has seen one.
	Subjects map[string]string
	// Primary maps a record address to the address an administrator made
	// primary, when it is not the record address itself.
	Primary map[string]string
	// Assigned maps a record address to the personas assigned to it, added
	// to what its identity provider roles grant.
	Assigned map[string][]string
	// Roles maps a record address to the roles assigned to it in the
	// platform (#2902), presented beside its identity provider roles.
	Roles map[string][]string
	// NoAccess holds the record addresses set to No access.
	NoAccess map[string]bool
	// People holds every address a person has: of the directory, the ones made
	// primary and the aliases.
	People map[string]bool
	// Doubted holds the user ids whose identity provider last stated their
	// address as not verified. Some state it in one kind of token only, so it
	// holds for a sign-in that says nothing.
	Doubted map[string]bool
	// NoAccessSubjects holds the user ids set to No access while their address
	// was not verified. It stays when the address is verified later, and says
	// nothing of whoever else has the address.
	NoAccessSubjects map[string]bool
	// NoRuns holds the record addresses that somebody who has No access stated
	// and that nobody else is known by: what is owned under one is theirs, and
	// does not run for them. Whoever signs in with it is not refused for it.
	NoRuns map[string]bool
	// Combine is personas.combine as Admin > Settings > Personas saved it;
	// empty when it was never saved, and the config file's value applies.
	Combine string
}

// Loader reads the snapshot. The Postgres store implements it.
type Loader interface {
	Load(ctx context.Context) (Snapshot, error)
}

// Resolver resolves a signed-in identity to the person it is.
type Resolver struct {
	loader Loader
	// onLoad is told of every snapshot loaded.
	onLoad func(Snapshot)

	mu     sync.RWMutex
	snap   Snapshot
	loaded bool
	// trusts is auth.oidc.trust_email, set before serving.
	trusts bool
}

// NewResolver returns a resolver over loader. Call Reload before serving.
func NewResolver(loader Loader) *Resolver {
	return &Resolver{loader: loader}
}

// Reload reads the snapshot again. A failed read keeps the last good one.
func (r *Resolver) Reload(ctx context.Context) error {
	if r == nil {
		return nil
	}
	snap, err := r.loader.Load(ctx)
	if err != nil {
		return err
	}
	r.Set(snap)
	return nil
}

// OnLoad installs a hook told of every snapshot loaded, and of the one held
// now if there is one. It is how the persona registry follows the saved
// personas.combine.
func (r *Resolver) OnLoad(fn func(Snapshot)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.onLoad = fn
	snap, loaded := r.snap, r.loaded
	r.mu.Unlock()
	if loaded && fn != nil {
		fn(snap)
	}
}

// Set installs a snapshot directly, for a caller that already holds one.
func (r *Resolver) Set(snap Snapshot) {
	r.mu.Lock()
	r.snap = snap
	r.loaded = true
	fn := r.onLoad
	r.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
}

// Canonical is step one: an address stated as not verified stands for nobody
// (settled), and a verified alias becomes the person's own address and subject. Roles carrying the reserved prefix are removed, whoever presented
// them. An alias presented by an unverified address resolves with no roles: it
// is not the person, and it must never become a person of its own.
//
// record reports whether the user directory may record the result: not an
// alias refused, and not before the first load, when the resolver cannot tell
// an alias from a person.
func (r *Resolver) Canonical(info *middleware.UserInfo) (out *middleware.UserInfo, record bool) {
	info = r.trusting(info)
	own := settled(r.remembered(info))
	if r == nil || info == nil {
		return own, true
	}
	c := *own
	c.Roles = withoutAssigned(info.Roles)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.loaded {
		return &c, false
	}
	c.EndpointEmail = r.endpointEmailLocked(info)
	person, isAlias := r.snap.Aliases[normalize(info.Email)]
	if !isAlias {
		return &c, true
	}
	if !Verified(info) {
		c.Roles = nil
		return &c, false
	}
	c.SignedInEmail = info.Email
	c.SignedInSubject = info.UserID
	c.Email = person
	if sub := r.snap.Subjects[person]; sub != "" {
		c.UserID = sub
	}
	return &c, true
}

// endpointEmailLocked is the contact of a key that is not a person's, for an
// endpoint to know its caller by, or "" when the address is a person's or one
// the platform makes: the key is told apart from both, by its own address.
func (r *Resolver) endpointEmailLocked(info *middleware.UserInfo) string {
	if info.KeyContact == "" || !serviceKey(info) || ours(info.KeyContact) || r.snap.People[normalize(info.KeyContact)] {
		return ""
	}
	return info.KeyContact
}

// TrustAddresses makes every address the identity provider states count as
// verified, whatever the sign-in says of it. Call it before serving.
func (r *Resolver) TrustAddresses() { r.trusts = true }

// trusting is info with its address stated as verified, when the provider's
// addresses are trusted. A sign-in can be older than what the provider says
// now: a connected app renews the one it was given when it was connected. An
// address of a domain the platform makes addresses in is never the provider's
// to state.
func (r *Resolver) trusting(info *middleware.UserInfo) *middleware.UserInfo {
	if r == nil || !r.trusts || info == nil || info.Email == "" || !fromProvider(info) || ours(info.Email) {
		return info
	}
	c := *info
	c.Claims = maps.Clone(info.Claims)
	if c.Claims == nil {
		c.Claims = map[string]any{}
	}
	c.Claims[claimEmailVerified] = true
	return &c
}

// remembered is info with what the identity provider last stated of the address
// of this user id, when this sign-in does not say whether it is verified.
func (r *Resolver) remembered(info *middleware.UserInfo) *middleware.UserInfo {
	if r == nil || info == nil || !fromProvider(info) || !silent(info) {
		return info
	}
	r.mu.RLock()
	doubted := r.snap.Doubted[info.UserID]
	r.mu.RUnlock()
	if !doubted {
		return info
	}
	c := *info
	c.Claims = maps.Clone(info.Claims)
	if c.Claims == nil {
		c.Claims = map[string]any{}
	}
	c.Claims[claimEmailVerified] = false
	return &c
}

// refusedUnverified reports a sign-in that is refused by No access and whose
// address is not verified. Recording it would make a second person of them, one
// without No access.
func (r *Resolver) refusedUnverified(info *middleware.UserInfo) bool {
	return info != nil && info.UnverifiedEmail != "" && r.Assign(info).NoAccess
}

// Assign is step two: a person set to No access presents no roles; every
// other person presents the roles they signed in with, and when their address
// is verified the reserved roles of the personas assigned to them and the
// roles assigned to them beside those. An assignment only ever adds (#3561).
// A key whose own roles an administrator set keeps exactly those.
func (r *Resolver) Assign(info *middleware.UserInfo) *middleware.UserInfo {
	if r == nil || info == nil {
		return info
	}
	out := *info
	r.mu.RLock()
	defer r.mu.RUnlock()
	out.Roles = r.rolesLocked(info)
	out.NoAccess = r.loaded && !unmanaged(info) && r.deniedLocked(info)
	return &out
}

// deniedLocked reports whether the person is set to No access, r.mu held. One
// who signs in with an address that is stated as not verified is refused for
// that address too: stating less about it opens nothing.
func (r *Resolver) deniedLocked(info *middleware.UserInfo) bool {
	if r.snap.NoAccess[normalize(info.Email)] || r.snap.NoAccessSubjects[info.UserID] || r.snap.NoAccessSubjects[info.SignedInSubject] {
		return true
	}
	stated := normalize(info.UnverifiedEmail)
	if record, ok := r.snap.Aliases[stated]; ok {
		stated = record
	}
	return r.snap.NoAccess[stated]
}

// rolesLocked is the roles Assign gives info; r.mu is held. An identity no
// person's settings apply to keeps its own roles; before the first load no
// person has any. No roles is an empty list, never nil, so every reader
// reads it as reaching no persona rather than as no filter at all (#2888).
func (r *Resolver) rolesLocked(info *middleware.UserInfo) []string {
	own := withoutAssigned(info.Roles)
	if unmanaged(info) {
		return own
	}
	if !r.loaded {
		return []string{}
	}
	address := normalize(info.Email)
	switch {
	case r.deniedLocked(info):
		return []string{}
	case info.RolesFromKey:
		return own
	}
	return presented(own, Verified(info), r.snap.Assigned[address], r.snap.Roles[address])
}

// presented is the one rule for the roles a person presents (#3561): what
// they signed in with, and for a verified address the personas and the roles
// assigned to them in the platform, added. An address the identity provider
// has not verified picks up nothing assigned (#2902) and loses nothing.
func presented(own []string, isVerified bool, assigned, roles []string) []string {
	out := append([]string{}, withoutAssigned(own)...)
	if !isVerified {
		return out
	}
	for _, name := range assigned {
		out = append(out, persona.AssignedRole(name))
	}
	return withRoles(out, roles)
}

// withRoles is base and then each assigned role it does not hold, never one
// carrying the reserved persona prefix (#2902).
func withRoles(base, assigned []string) []string {
	out := slices.Clone(base)
	for _, role := range withoutAssigned(assigned) {
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out
}

// unmanaged reports an identity no person's settings apply to: a service
// key, an anonymous caller or the noop authenticator's.
func unmanaged(info *middleware.UserInfo) bool {
	return serviceKey(info) || info.AuthType == middleware.AuthTypeAnonymous || info.AuthType == middleware.AuthTypeNoop
}

// Resolve is both steps, for a path with no directory observer between them.
func (r *Resolver) Resolve(info *middleware.UserInfo) *middleware.UserInfo {
	c, _ := r.Canonical(info)
	return r.Assign(c)
}

// NoAccess reports whether the record address is set to No access. Before the
// first load every address is.
func (r *Resolver) NoAccess(email string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return !r.loaded || r.snap.NoAccess[normalize(email)]
}

// RunRefusal is why work acting for address, an automation's run, may not
// run: the person it belongs to is set to No access, or who is has not been
// read yet. Empty when it may.
func (r *Resolver) RunRefusal(address string) string {
	if r == nil {
		return ""
	}
	record := r.RecordOf(address)
	r.mu.RLock()
	defer r.mu.RUnlock()
	switch {
	case !r.loaded:
		return "who is set to No access could not be read yet; the next run will be checked again"
	case r.snap.NoAccess[record], r.snap.NoRuns[record]:
		return record + " is set to No access"
	}
	return ""
}

// Assigned returns the personas assigned to the record address, sorted.
func (r *Resolver) Assigned(email string) []string {
	if r == nil {
		return []string{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := slices.Clone(r.snap.Assigned[normalize(email)])
	slices.Sort(out)
	if out == nil {
		return []string{}
	}
	return out
}

// Roles returns the roles assigned to the record address in the platform
// (#2902), [] for none.
func (r *Resolver) Roles(email string) []string {
	if r == nil {
		return []string{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string{}, r.snap.Roles[normalize(email)]...)
}

// WithoutAssigned is the part of the roles a person presents that the
// platform did not assign to them.
func (r *Resolver) WithoutAssigned(email string, roles []string) []string {
	assigned := r.Roles(r.RecordOf(email))
	return slices.DeleteFunc(slices.Clone(roles), func(role string) bool {
		return persona.IsAssignedRole(role) || slices.Contains(assigned, role)
	})
}

// RecordOf returns the record address an address signs in as: itself, or the
// person an alias belongs to.
func (r *Resolver) RecordOf(email string) string {
	address := normalize(email)
	if r == nil {
		return address
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if record, ok := r.snap.Aliases[address]; ok {
		return record
	}
	return address
}

// PrimaryOf returns the address the platform shows and emails for a record
// address.
func (r *Resolver) PrimaryOf(email string) string {
	address := normalize(email)
	if r == nil {
		return address
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p := r.snap.Primary[address]; p != "" {
		return p
	}
	return address
}

// AliasesOf returns every address other than the primary that signs in as
// the record address, sorted: its aliases, and the record address itself once
// another address was made primary.
func (r *Resolver) AliasesOf(email string) []string {
	address := normalize(email)
	out := []string{}
	if r == nil {
		return out
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	primary := address
	if p := r.snap.Primary[address]; p != "" {
		primary = p
		out = append(out, address)
	}
	for alias, record := range r.snap.Aliases {
		if record == address && alias != primary {
			out = append(out, alias)
		}
	}
	slices.Sort(out)
	return out
}

// Snapshot returns a copy of the state the resolver holds, for a caller that
// may change it: every map is there, before the first load too.
func (r *Resolver) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return Snapshot{
		Aliases: copied(r.snap.Aliases), Subjects: copied(r.snap.Subjects),
		Primary: copied(r.snap.Primary), Assigned: copied(r.snap.Assigned),
		Roles: copied(r.snap.Roles), NoAccess: copied(r.snap.NoAccess), Combine: r.snap.Combine,
		Doubted: copied(r.snap.Doubted), NoAccessSubjects: copied(r.snap.NoAccessSubjects),
		NoRuns: copied(r.snap.NoRuns), People: copied(r.snap.People),
	}
}

func copied[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	maps.Copy(out, m)
	return out
}

// Authenticator wraps a token chain: step one, then observe (the user
// directory records the person, with the roles their identity provider gave
// them), then step two.
func (r *Resolver) Authenticator(inner middleware.Authenticator, observe auth.UserObserver) middleware.Authenticator {
	return &resolving{inner: inner, observe: observe, r: r}
}

type resolving struct {
	inner   middleware.Authenticator
	observe auth.UserObserver
	r       *Resolver
}

// Authenticate authenticates through the inner authenticator, then makes an
// alias its person and gives an assigned person their personas.
func (a *resolving) Authenticate(ctx context.Context) (*middleware.UserInfo, error) {
	info, err := a.inner.Authenticate(ctx)
	if err != nil || info == nil {
		return info, err
	}
	info, record := a.r.Canonical(info)
	if record && a.observe != nil && !a.r.refusedUnverified(info) {
		a.observe(info)
	}
	return a.r.Assign(info), nil
}

// ObserveLogin wraps the browser login callback: a verified alias is recorded
// as the person it belongs to, and an alias refused is not recorded at all.
// verified is what the identity provider said of the address, nil for nothing.
func (r *Resolver) ObserveLogin(observe func(info *middleware.UserInfo, first, last string)) func(email, first, last, subject string, roles []string, verified *bool) {
	return func(email, first, last, subject string, roles []string, verified *bool) {
		info := &middleware.UserInfo{
			UserID: subject, Email: email, Roles: roles, AuthType: middleware.AuthTypeOIDC, Claims: map[string]any{},
		}
		if verified != nil {
			info.Claims[claimEmailVerified] = *verified
		}
		info, record := r.Canonical(info)
		if record && observe != nil && !r.refusedUnverified(info) {
			observe(info, first, last)
		}
	}
}

// Verified reports whether the identity's address can be matched: a key bound
// to a person carries the address the directory holds, unless a sign-in that
// was not verified issued it, and every other path must carry email_verified
// exactly true. An identity provider that omits the claim gets neither aliases
// nor assigned personas.
func Verified(info *middleware.UserInfo) bool {
	if info.AuthType == middleware.AuthTypeAPIKey {
		return !serviceKey(info) && !info.UnverifiedAddress
	}
	switch v := info.Claims[claimEmailVerified].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	default:
		return false
	}
}

// serviceKey reports whether the identity is a key bound to no person.
func serviceKey(info *middleware.UserInfo) bool {
	return info.AuthType == middleware.AuthTypeAPIKey && strings.HasPrefix(info.UserID, auth.APIKeySubjectPrefix)
}

func withoutAssigned(roles []string) []string {
	if !slices.ContainsFunc(roles, persona.IsAssignedRole) {
		return roles
	}
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		if persona.IsAssignedRole(role) {
			slog.Warn("removed a role carrying the platform's reserved persona prefix from a sign-in")
			continue
		}
		out = append(out, role)
	}
	return out
}

func normalize(email string) string {
	if n, err := user.NormalizeEmail(email); err == nil {
		return n
	}
	return strings.ToLower(strings.TrimSpace(email))
}
