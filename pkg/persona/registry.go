package persona

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Registry manages persona definitions.
//
// A registry has no fallback persona. A caller whose roles match no registered
// persona resolves to nothing, and every surface that consults the registry
// treats that as no access. Access is granted only by a role a persona names.
type Registry struct {
	mu sync.RWMutex

	// storeMu is held by HoldStore. It is taken before mu, never under it.
	storeMu sync.Mutex

	personas map[string]*Persona
	// roleMapping is personas.role_mapping.oidc_to_persona: a role that
	// names its persona outright, consulted before role matching (#2228).
	roleMapping map[string]string
	// combine is personas.combine (#2882): CombinePriority or CombineAll.
	combine string

	// cacheMu guards combined, the personas built for people who hold
	// several, keyed by the joined names. It is reset whenever a persona or
	// the mode changes.
	cacheMu  sync.Mutex
	combined map[string]*Persona
}

// SetRoleMapping installs the role-to-persona mapping GetForRoles consults
// before matching roles (personas.role_mapping.oidc_to_persona), so every
// surface that resolves a persona -- MCP, the portal, the admin API and
// resources -- resolves the same one (#2228).
func (r *Registry) SetRoleMapping(mapping map[string]string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roleMapping = maps.Clone(mapping)
	r.resetCombinedLocked()
}

// NewRegistry creates a new persona registry.
func NewRegistry() *Registry {
	return &Registry{
		personas: make(map[string]*Persona),
	}
}

// Copy is a registry of the same personas, mapping and mode, to ask what a
// change would do before it is made. The personas themselves are shared, so a
// change replaces one with Register and never edits it.
func (r *Registry) Copy() *Registry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return &Registry{personas: maps.Clone(r.personas), roleMapping: maps.Clone(r.roleMapping), combine: r.combine}
}

// HoldStore claims the step from the persona store to the registry and returns
// its release. A write stores a persona and then registers it, and a reload
// reads the store and then makes the registry match; interleaved, the reload
// removes a persona stored after its read, or restores one deleted after it,
// and the replica keeps that answer until the next change.
func (r *Registry) HoldStore() (release func()) {
	r.storeMu.Lock()
	return r.storeMu.Unlock
}

// Register adds a persona to the registry.
func (r *Registry) Register(p *Persona) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ValidateName(p.Name); err != nil {
		return err
	}
	if err := ValidateAPIRoutes(p.APIRoutes); err != nil {
		return fmt.Errorf("persona %q: %w", p.Name, err)
	}
	if err := p.Portal.Validate(); err != nil {
		return fmt.Errorf("persona %q: %w", p.Name, err)
	}

	r.personas[p.Name] = p
	r.resetCombinedLocked()
	return nil
}

// ValidateName refuses a persona name the platform cannot tell apart from
// the name of a persona built from several (#2882): empty, or holding
// NameSeparator.
func ValidateName(name string) error {
	switch {
	case name == "":
		return errors.New("persona name is required")
	case strings.Contains(name, NameSeparator):
		return fmt.Errorf("persona name %q: %q is reserved for a person holding several personas", name, NameSeparator)
	}
	return nil
}

// ValidateAPIRoutes catches misconfigurations in APIRoutes so a typo can't
// silently disable a deny rule (matchPattern returns false on
// filepath.ErrBadPattern, which is the safe default for allow rules but lets a
// malformed deny rule fail open). Also rejects an empty Connection — required
// per the APIRouteRule docstring; without this check matchingRouteRules would
// silently skip the rule and the operator would see no error.
//
// Register calls it, and so does the admin API before it persists a persona:
// that write reaches the database first and the registry second, so a rule
// Register would refuse has to be caught before it is stored (#1479).
func ValidateAPIRoutes(rules []APIRouteRule) error {
	for i, rule := range rules {
		if err := validateAPIRouteRule(i, rule); err != nil {
			return err
		}
	}
	return nil
}

// validateAPIRouteRule validates a single APIRouteRule. Split out of
// validateAPIRoutes so each loop iteration's branches stay under the
// gocognit ceiling.
func validateAPIRouteRule(i int, rule APIRouteRule) error {
	if rule.Connection == "" {
		return fmt.Errorf("api_routes[%d]: Connection is required", i)
	}
	if _, err := filepath.Match(rule.Connection, ""); err != nil {
		return fmt.Errorf("api_routes[%d]: invalid Connection glob %q: %w", i, rule.Connection, err)
	}
	if err := validateGlobList(i, "methods", rule.Methods); err != nil {
		return err
	}
	if err := validateGlobList(i, "paths", rule.Paths); err != nil {
		return err
	}
	switch rule.Action {
	case "", ActionAllow, ActionDeny:
		return nil
	default:
		return fmt.Errorf("api_routes[%d]: invalid action %q (want %q or %q)", i, rule.Action, ActionAllow, ActionDeny)
	}
}

