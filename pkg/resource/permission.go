package resource

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/personaname"
)

// Claims represents the identity information needed for resource permission checks.
type Claims struct {
	Sub   string // Keycloak subject (user ID)
	Email string // user email
	// EmailUnverified is true when the identity provider said in so many words
	// that it has not verified Email: a site owned by it is not named (#3253).
	EmailUnverified bool
	Personas        []string // persona names the user belongs to
	Roles           []string // raw roles from auth (may have prefix, e.g., "dp_admin")
	IsAdmin         bool     // resolved by the caller from persona config
	// WritePersonas is the persona folders the caller writes: each persona
	// they belong to whose Resources level gives its people the folder
	// (#2899), read through the installed persona folder rule.
	WritePersonas []string
	// OnBehalfOf is the address of the person an unattended caller acts for,
	// carried from PlatformContext.OnBehalfOfEmail. A managed-script run
	// authenticates as script:<name>, a principal that owns nothing a person
	// owns, so claims built on the principal alone refuse a run the very files
	// its own author can edit -- and file a resource it creates in a library
	// nobody can see. Every rule below that turns on "is this you?" reads this
	// too, so a run reaches what its author reaches and nothing else (#1419,
	// #1487).
	//
	// Empty for every human caller, which is what keeps this inert everywhere
	// else. An empty value must never match an empty owner or an empty scope
	// id: absence of an identity is not a shared identity.
	OnBehalfOf string
	// OnBehalfOfSub is the subject the person named by OnBehalfOf authenticates
	// as, carried from PlatformContext.OnBehalfOfSub. A user library is keyed by
	// subject: a session files there by its own Sub, and the portal's upload
	// does too. A run that knew only its author's ADDRESS filed the same path
	// in a second library keyed by that address, so one person's session and
	// their script resolved scope=user to two files (#1677). Every rule below
	// that keys a user library reads this first, so a run and its author's
	// session name one library.
	//
	// Empty when the platform has not yet seen the author authenticate, in
	// which case the address keys the run's library as before. Empty for every
	// human caller, whose own Sub is the same thing.
	OnBehalfOfSub string
	// NoGlobal withholds the Global library: the caller is a person of an
	// external persona, who reads their own folder and nothing every
	// signed-in person reads (#2257, #2290).
	NoGlobal bool
	// ExternalFolder reports whether a user library belongs to a person of
	// an external persona, for a caller whose persona has External files at
	// view or manage (#2290). nil is none: the caller reaches no external
	// person's folder through it.
	ExternalFolder func(scopeID string) bool
	// ManageExternalFiles is External files at manage: the caller also
	// writes the folders ExternalFolder names, so renames, versions, moves,
	// deletes and shares what is in them.
	ManageExternalFiles bool
	// Shared reports the permission a share gives the caller on a resource:
	// "editor", "viewer", or "" for none (#2258). nil is no share. A viewer
	// share reaches the resource as CanAccessResource, an editor share as
	// CanEditResource; neither moves or deletes it.
	Shared func(resourceID string) string
	// folderWrite reports whether a write grant on a Global folder covers a
	// path (#2684), and grantedFolders lists those folders; nil is none.
	// WithFolderGrants sets them.
	folderWrite    func(path string) bool
	grantedFolders func() []string
}

var (
	personaFolderMu   sync.RWMutex
	personaFolderRule func(personas []string) []string
	projectFolderRule func(address string, personas []string) (read, write []string)
)

// InstallProjectFolderRule sets the rule every caller's claims read project
// folders through (#2892): the projects whose folder a person with this
// address and these personas reads, and the ones they write. The platform
// installs it from its project store; until it does, nobody but a platform
// administrator reaches a project folder. nil removes it.
func InstallProjectFolderRule(rule func(address string, personas []string) (read, write []string)) {
	personaFolderMu.Lock()
	defer personaFolderMu.Unlock()
	projectFolderRule = rule
}

