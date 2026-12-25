package persona

import (
	"cmp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/personaname"
)

// A person can hold more than one persona (#2882). The registry then resolves
// them to one Persona built from the ones they hold, so every surface that
// resolves a persona from roles keeps one call. Each persona inside it is
// evaluated on its own: a call is allowed when one of them allows the tool,
// the connection and the route together, and a deny never reaches across to
// another persona.

// Combine modes (personas.combine).
const (
	// CombinePriority gives a person the one persona with the highest
	// priority among those their roles grant: the behavior before #2882,
	// and the default.
	CombinePriority = "priority"
	// CombineAll gives a person every persona their roles grant.
	CombineAll = "all"
)

// NameSeparator joins the names of the personas a person holds into the
// name of the persona built from them, primary first. A persona's own name
// cannot contain it (Register refuses one), so the joined name is never
// mistaken for a registered persona, and every caller that holds a persona
// name can read back the personas in it with Names.
const NameSeparator = personaname.Separator

// AssignedRolePrefix marks a role the platform gives a person whose
// personas an administrator assigned (#2269): AssignedRolePrefix plus a
// persona's name. Such a role names its persona outright and is added to what
// the other roles grant, whatever personas.combine says (#3561). The identity resolver removes
// any role carrying the prefix from what a sign-in presents before it adds
// its own, so an identity provider can never claim one.
const AssignedRolePrefix = "platform-persona:"

// AssignedRole is the role the platform presents for a persona an
// administrator assigned.
func AssignedRole(name string) string { return AssignedRolePrefix + name }

// IsAssignedRole reports whether role carries the reserved prefix.
func IsAssignedRole(role string) bool { return strings.HasPrefix(role, AssignedRolePrefix) }

// Names returns the personas a resolved persona name stands for, primary
// first: the name itself for one persona, each part for a combined one, and
// nothing for an empty name. It is how a grant that names one persona asks
// whether a caller holds it.
func Names(name string) []string { return personaname.Names(name) }

// Holds reports whether the resolved persona name includes want: one of
// the personas a caller holds is named want.
func Holds(name, want string) bool { return personaname.Holds(name, want) }

// HoldsAny reports whether the resolved persona name includes any of wants.
func HoldsAny(name string, wants []string) bool { return personaname.HoldsAny(name, wants) }

// Primary is the first persona a resolved persona name stands for: the one
// with the highest priority, shown first and recorded as the audit row's
// persona.
func Primary(name string) string { return personaname.Primary(name) }

// Held returns the personas a persona stands for: its members when it was
// built from several, else the persona itself. A nil persona holds none.
func (p *Persona) Held() []*Persona {
	switch {
	case p == nil:
		return nil
	case len(p.members) > 0:
		return p.members
	default:
		return []*Persona{p}
	}
}

// Combined reports whether the persona was built from more than one.
func (p *Persona) Combined() bool { return p != nil && len(p.members) > 1 }

// combine builds the persona a person holding members gets. members is in
// priority order and holds no external persona: an external persona never
// combines.
func combine(members []*Persona) *Persona {
	names := make([]string, 0, len(members))
	displays := make([]string, 0, len(members))
	var roles []string
	c := &Persona{Priority: members[0].Priority, members: members}
	sharing := false
	for _, m := range members {
		names = append(names, m.Name)
		displays = append(displays, displayOf(m))
		roles = append(roles, m.Roles...)
		c.ServiceAccount = c.ServiceAccount || m.ServiceAccount
		sharing = sharing || m.SharingAllowed()
		c.MessagePeople = c.MessagePeople || m.MessagingAllowed()
	}
	slices.Sort(roles)
	c.Name = strings.Join(names, NameSeparator)
	c.DisplayName = strings.Join(displays, " + ")
	c.Roles = slices.Compact(roles)
	c.AllowSharing = &sharing
	c.Context = combineContext(members)
	return c
}

func displayOf(p *Persona) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Name
}