// validateGlobList checks every glob in a slice via filepath.Match
// against an empty string — the cheapest way to surface
// filepath.ErrBadPattern at config-load time.
func validateGlobList(i int, field string, patterns []string) error {
	for j, p := range patterns {
		if _, err := filepath.Match(p, ""); err != nil {
			return fmt.Errorf("api_routes[%d].%s[%d]: invalid glob %q: %w", i, field, j, p, err)
		}
	}
	return nil
}

// Get retrieves a persona by name. A combined name (NameSeparator between
// registered personas' names) returns the persona built from them, so a
// caller that recorded a resolved persona's name reads the same persona back.
func (r *Registry) Get(name string) (*Persona, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if p, ok := r.personas[name]; ok {
		return p, true
	}
	if !strings.Contains(name, NameSeparator) {
		return nil, false
	}
	return r.getCombinedLocked(name)
}

// All returns all registered personas.
func (r *Registry) All() []*Persona {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]*Persona, 0, len(r.personas))
	for _, p := range r.personas {
		result = append(result, p)
	}
	return result
}

// Names returns the names of every registered persona. It is the question a
// caller asks when it holds a name from somewhere else and needs to know
// whether this deployment defines it, without caring about the persona itself.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.personas))
	for name := range r.personas {
		names = append(names, name)
	}
	return names
}

// IsServiceAccount reports whether the persona registered under name is
// marked as a service account. It reads the registry as it is now, so a
// persona an administrator marks at run time is honored from that moment on
// every replica its reload reaches. A nil registry marks nothing.
func (r *Registry) IsServiceAccount(name string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	return ok && p.ServiceAccount
}

// SharingAllowed reports whether the persona registered under name lets its
// people share what they own (#2241), read from the registry as it is now. An
// unknown name is refused: a call that resolved no persona has no grant to
// read the permission from.
func (r *Registry) SharingAllowed(name string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	return ok && p.SharingAllowed()
}

// MessagingAllowed reports whether the persona registered under name lets its
// people message others by name (#3044), read from the registry as it is now.
// An unknown name is refused, as SharingAllowed refuses one.
func (r *Registry) MessagingAllowed(name string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	return ok && p.MessagingAllowed()
}

// ToolAllowed reports whether the persona registered under name holds tool, by
// the same rules a tools/call is authorized under. A tool that changes what
// another tool governs asks it: manage_asset may edit a site only for a persona
// that holds manage_site (#2588).
func (r *Registry) ToolAllowed(name, tool string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	return ok && (&ToolFilter{}).IsAllowed(p, tool)
}

// HistoryAllowed reports whether the persona registered under name lets its
// people read an asset's earlier versions (#2290), read from the registry as
// it is now. An unknown name is refused, as SharingAllowed refuses one.
func (r *Registry) HistoryAllowed(name string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	return ok && On(p.PortalPermissions(nil).History)
}

// VerifyAllowed reports whether the persona's people may mark an asset
// Verified (#2503): its portal block sets verify_assets. Unset is off, and an
// external persona never may.
func (r *Registry) VerifyAllowed(name string) bool {
	if r == nil {
		return false
	}
	p, ok := r.Get(name)
	if !ok {
		return false
	}
	v := p.PortalPermissions(nil).VerifyAssets
	return v != nil && *v
}

// IsExternalRoles reports whether roles resolve to a persona marked external
// (#2290).
func (r *Registry) IsExternalRoles(roles []string) bool {
	if r == nil {
		return false
	}
	p, ok := r.GetForRoles(roles)
	return ok && p.External
}