// projectFolders is the project folders the caller reads and writes, by the
// installed rule. A caller with no address reaches none: an unattended caller
// reaches what the person it acts for reaches. A person of an external persona
// is on no team.
func projectFolders(c Claims) (read, write []string) {
	if c.NoGlobal {
		return nil, nil
	}
	personaFolderMu.RLock()
	rule := projectFolderRule
	personaFolderMu.RUnlock()
	addr := PersonAddress(c)
	if rule == nil || addr == "" {
		return nil, nil
	}
	return rule(addr, c.Personas)
}

// InstallPersonaFolderRule sets the rule every caller's claims read their
// persona folder writes through: which of the named personas give their
// people their folder, each one whose Resources level is the persona folder
// level (#2899). The platform installs it from its persona registry; until it
// does, no persona does, and only a platform administrator writes a persona
// folder. nil removes it.
func InstallPersonaFolderRule(rule func(personas []string) []string) {
	personaFolderMu.Lock()
	defer personaFolderMu.Unlock()
	personaFolderRule = rule
}

// SetPersonas makes personas the persona folders the caller belongs to, and
// the ones among them whose folder their people write, by the installed rule,
// WritePersonas ([] when none, never nil).
func (c *Claims) SetPersonas(personas []string) {
	c.Personas = personas
	c.WritePersonas = personaFoldersWritten(personas)
}