// combineContext is every member's text in priority order without repeats;
// an override is the first member's that sets one.
func combineContext(members []*Persona) ContextOverrides {
	var out ContextOverrides
	var prefixes, suffixes []string
	for _, m := range members {
		ctx := m.Context
		if ctx.DescriptionPrefix != "" && !slices.Contains(prefixes, ctx.DescriptionPrefix) {
			prefixes = append(prefixes, ctx.DescriptionPrefix)
		}
		if ctx.AgentInstructionsSuffix != "" && !slices.Contains(suffixes, ctx.AgentInstructionsSuffix) {
			suffixes = append(suffixes, ctx.AgentInstructionsSuffix)
		}
		if out.DescriptionOverride == "" {
			out.DescriptionOverride = ctx.DescriptionOverride
		}
		if out.AgentInstructionsOverride == "" {
			out.AgentInstructionsOverride = ctx.AgentInstructionsOverride
		}
	}
	out.DescriptionPrefix = strings.Join(prefixes, "\n\n")
	out.AgentInstructionsSuffix = strings.Join(suffixes, "\n\n")
	return out
}

// combinedPortal is the highest level in each area, and every switch on
// that any member turns on, each member resolved from the tools it grants on
// its own.
func combinedPortal(members []*Persona, granted []string) PortalAccess {
	var out PortalAccess
	for i, m := range members {
		own := NewToolFilter(nil).FilterTools(m, granted)
		got := m.PortalPermissions(own)
		if i == 0 {
			out = got
			continue
		}
		out = maxPortal(out, got)
	}
	return out
}

func maxPortal(a, b PortalAccess) PortalAccess {
	a.Assets = maxLevel(assetLevels, a.Assets, b.Assets)
	a.Resources = maxLevel(resourceLevels, a.Resources, b.Resources)
	a.Knowledge = maxLevel(knowledgeLevels, a.Knowledge, b.Knowledge)
	a.Catalog = maxLevel(catalogLevels, a.Catalog, b.Catalog)
	a.APIs = maxLevel(apiLevels, a.APIs, b.APIs)
	a.ScratchTables = maxLevel(scratchLevels, a.ScratchTables, b.ScratchTables)
	a.ExternalFiles = maxLevel(externalLevels, a.ExternalFiles, b.ExternalFiles)
	for _, sw := range []struct{ dst, src **bool }{
		{&a.Feedback, &b.Feedback},
		{&a.Prompts, &b.Prompts},
		{&a.Automations, &b.Automations},
		{&a.Sites, &b.Sites},
		{&a.Search, &b.Search},
		{&a.Memory, &b.Memory},
		{&a.Download, &b.Download},
		{&a.History, &b.History},
		{&a.VerifyAssets, &b.VerifyAssets},
		{&a.Uploads, &b.Uploads},
	} {
		on := isSet(*sw.dst) || isSet(*sw.src)
		*sw.dst = &on
	}
	return a
}

func isSet(v *bool) bool { return v != nil && *v }

func maxLevel(levels []string, a, b string) string {
	if slices.Index(levels, b) > slices.Index(levels, a) {
		return b
	}
	return a
}

// heldLocked returns the personas roles grant, in priority order: what the
// roles map to by the registry's combine mode, and every persona assigned in
// the platform beside it (#3561). The caller holds r.mu.
func (r *Registry) heldLocked(roles []string, mode string) []*Persona {
	held := r.grantedLocked(roles, mode)
	assigned := r.assignedLocked(roles)
	if len(assigned) == 0 {
		return held
	}
	for _, p := range assigned {
		if !slices.Contains(held, p) {
			held = append(held, p)
		}
	}
	return finishHeld(held, true)
}

// grantedLocked returns the personas roles map to under mode, leaving out
// the ones assigned in the platform.
func (r *Registry) grantedLocked(roles []string, mode string) []*Persona {
	held := r.mappedLocked(roles, mode != CombineAll)
	if len(held) > 0 && mode != CombineAll {
		// Today's rule: the first mapped role names the persona.
		return held
	}
	for _, p := range r.personas {
		if matchesAnyRole(p.Roles, roles) && !slices.Contains(held, p) {
			held = append(held, p)
		}
	}
	return finishHeld(held, mode == CombineAll)
}

// mappedLocked returns the registered personas the role mapping names for
// roles, in role order; with firstOnly, the first alone.
func (r *Registry) mappedLocked(roles []string, firstOnly bool) []*Persona {
	var held []*Persona
	for _, role := range roles {
		name, ok := r.roleMapping[role]
		if !ok {
			continue
		}
		if p, ok := r.personas[name]; ok && !slices.Contains(held, p) {
			held = append(held, p)
			if firstOnly {
				return held
			}
		}
	}
	return held
}