// ServiceAccountNames returns the names of every persona marked as a service
// account, sorted. A nil registry returns an empty slice.
func (r *Registry) ServiceAccountNames() []string {
	if r == nil {
		return []string{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.personas))
	for name, p := range r.personas {
		if p.ServiceAccount {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// GetForRoles returns the highest-priority persona whose roles intersect the
// given roles, or (nil, false) when none does.
//
// There is deliberately no fallback. A caller whose roles match no persona is
// unmapped, and an unmapped caller has no access: the MCP authorizer resolves
// them to the deny-all DefaultPersona and the portal refuses the request
// outright. Reintroducing a configured fallback here would silently grant that
// persona's tools to every identity the IdP will issue a token for, whether or
// not an operator ever granted them a role.
func (r *Registry) GetForRoles(roles []string) (*Persona, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// A mapped role names its persona outright, in the order the roles are
	// held, as the MCP path's mapper always has. Without personas.combine:
	// all the first mapped persona, else the highest priority match (a tie
	// to the name that sorts first, #2228), is the person's one persona; with
	// it, every persona they hold combines (#2882).
	return r.composeLocked(r.heldLocked(roles, r.combine))
}

// AdminRule is the one rule for who administers the platform (#2228): the
// persona a user's roles resolve to is the admin persona. Every surface asks
// it -- the admin API, the portal, resources, the MCP tools -- so a user is an
// administrator on all of them or on none. An empty admin persona makes no one
// an administrator; a nil registry likewise.
func (r *Registry) AdminRule(adminPersona string) func(roles []string) bool {
	return func(roles []string) bool {
		if r == nil || adminPersona == "" {
			return false
		}
		p, ok := r.GetForRoles(roles)
		if !ok {
			return false
		}
		// An external persona administers nothing, whatever it is named
		// (#2092); a person holding several personas administers when one
		// of them is the admin persona (#2882).
		for _, held := range p.Held() {
			if held.Name == adminPersona && !held.External {
				return true
			}
		}
		return false
	}
}

// IsAdminName reports whether the persona named name is the administrator
// persona: named adminPersona, registered, and not external (#2257). It is
// AdminRule for a caller that holds a resolved persona's name rather than
// roles, so no surface treats an external persona that carries the
// administrator's name as one.
func (r *Registry) IsAdminName(name, adminPersona string) bool {
	if r == nil || adminPersona == "" || !Holds(name, adminPersona) {
		return false
	}
	p, ok := r.Get(adminPersona)
	return ok && !p.External
}

// Unregister removes a persona by name. Returns error if not found.
func (r *Registry) Unregister(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.personas[name]; !ok {
		return fmt.Errorf("persona %q not found", name)
	}
	delete(r.personas, name)
	r.resetCombinedLocked()
	return nil
}

// matchesAnyRole checks if any persona role matches any user role.
func matchesAnyRole(personaRoles, userRoles []string) bool {
	for _, pr := range personaRoles {
		if slices.Contains(userRoles, pr) {
			return true
		}
	}
	return false
}

// LoadFromConfig loads personas from a configuration map.
func (r *Registry) LoadFromConfig(config map[string]*Config) error {
	for name, cfg := range config {
		p := &Persona{
			Name:        name,
			DisplayName: cfg.DisplayName,
			Description: cfg.Description,
			Roles:       cfg.Roles,
			Tools: ToolRules{
				Allow: cfg.Tools.Allow,
				Deny:  cfg.Tools.Deny,
			},
			Connections: ConnectionRules{
				Allow: cfg.Connections.Allow,
				Deny:  cfg.Connections.Deny,
			},
			Context: ContextOverrides{
				DescriptionPrefix:         cfg.Context.DescriptionPrefix,
				DescriptionOverride:       cfg.Context.DescriptionOverride,
				AgentInstructionsSuffix:   cfg.Context.AgentInstructionsSuffix,
				AgentInstructionsOverride: cfg.Context.AgentInstructionsOverride,
			},
			Priority: cfg.Priority,
		}

		if err := r.Register(p); err != nil {
			return fmt.Errorf("registering persona %s: %w", name, err)
		}
	}
	return nil
}

// Config is the configuration format for personas.
type Config struct {
	DisplayName string                `yaml:"display_name"`
	Description string                `yaml:"description,omitempty"`
	Roles       []string              `yaml:"roles"`
	Tools       ToolRulesConfig       `yaml:"tools"`
	Connections ConnectionRulesConfig `yaml:"connections"`
	Context     ContextOverridesYAML  `yaml:"context"`
	Priority    int                   `yaml:"priority,omitempty"`
}

// ConnectionRulesConfig is the YAML configuration for connection rules.
type ConnectionRulesConfig struct {
	Allow []string `yaml:"allow,omitempty"`
	Deny  []string `yaml:"deny,omitempty"`
}

// ToolRulesConfig is the YAML configuration for tool rules.
type ToolRulesConfig struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

// ContextOverridesYAML is the YAML configuration for context overrides.
type ContextOverridesYAML struct {
	DescriptionPrefix         string `yaml:"description_prefix,omitempty"`
	DescriptionOverride       string `yaml:"description_override,omitempty"`
	AgentInstructionsSuffix   string `yaml:"agent_instructions_suffix,omitempty"`
	AgentInstructionsOverride string `yaml:"agent_instructions_override,omitempty"`
}