// personaFoldersWritten is the persona folders the people of the named
// personas write, by the installed rule; [] when none, never nil.
func personaFoldersWritten(personas []string) []string {
	personaFolderMu.RLock()
	rule := personaFolderRule
	personaFolderMu.RUnlock()
	out := []string{}
	if rule == nil || len(personas) == 0 {
		return out
	}
	for _, name := range rule(personas) {
		if slices.Contains(personas, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// BuildClaims assembles permission claims from an authenticated caller's
// identity. It owns the persona-folder rule so every surface that
// must apply the resource read rule — the resources middleware, prompt
// attachment serving (#1013), the attachment REST handler — derives claims
// identically instead of each reimplementing it.
//
// persona is the caller's single resolved persona; pass "" when none is
// resolved. It is separate from roles because persona membership is resolved
// from roles by the platform's persona registry, which this package does not
// see.
func BuildClaims(sub, email, persona string, roles []string, isAdmin bool) Claims {
	c := Claims{
		Sub:     sub,
		Email:   email,
		Roles:   roles,
		IsAdmin: isAdmin,
	}
	if persona != "" {
		// Every persona the caller holds (#2882).
		c.SetPersonas(personaname.Names(persona))
	}
	return c
}

// ActingFor returns the claims with the address of the person an unattended
// caller acts for, and the subject that person authenticates as. It is a step
// after BuildClaims rather than another parameter on it because only the
// surfaces an unattended caller reaches have an address to supply, and a
// surface that has none says nothing.
//
// Empty values are a no-op, so a surface can pass whatever its context carries
// without asking whether the caller is one. The subject is only read alongside
// an address: a subject with no person behind it names nobody.
func (c Claims) ActingFor(address, subject string) Claims {
	c.OnBehalfOf, c.OnBehalfOfSub = address, ""
	if address != "" {
		c.OnBehalfOfSub = subject
	}
	return c
}

// CanWriteScope checks whether the caller has write permission for the given scope.
func CanWriteScope(c Claims, scope Scope, scopeID string) bool {
	switch scope {
	case ScopeUser:
		// Both sides of every identity comparison here must be non-empty. A
		// caller with no subject and a scope with no id are not the same
		// person: absence of an identity is not a shared identity, and
		// ValidateScope refuses an empty user scope id at every door anyway.
		//
		// Any authenticated user can write to their own user scope, and an
		// unattended caller to the scope of the person it acts for -- which is
		// the same scope, reached by the only identifier such a caller has.
		// Platform admins can write to any user scope.
		//
		// The address is tested alongside the subject because a user scope is
		// keyed by either: VisibleScopes has always matched both, so a library
		// named by address was one its owner could see and could not manage --
		// an administrator scoping a resource to somebody by email, and a
		// script filing one into its author's library, both produce a row its
		// owner is refused. Read and write name the same person here.
		return isOwnScope(c, scopeID) || isPlatformAdmin(c) ||
			(c.ManageExternalFiles && externalFolder(c, scope, scopeID))
	case ScopePersona:
		return isPlatformAdmin(c) || writesPersona(c, scopeID)
	case ScopeGlobal:
		return isPlatformAdmin(c)
	case ScopeProject:
		if isPlatformAdmin(c) {
			return true
		}
		_, write := projectFolders(c)
		return scopeID != "" && slices.Contains(write, scopeID)
	default:
		return false
	}
}

// canMoveToLibrary reports whether the caller may file a resource into the named
// library. The caller must separately be allowed to modify the resource itself
// (CanModifyResource); this answers only the destination half, by the one rule
// an upload meets (#2899): a persona's people move a file into its folder
// exactly when they may add one there. A Global folder a write grant covers
// takes it too (#2684): path is the folder it lands in.
func canMoveToLibrary(c Claims, scope Scope, scopeID, path string) bool {
	return c.CanWriteFolder(scope, scopeID, path)
}

// CanModifyResource checks whether the caller can update or delete a resource.
// The caller must be the recorded uploader OR have write permission for the
// scope the resource lives in.
//
// "The recorded uploader" is uploadedByCaller, and it is one rule for the person
// and for anything acting for them, which is what keeps the two from diverging
// in either direction (#1419, #1576). See it for what each half is for.
//
// A write grant covering the resource's folder is that authority in one
// subtree of Global (#2684). In a project's folder only the team role decides:
// a person who left the team, or became a Viewer, changes no file there, their
// own uploads included (#3567); what they attached to a discussion is CanChange's.
func CanModifyResource(c Claims, r *Resource) bool {
	if r.Scope != ScopeProject && uploadedByCaller(c, r) {
		return true
	}
	return c.CanWriteFolder(r.Scope, r.ScopeID, r.Path)
}

// CanAccessResource checks whether the caller may see a specific resource at
// all: it is inside their visible scopes, OR they hold write authority over the
// scope it lives in (a platform admin, or a person of that persona at its persona folder level).
//
// The second clause is what separates this from CanReadResource. VisibleScopes
// is membership-based and grants an admin no cross-persona read, so a platform
// admin who uploads a persona-scoped resource — which CanWriteScope explicitly
// permits — was then refused GET, PATCH and DELETE on it: they could create
// material they could neither manage nor remove. Use this as the visibility gate
// on a resource the caller names by id; CanReadResource remains the membership
// rule for enumeration -- a listing, a search -- because that hands the caller
// material they did not name.
//
// It deliberately checks CanWriteScope rather than CanModifyResource: the latter
// also grants the original uploader, and that grant is not re-derived from
// current authority. An admin who uploaded into another user's scope and then
// lost their admin role would otherwise keep reading, editing, and deleting that
// user's private file forever, because the uploader_sub on the row never
// changes. Every legitimate uploader whose authority came from their own scope
// (a user uploading to their own user scope) is already covered by
// CanReadResource.
//
// "Names by id" covers a file named by its mcp:// URI as well, which is how an
// asset reference declares one and how MCP resources/read asks for one (#3191),
// and a file named by its mcp:resource: reference, which is how knowledge fetch
// dereferences one (#1584). Each is a question about what the caller may reach,
// asked about a file they stated; asking them on the membership rule told one
// administrator, in one session, both that they may read a file and that they
// may not. Find is that question with the lookup in front of it, and
// WithShares is how a tool call's claims carry the shares it reads.
//
// The one narrow exception is an unattended caller acting for the person who
// uploaded the file INTO THEIR OWN LIBRARY (uploadedBy). That is the same grant
// CanReadResource already gives the person, reached by the only identifier such
// a caller has, and it carries none of the decay the warning above is about --
// see uploadedBy for why the scope is part of the test. What a caller may CHANGE
// is a wider set than this, and deliberately so; a surface that authorizes on
// CanModifyResource alone is granting that wider set (#1576).
func CanAccessResource(c Claims, r *Resource) bool {
	return CanReadResource(c, r) || CanWriteScope(c, r.Scope, r.ScopeID) || uploadedBy(c, r) || shared(c, r) != "" ||
		externalFolder(c, r.Scope, r.ScopeID)
}

// externalFolder reports whether a user library is an external person's
// folder the caller's External files level reaches (#2290).
func externalFolder(c Claims, scope Scope, scopeID string) bool {
	return scope == ScopeUser && scopeID != "" && c.ExternalFolder != nil && c.ExternalFolder(scopeID)
}

// CanChange reports whether the caller may rename, describe, revise and
// delete the file: what CanModifyResource allows, and a file they attached to a
// discussion themselves, whatever their role in the project, for as long as
// they are in it (#3595). Where the file is and who else reads it stay
// CanModifyResource's.
func (c Claims) CanChange(r *Resource) bool {
	return CanModifyResource(c, r) || r.Scope == ScopeProject &&
		strings.HasPrefix(r.Path, libscope.Discussions+"/") && uploadedByCaller(c, r) && CanReadResource(c, r)
}

// CanEditResource reports whether the caller may rename the resource, change
// its description and tags, and write a new version of its content: what
// CanChange allows, and an editor share (#2258). Moving and deleting it
// are not an editor share's.
func CanEditResource(c Claims, r *Resource) bool {
	return c.CanChange(r) || shared(c, r) == sharePermissionEditor
}

// sharePermissionEditor is the share permission that edits.
const sharePermissionEditor = "editor"

// shared is the permission a share gives the caller on r, "" for none.
func shared(c Claims, r *Resource) string {
	if c.Shared == nil || r == nil {
		return ""
	}
	return c.Shared(r.ID)
}

// CanReadResource checks whether a resource is in a library the caller belongs
// to. It is the rule for handing out files nobody named -- resources/list, a
// search, an attachment list. A file the caller names is CanAccessResource's.
func CanReadResource(c Claims, r *Resource) bool {
	for _, sf := range VisibleScopes(c) {
		if sf.Scope == r.Scope {
			if sf.Scope == ScopeGlobal {
				return true
			}
			if sf.ScopeID == r.ScopeID {
				return true
			}
		}
	}
	return false
}

// CanSeeLibrary reports whether the caller may read the named library at all.
//
// It is the listing rule plus write authority, which is the same pair
// CanAccessResource applies to one resource: membership is what makes a library
// visible, and an administrator who may write a library they are not a member
// of must still be able to read and reorganize it.
//
// A platform administrator who uploads into a persona they do not belong to is
// the case this exists for. CanWriteScope permits the upload and
// CanAccessResource permits every later read of the file by id, so a library
// rule built on membership alone left that administrator holding material they
// could create and could not find.
func CanSeeLibrary(c Claims, lib ScopeFilter) bool {
	for _, sf := range VisibleScopes(c) {
		if sf.Scope == lib.Scope && (sf.Scope == ScopeGlobal || sf.ScopeID == lib.ScopeID) {
			return true
		}
	}
	return CanWriteScope(c, lib.Scope, lib.ScopeID) || externalFolder(c, lib.Scope, lib.ScopeID)
}

// narrowScopes keeps the visible scopes matching the caller-requested scope and
// optional scope id. A request naming a scope the caller has none of narrows to
// nothing, which is a listing with no rows rather than an unfiltered one.
func narrowScopes(visible []ScopeFilter, scopeParam, scopeIDParam string) []ScopeFilter {
	var narrowed []ScopeFilter
	for _, sf := range visible {
		if string(sf.Scope) == scopeParam {
			if scopeIDParam == "" || sf.ScopeID == scopeIDParam {
				narrowed = append(narrowed, sf)
			}
		}
	}
	return narrowed
}

// ListScopes is the visibility predicate one listing request runs under: the
// scopes it may read, and whether it is unrestricted.
//
// An unnarrowed listing by a platform administrator is every library in the
// deployment. That is what the control asking for it has always been labeled,
// and it is the only reading under which an administrator's own uploads into a
// persona library appear in a listing at all. Every other caller's unnarrowed
// listing is their visible scopes, unchanged.
//
// A narrowed listing accepts one library the caller may see or write, which is
// the rule a folder move already runs under (CanSeeLibrary). Naming a library
// the caller may not reach narrows to nothing rather than widening: the empty
// set is a listing with no rows, which is what the store returns for it.
//
// A scope named without an id is a kind rather than a library -- "persona",
// with no persona -- so it can only narrow the caller's own memberships. The
// portal never sends one; a hand-written request that does gets the membership
// answer rather than a widened one.
func ListScopes(c Claims, scopeParam, scopeIDParam string) (scopes []ScopeFilter, all bool) {
	if scopeParam == "" {
		if isPlatformAdmin(c) {
			return nil, true
		}
		return VisibleScopes(c), false
	}
	named := ScopeFilter{Scope: Scope(scopeParam), ScopeID: scopeIDParam}
	if scopeIDParam != "" && CanSeeLibrary(c, named) {
		return []ScopeFilter{named}, false
	}
	return narrowScopes(VisibleScopes(c), scopeParam, scopeIDParam), false
}

// VisibleScopes returns the set of (scope, scope_id) tuples the caller is
// allowed to see. Always derived from claims, never from request input.
func VisibleScopes(c Claims) []ScopeFilter {
	var filters []ScopeFilter

	// Every authenticated user sees global resources, but for a person of an
	// external persona.
	if !c.NoGlobal {
		filters = append(filters, ScopeFilter{Scope: ScopeGlobal})
	}

	// User sees their own resources (match by sub or address so admins can
	// scope resources to users by email address). For an unattended caller the
	// subject and the address are the person it acts for, which is also where
	// its own writes land; see PersonAddress for why its own Email is not
	// consulted.
	if c.Sub != "" {
		filters = append(filters, ScopeFilter{Scope: ScopeUser, ScopeID: c.Sub})
	}
	if sub := personSubject(c); sub != "" && sub != c.Sub {
		filters = append(filters, ScopeFilter{Scope: ScopeUser, ScopeID: sub})
	}
	// The address stays visible beside the subject: a resource an administrator
	// scoped to somebody by address, or one a run filed before the platform had
	// seen its author's subject, is keyed by it.
	if addr := PersonAddress(c); addr != "" && addr != c.Sub && addr != personSubject(c) {
		filters = append(filters, ScopeFilter{Scope: ScopeUser, ScopeID: addr})
	}

	// User sees resources for each persona they belong to.
	for _, p := range c.Personas {
		filters = append(filters, ScopeFilter{Scope: ScopePersona, ScopeID: p})
	}

	// And the folder of each project they see (#2892).
	read, _ := projectFolders(c)
	for _, id := range read {
		filters = append(filters, ScopeFilter{Scope: ScopeProject, ScopeID: id})
	}

	return filters
}

// PersonAddress is the address of the person these claims speak for.
//
// For anyone acting as themselves that is their own. For an unattended caller
// it is the person it acts for, and its own Email is deliberately not consulted:
// a managed-script run carries its OWNER's address for accountability while
// presenting its version AUTHOR's roles, and after a transfer those are
// different people. Treating the owner's address as a scope the run may reach
// would combine one person's authority with another's ownership, which is a
// pairing neither of them has (#1419).
//
// It is exported because it is also what a write records as its author: a row a
// script produced has to name the person whose authority ran, or a scheduled
// refresh reads in the version history as having been made by whoever happens to
// own the script.
func PersonAddress(c Claims) string {
	if c.OnBehalfOf != "" {
		return c.OnBehalfOf
	}
	return c.Email
}

// personSubject is the subject the person these claims speak for authenticates
// as: their own for anyone acting as themselves, and for an unattended caller
// the subject of the person it acts for, when the platform has seen that person
// authenticate. It is what keys the user library a write with no scope named
// lands in, so a run and its author's session file one path in one library
// (#1677).
//
// It falls back to the caller's own Sub, which for a run is its principal. That
// keys no library a person looks in, which is why ResolveScopeFor consults the
// address before it for an unattended caller.
func personSubject(c Claims) string {
	if c.OnBehalfOf != "" && c.OnBehalfOfSub != "" {
		return c.OnBehalfOfSub
	}
	return c.Sub
}

// isOwnScope reports whether a user scope id names the person these claims speak
// for, by any of the identifiers a user scope is keyed on: the subject, the
// address, and for an unattended caller the subject of the person it acts for.
// Both sides must be non-empty: absence of an identity is not a shared identity.
//
// The comparison is exact, deliberately. VisibleScopes emits the address
// verbatim and CanReadResource compares it verbatim, and those are what the
// store's listing predicate is built from; folding case here alone would make a
// resource modifiable and deletable by somebody it never appears in a listing
// for. Read and write have to name the same person, so they compare the same
// way -- and a case-folded scope id is a listing problem to solve in the store,
// not an authority to grant ahead of it.
func isOwnScope(c Claims, scopeID string) bool {
	if scopeID == "" {
		return false
	}
	if scopeID == c.Sub || scopeID == personSubject(c) {
		return true
	}
	return scopeID == PersonAddress(c)
}

// uploadedBy reports whether a resource is one the person an unattended caller
// acts for uploaded INTO THEIR OWN LIBRARY, matched on the address the row
// records. It is the visibility arm: CanAccessResource uses this, and
// CanModifyResource uses the wider, symmetric uploadedByCaller.
//
// The scope is part of the test rather than incidental to it. The uploader arm
// is the one grant on a resource that is never re-derived from current
// authority, which is why CanAccessResource refuses it: an administrator who
// uploaded into somebody else's scope and later lost the role would otherwise
// keep reading that person's private file forever. Admitting an unattended
// caller to SEE a resource on the address alone would hand a script exactly that
// permanent reach over material its author was only ever entrusted to place.
//
// Narrowing it to a file sitting in its own uploader's user library leaves only
// the case this exists for: a person's own script reaching a file they uploaded
// through the portal, which files a personal resource under the uploader's
// subject. Everything they uploaded on somebody else's behalf -- another user's
// scope, a persona library, the global one -- is excluded, and reaching those
// still takes the scope authority CanWriteScope asks for.
//
// The address comparison here IS case-folded, unlike isOwnScope above, and the
// difference is not an oversight: this one reads a value off the row rather than
// a scope id the store lists by, so there is no listing predicate for it to
// disagree with. It matches the asset toolkit's ownsResource, which folds for
// the same reason.
//
// Every side must be non-empty: absence of an identity is not a shared identity.
func uploadedBy(c Claims, r *Resource) bool {
	return c.OnBehalfOf != "" && r.UploaderEmail != "" &&
		r.Scope == ScopeUser && r.UploaderSub != "" && r.UploaderSub == r.ScopeID &&
		strings.EqualFold(r.UploaderEmail, c.OnBehalfOf)
}

// uploadedByCaller reports whether a resource records this caller as its
// uploader. It is the uploader arm of CanModifyResource, and it is deliberately
// ONE rule rather than a person's rule beside a stand-in for it.
//
// A resource records two things about who filed it. The SUBJECT is whoever made
// the call, which for a run is the principal script:<name>. The ADDRESS is
// PersonAddress at the time of the write: the person themselves, or the person
// an unattended caller acted for. Both sides of both comparisons must be
// non-empty -- absence of an identity is not a shared identity.
//
// The subject admits a caller acting as THEMSELVES only. A person's subject
// comes from the identity provider and names one person; a script principal is
// script:<name> and a script name is unique only within its OWNER
// (idx_scripts_name_owner, migration 000119), so two people who each keep a
// daily-sales would present the same subject, and matching an unattended caller
// on it would hand one person's automation the files the other's filed. The
// address is what identifies an unattended caller, and a run's own writes record
// it, so nothing is lost by reading only that for them.
//
// Reading the address makes the arm survive a MOVE. A move rewrites the library,
// the folder and the mcp:// address and never the uploader columns, so a person
// who uploaded a file goes on modifying it after it is filed into a persona
// library they merely belong to, which canMoveToLibrary deliberately permits
// (#1576). Before that the uploader arm for an unattended caller required the
// file to be sitting in its own uploader's user library, so a person who moved a
// CSV their own scheduled script refreshes broke the schedule: nothing warned at
// the move, the schedule stayed enabled, and whether it broke turned on whether
// the author happened to be a platform administrator.
//
// Reading the address for the PERSON too, and not only for what acts for them,
// is what keeps the two from diverging the other way. A resource a run filed
// records the principal as its subject and the author as its address, so a
// person's own subject does not match it; once such a file leaves their library
// their scope authority ends with it, and an arm that read the address only for
// unattended callers would leave every OTHER script that person writes able to
// rewrite a file they cannot touch themselves.
//
// The address is folded for case, unlike the scope id isOwnScope compares: this
// reads a value off the row rather than a scope id the store lists by, so there
// is no listing predicate for it to disagree with. It matches the asset
// toolkit's ownsResource, which folds for the same reason.
//
// The grant is not re-derived from current authority, which is why
// CanAccessResource refuses it and uses the narrower uploadedBy instead: an
// administrator who uploaded into somebody else's scope and later lost the role
// keeps MODIFY authority over that row, and so does anything acting for them.
// That decay is unchanged; what changed is that it reaches the person and their
// scripts alike rather than whichever of the two the scope happened to favor.
func uploadedByCaller(c Claims, r *Resource) bool {
	if c.OnBehalfOf == "" && r.UploaderSub != "" && r.UploaderSub == c.Sub {
		return true
	}
	addr := PersonAddress(c)
	return addr != "" && r.UploaderEmail != "" && strings.EqualFold(r.UploaderEmail, addr)
}

// isPlatformAdmin is the caller's IsAdmin, which every surface resolves by the
// platform's one administrator rule: the persona the roles resolve to is the
// admin persona (#2228). A role's name alone grants nothing.
func isPlatformAdmin(c Claims) bool {
	return c.IsAdmin
}

// writesPersona reports whether the caller writes a persona's folder: they
// belong to the persona and its Resources level gives its people the folder
// (#2899). No role grants it.
func writesPersona(c Claims, personaName string) bool {
	return personaName != "" && slices.Contains(c.Personas, personaName) && slices.Contains(c.WritePersonas, personaName)
}

// ResolveScopeFor settles the library a write files a resource in when its
// caller named only part of one.
//
// The default is the caller's own user library, the one place every
// authenticated caller may write; a persona or global library is named
// explicitly, because it is visible to people other than its author.
//
// "The caller's own" is the person, not the principal. A managed-script run
// authenticates as script:<name>, and defaulting to that would file the resource
// in a library belonging to nobody: present to the run and absent from its
// author's Resources page, which is where the person who scheduled it will look.
// It defaults to the library the author's own session files in instead: the one
// keyed by their subject, when the platform has seen them authenticate, and
// otherwise the one keyed by their address (#1419, #1677).
//
// It is here rather than on each write surface because the two are the same
// decision. manage_resource and an export destination that disagreed about where
// "no scope" means would file one caller's two writes in two libraries.
func ResolveScopeFor(scope Scope, scopeID string, claims Claims) (resolved Scope, resolvedID string) {
	if scope == "" {
		scope = ScopeUser
	}
	if scope == ScopeUser && scopeID == "" {
		if claims.OnBehalfOf != "" {
			scopeID = cmp.Or(claims.OnBehalfOfSub, claims.OnBehalfOf)
		} else {
			scopeID = claims.Sub
		}
	}
	if scope == ScopeGlobal {
		scopeID = ""
	}
	return scope, scopeID
}