// assignedLocked returns the registered personas the roles name through
// AssignedRolePrefix. An assigned persona that is no longer registered
// grants nothing.
func (r *Registry) assignedLocked(roles []string) []*Persona {
	var out []*Persona
	for _, role := range roles {
		if !IsAssignedRole(role) {
			continue
		}
		if p, ok := r.personas[strings.TrimPrefix(role, AssignedRolePrefix)]; ok && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// SortByPriority puts personas in the order that decides between them: the
// highest priority first, a tie to the name that sorts first.
func SortByPriority(personas []*Persona) {
	slices.SortFunc(personas, func(a, b *Persona) int {
		return cmp.Or(cmp.Compare(b.Priority, a.Priority), strings.Compare(a.Name, b.Name))
	})
}

// finishHeld orders personas by priority (a tie to the name that sorts
// first, #2228) and keeps only the first when they do not combine; when they
// do, a person holding an external persona gets that persona alone.
func finishHeld(held []*Persona, all bool) []*Persona {
	SortByPriority(held)
	if !all {
		if len(held) > 1 {
			return held[:1]
		}
		return held
	}
	for _, p := range held {
		if p.External {
			// An external persona sets limits nothing else may raise: a
			// person holding one gets it alone (#2882).
			return []*Persona{p}
		}
	}
	return held
}

// composeLocked returns the persona a person holding held gets, building and
// caching a combined one. The caller holds r.mu for writing or the cache's
// own lock.
func (r *Registry) composeLocked(held []*Persona) (*Persona, bool) {
	switch len(held) {
	case 0:
		return nil, false
	case 1:
		return held[0], true
	}
	key := joinNames(held)
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	if c, ok := r.combined[key]; ok {
		return c, true
	}
	c := combine(held)
	if r.combined == nil {
		r.combined = map[string]*Persona{}
	}
	r.combined[key] = c
	return c, true
}

func joinNames(held []*Persona) string {
	names := make([]string, len(held))
	for i, p := range held {
		names[i] = p.Name
	}
	return strings.Join(names, NameSeparator)
}

// getCombinedLocked resolves a combined persona's name back to the persona,
// so a caller that recorded the name (the tools/call context, an audit row)
// reads the same persona again. Every part must still be registered.
func (r *Registry) getCombinedLocked(name string) (*Persona, bool) {
	parts := Names(name)
	held := make([]*Persona, 0, len(parts))
	for _, n := range parts {
		p, ok := r.personas[n]
		if !ok || p.External {
			return nil, false
		}
		held = append(held, p)
	}
	return r.composeLocked(held)
}

// SetCombine sets personas.combine. An unknown or empty mode is priority:
// a deployment widens access only by naming all.
func (r *Registry) SetCombine(mode string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if mode != CombineAll {
		mode = CombinePriority
	}
	r.combine = mode
	r.resetCombinedLocked()
}

// Combine returns personas.combine as the registry applies it.
func (r *Registry) Combine() string {
	if r == nil {
		return CombinePriority
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.combine == CombineAll {
		return CombineAll
	}
	return CombinePriority
}

// HeldForRoles returns every persona roles grant under the registry's
// combine mode, primary first. It is what Admin > Users and the preview of
// switching the mode read.
func (r *Registry) HeldForRoles(roles []string) []*Persona {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.heldLocked(roles, r.combine))
}

// HeldForRolesIf returns the personas roles would grant under mode, so the
// settings page can say what switching would change before it is switched.
func (r *Registry) HeldForRolesIf(roles []string, mode string) []*Persona {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.heldLocked(roles, mode))
}

// NamesForRoles returns the name of every persona roles grant, whatever
// personas.combine says: the memberships a persona's library is read by
// (#2882), which every surface that answers for one asks here (#3191).
func (r *Registry) NamesForRoles(roles []string) []string {
	held := r.HeldForRolesIf(roles, CombineAll)
	names := make([]string, 0, len(held))
	for _, p := range held {
		names = append(names, p.Name)
	}
	return names
}

func (r *Registry) resetCombinedLocked() {
	r.cacheMu.Lock()
	r.combined = nil
	r.cacheMu.Unlock()
}
