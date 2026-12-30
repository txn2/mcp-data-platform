// Package site is the record of a static site served by the platform (#2518):
// a site with named environments, each pointing at one immutable release (a
// file set whose objects are kept by digest, per site), and the hostnames that
// route to an environment or to an application's endpoints.
//
// Publishing adds a release, from a complete file set or derived from another
// release by changing part of it. Promoting and rolling back only move an
// environment's pointer, so no file is copied and the move takes effect on
// the next request. The serving layer is internal/site/sitegw, and it is the
// same layer that serves an application's browser pages (#2517).
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// EnvDev is where changes are made (#2604): every publish, patch and in-place edit
// lands here and nowhere else, and people use the environments a release is
// promoted to. It is always a site's first environment.
const EnvDev = "dev"

// EnvProd is the environment a release reaches last (#2617). A new site starts
// with it, holding the main address, and it is always a site's last
// environment.
const EnvProd = "prod"

// EnvAlias is the name EnvDev had before #2604, accepted for one minor release.
const EnvAlias = "default"

// CanonicalEnvironment is name with the old alias read as EnvDev; aliased
// reports that it was, so the caller can say so.
func CanonicalEnvironment(name string) (canonical string, aliased bool) {
	if name == EnvAlias {
		return EnvDev, true
	}
	return name, false
}

// AliasNote is what a response says when it read the old name.
const AliasNote = `"default" is now "dev": where changes are made and checked before they are promoted. "default" is accepted until the next minor release.`

// The actions a deployment records.
const (
	ActionPublish     = "publish"
	ActionPromote     = "promote"
	ActionRollback    = "rollback"
	ActionApplication = "application"
	// ActionRename records an environment renamed (#2630).
	ActionRename = "rename"
	// ActionBranch records a branch released into dev (#2893).
	ActionBranch = "branch"
)

// reservedHyphens is refused in a name: a DNS label with hyphens there is read
// as an encoded international name.
const reservedHyphens = "--"

// Limits on a record's fields.
const (
	MaxDescription = 2000
	MaxNote        = 2000
	maxHostLen     = 253
	maxRedirects   = 5000
	maxRedirectLen = 2000
)

// Errors a caller reads by identity.
var (
	ErrNotFound      = errors.New("no such site")
	ErrNameTaken     = errors.New("a site with that name exists")
	ErrNoEnvironment = errors.New("the site has no such environment")
	ErrNoRelease     = errors.New("the site has no such release")
	// ErrPruned is a release whose files a sweep removed (#2602): its record
	// stays as history, and nothing can serve, compare or move to it.
	ErrPruned      = errors.New("the release was removed by the release limit")
	ErrNotAllowed  = errors.New("not allowed")
	ErrStale       = errors.New("another change to the environment was recorded first")
	ErrNoDomain    = errors.New("no such domain")
	ErrDomainTaken = errors.New("that hostname is already mapped")
	ErrNoGrant     = errors.New("that person has no access to this site")
	ErrNoJob       = errors.New("no such job")
	// ErrEnvironmentInUse is an environment that cannot be renamed to a name
	// in use, or removed while something is attached to it (#2630); every
	// InUseError is one, saying what.
	ErrEnvironmentInUse = errors.New("environment in use")
)

// InUseError is ErrEnvironmentInUse in the words a person reads: what is in
// the way, and what to do first.
type InUseError struct{ Msg string }

func (e *InUseError) Error() string { return e.Msg }

// Is makes every InUseError an ErrEnvironmentInUse.
func (*InUseError) Is(target error) bool { return target == ErrEnvironmentInUse }

// Site is the record.
type Site struct {
	ID          string `json:"id" example:"site_01J9"`
	Name        string `json:"name" example:"marketing"`
	Description string `json:"description"`
	OwnerEmail  string `json:"owner_email" example:"jane@example.com"`
	// MainEnvironment is the environment the main address,
	// <site>.<pages domain>, serves; "" is none, and the address answers not
	// found.
	MainEnvironment string        `json:"main_environment" example:"prod"`
	Environments    []Environment `json:"environments"`
	// Media is the resource folders the site serves at URL prefixes (#2591),
	// filled by a read of one site.
	Media []Mount `json:"media"`
	// Branch is what the site is a branch of (#2893), absent on a site that
	// is no branch, and on one whose original was deleted.
	Branch    *Branch   `json:"branch,omitempty"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Environment is one named place a release is served from.
type Environment struct {
	Name string `json:"name" example:"prod"`
	// Release is the number of the release served, 0 before the first.
	Release int `json:"release" example:"3"`
	// KeepReleases is the environment's own release limit, nil when it
	// follows the deployment's default (#2602).
	KeepReleases *int `json:"-"`
	// Keep is the limit in force: the last Keep distinct releases the
	// environment pointed at are kept, and 0 keeps every one.
	Keep int `json:"keep_releases" example:"50"`
	// KeepDefault is true when Keep is the deployment's default.
	KeepDefault bool `json:"keep_releases_default"`
	// Kept is how many releases the limit keeps for this environment now.
	Kept int `json:"releases_kept" example:"37"`
	// RequiresApproval makes a promotion here, and making one of its domains
	// public, by someone who is not an administrator a request in the
	// Approvals queue. It is kept by the environments that had it before
	// who_may_release (#2938): an administrator turns it off, and nothing
	// turns it on.
	RequiresApproval bool `json:"requires_approval"`
	// PublicDomains are the domains added to the environment that answer
	// anyone (#2619). Every other address it has, its addresses on the pages
	// domain included, answers only to administrators, the owner, the people
	// who manage the site and whoever it is shared with, after they sign in.
	PublicDomains []string `json:"public_domains"`
	// InternalView opens the environment's private addresses to everyone
	// signed in whose persona is not external: a company intranet.
	InternalView bool `json:"internal_view"`
	// Access is who signs in at its private addresses (#2878): platform, the
	// platform's own sign-in; application, everyone the identity provider of
	// the application environment of its name signs in, with no platform
	// account.
	Access string `json:"access" example:"platform"`
	// Media are the folders the environment serves in place of the site's, by
	// prefix (#2956); a prefix not named here serves the site's folder.
	Media []Mount `json:"media"`
	// Folders is the folder it serves at each of the site's prefixes, its own
	// or the site's, and whether its records are pages (#3162).
	Folders []EnvironmentFolder `json:"folders"`
	// FoldersChangedAt is when Media last changed, nil for never.
	FoldersChangedAt *time.Time `json:"-"`
	// SharedCacheSeconds is how long a CDN or proxy may hold the files its
	// public domains answer (#2965), 0 for not at all. A promote, a content
	// edit, or making a domain private then takes that long to show.
	SharedCacheSeconds int `json:"shared_cache_seconds" example:"10"`
	// Status is what every address of the environment answers (#2631,
	// #2632): online, offline or redirect.
	Status string `json:"status" example:"online"`
	// StatusMessage is an offline environment's message.
	StatusMessage string `json:"message,omitempty"`
	// TileFailure is why the release the environment serves could not be
	// drawn as its tile, as the tile worker recorded it (#2664); empty while
	// it is drawn, being drawn, or not tried yet, and while an earlier picture
	// of the same release is there.
	TileFailure string `json:"tile_failure,omitempty"`
	// TileDrawnAt is when the tile there is was drawn, and TileAsked is true
	// from when a person asked for a new one until it is there (#3706).
	TileDrawnAt *time.Time `json:"tile_drawn_at,omitempty"`
	TileAsked   bool       `json:"tile_asked,omitempty" example:"false"`
	// BackAt is when an offline environment's visitors are told it is
	// expected back.
	BackAt *time.Time `json:"back_at,omitempty"`
	// RedirectTo and RedirectKeepPath are a redirecting environment's
	// target, and whether the request's path and query are kept.
	RedirectTo       string     `json:"redirect_to,omitempty"`
	RedirectKeepPath bool       `json:"keep_path"`
	StatusChangedBy  string     `json:"status_changed_by,omitempty"`
	StatusChangedAt  *time.Time `json:"status_changed_at,omitempty"`
	// WhoMayRelease is who promotes here and rolls it back (#2938): anyone who
	// manages the site, agents and scripts included, or people, where an
	// agent's move waits on one. dev is always anyone.
	WhoMayRelease string    `json:"who_may_release" enums:"anyone,people" example:"people"`
	UpdatedBy     string    `json:"updated_by,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
	// Application is the application that holds the environment as one of its
	// parts (#2735), absent when none does. A part belongs to one application.
	Application *EnvironmentApplication `json:"application,omitempty"`
	// Warning says what keeps the environment from working as a part of its
	// site's application (#3023): the application has no environment of its
	// name, so its /endpoints/ answer 404 until it has one. Absent when
	// nothing is wrong, and on a site that is no application's part.
	Warning string `json:"warning,omitempty" example:"application my-cms has no environment named stage, so this environment's /endpoints/ answer 404 until my-cms has one: add it to the application, or remove stage from the site"`
	// PromoteWarning says where the application is behind for a release that is
	// promoted here now (#3707): the release each of the two environments runs
	// and the migrations not applied here. Only for whoever manages the site.
	PromoteWarning string `json:"promote_warning,omitempty" example:"Application my-cms runs release 1 in prod and release 2 in dev. Migration 3 is not applied in prod. Promote the application to prod as well."`
	// Content is how its pages from content stand (#2955), absent when no
	// folder it serves is content.
	Content *ContentStatus `json:"content,omitempty"`
}

// EnvironmentApplication names the application an environment is a part of.
type EnvironmentApplication struct {
	ID   string `json:"id" example:"app_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name string `json:"name" example:"hello"`
}

// Application is an application that uses a site, with the site's
// environments it holds as parts, in the site's order (#2735).
type Application struct {
	ID           string   `json:"id" example:"app_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name         string   `json:"name" example:"hello"`
	Environments []string `json:"environments" example:"dev,prod"`
}

// Only is s as someone who opens these of its environments sees it. The
// folders are what an environment serves, so none is named to someone who
// opens none.
func (s *Site) Only(envs []Environment) *Site {
	out := *s
	out.Environments = envs
	if len(envs) == 0 {
		out.Media = []Mount{}
	}
	return &out
}

// Named is s to someone who can open nothing of it: its name and its owner,
// whom they can ask for access.
func (s *Site) Named() *Site {
	return &Site{Name: s.Name, OwnerEmail: s.OwnerEmail, Environments: []Environment{}, Media: []Mount{}}
}

// WithoutApplications is s with no environment naming the application it is
// a part of: what a reader who may not open applications is shown (#2735).
// s itself is left as it was.
func (s Site) WithoutApplications() Site {
	s.Environments = slices.Clone(s.Environments)
	for i := range s.Environments {
		s.Environments[i].Application = nil
	}
	return s
}

// ApplicationsOf lists the applications that use envs, each once, in the
// order their first environment comes; [] when none does.
func ApplicationsOf(envs []Environment) []Application {
	out := []Application{}
	at := map[string]int{}
	for _, e := range envs {
		if e.Application == nil {
			continue
		}
		i, ok := at[e.Application.ID]
		if !ok {
			i = len(out)
			at[e.Application.ID] = i
			out = append(out, Application{ID: e.Application.ID, Name: e.Application.Name, Environments: []string{}})
		}
		out[i].Environments = append(out[i].Environments, e.Name)
	}
	return out
}

// Online reports whether the environment serves its release.
func (e *Environment) Online() bool { return e.Status == "" || e.Status == StatusOnline }

// TakesApprovalOff reports whether setting requiresApproval removes the
// environment's approval rule.
func (e *Environment) TakesApprovalOff(requiresApproval *bool) bool {
	return e.RequiresApproval && requiresApproval != nil && !*requiresApproval
}

// AnswersAnyone reports whether the environment answers someone who has not
// signed in at any of its addresses: whether one of its domains is public.
func (e *Environment) AnswersAnyone() bool { return len(e.PublicDomains) > 0 }

// MaxSharedCacheSeconds is the longest a shared cache may hold a site's files.
const MaxSharedCacheSeconds = 60

// EnvironmentSettings is a change to an environment; a nil field is left
// alone, and a new environment takes false for each.
type EnvironmentSettings struct {
	RequiresApproval *bool
	InternalView     *bool
	// SharedCacheSeconds is 0 to MaxSharedCacheSeconds (#2965).
	SharedCacheSeconds *int
	// Access sets who signs in at its private addresses (#2878).
	Access *string
	// WhoMayRelease sets who promotes here (#2938).
	WhoMayRelease *string
	// Place is where the environment goes in the site's order (#2617): a new
	// one there, an existing one moved there. Nil leaves an existing one
	// where it is, and puts a new one last before prod.
	Place *Place
	// Keep changes the release limit when set; KeepDefault, when Keep is nil,
	// returns it to the deployment's default.
	Keep        *int
	KeepDefault bool
}

// Environment is the named environment, nil for none.
func (s *Site) Environment(name string) *Environment {
	for i := range s.Environments {
		if s.Environments[i].Name == name {
			return &s.Environments[i]
		}
	}
	return nil
}

// Pointer is one move of an environment's pointer.
type Pointer struct {
	SiteID      string
	Environment string
	// After is the release the move was decided against.
	After int
	// From is the environment before this one. Looked is the release a
	// promotion was asked for: From must still serve it when the move is made,
	// and 0 does not ask that.
	From   string
	Looked int
	To     int
	Action string
	Actor  string
	// DecidedBy is whose decision carried out a move an agent asked for
	// (#2643): DecidedByElicitation, DecidedByApproval or
	// DecidedByEnvironment; "" for a move a person made.
	DecidedBy string
	// Detail is what the move's history says of it: the branch and its
	// release for ActionBranch (#2893), "" for every other move.
	Detail string
	// Render is the release rendered with the environment's content, the zero
	// value when it has none.
	Render Rendering
}

// Whose decision carried out a move an agent asked for (#2643).
const (
	DecidedByElicitation = "elicitation"
	DecidedByApproval    = "approval"
	DecidedByEnvironment = "environment_setting"
)

// Store keeps sites, releases and domains.
type Store interface {
	Create(ctx context.Context, s *Site) error
	Get(ctx context.Context, id string) (*Site, error)
	GetByName(ctx context.Context, name string) (*Site, error)
	List(ctx context.Context) ([]Site, error)
	Update(ctx context.Context, s *Site) error
	Delete(ctx context.Context, id string) error
	// SetEnvironment creates an environment, or changes its settings.
	SetEnvironment(ctx context.Context, siteID, name string, set EnvironmentSettings, actor string) error
	// SetStatus changes what an environment answers and records it (#2631,
	// #2632).
	SetStatus(ctx context.Context, siteID, env string, st EnvironmentStatus, actor string) error
	// RenameEnvironment moves every reference to an environment's name, and
	// RemoveEnvironment removes one with nothing attached (#2630).
	RenameEnvironment(ctx context.Context, siteID, from, to, actor string) error
	RemoveEnvironment(ctx context.Context, siteID, name string) error
	// SetMainEnvironment gives the main address to an environment, "" to none.
	SetMainEnvironment(ctx context.Context, siteID, env string) error
	// SetDomainPublic makes a site's domain answer anyone, or only those who
	// sign in (#2619).
	SetDomainPublic(ctx context.Context, hostname string, public bool) error
	// SetDomainRole makes a site's domain its environment's primary or not and
	// sets its mode (#2687), taking the mark from the previous primary.
	SetDomainRole(ctx context.Context, hostname string, primary bool, mode string) error
	// RecordRelease writes a release and its files, numbering it next. With a
	// move it also points the environment at the new release, in the one
	// transaction, so a move that loses to another leaves no release behind.
	RecordRelease(ctx context.Context, r *Release, move *Pointer) error
	Release(ctx context.Context, siteID string, number int) (*Release, error)
	ReleaseByID(ctx context.Context, id string) (*Release, error)
	Releases(ctx context.Context, siteID string) ([]Release, error)
	// Files is what a release serves, in path order, however it is stored.
	Files(ctx context.Context, releaseID string) ([]File, error)
	// Tree is one tree of a release, in path order.
	Tree(ctx context.Context, releaseID, tree string) ([]File, error)
	// ServedRender is what environment serves of release rendered with its
	// content (#2955, #3024), false when it serves the release's own output.
	ServedRender(ctx context.Context, siteID, environment string, release int) ([]File, bool, error)
	// StoredFiles lists what a site holds in object storage, each object once,
	// whichever releases share it.
	StoredFiles(ctx context.Context, siteID string) ([]File, error)
	// Point moves an environment, failing with ErrStale when another move
	// got there first, and records the deployment.
	Point(ctx context.Context, p Pointer) error
	Deployments(ctx context.Context, siteID, environment string, limit int) ([]Deployment, error)
	// ReleaseDeployments is every move that put a release into an
	// environment or took it out, newest first (#2895).
	ReleaseDeployments(ctx context.Context, siteID string, number int) ([]Deployment, error)
	// FindReleases is the numbers of a site's releases whose note, or a path
	// of the output files the release itself wrote, holds text, ignoring
	// case (#2895).
	FindReleases(ctx context.Context, siteID, text string) ([]int, error)
	AddDomain(ctx context.Context, d *Domain) error
	Domain(ctx context.Context, hostname string) (*Domain, error)
	Domains(ctx context.Context) ([]Domain, error)
	SiteDomains(ctx context.Context, siteID string) ([]Domain, error)
	RemoveDomain(ctx context.Context, hostname string) error
	// RouteHost is what an added hostname serves, ErrNoDomain for none.
	RouteHost(ctx context.Context, hostname string) (*Route, error)
	// RouteOwn is what a site's main address serves, ErrNoDomain for none.
	RouteOwn(ctx context.Context, siteName string) (*Route, error)
	// RouteEnv is what <site>--<env> serves, ErrNoDomain for none.
	RouteEnv(ctx context.Context, siteName, env string) (*Route, error)
	// SiteAccess reads what decides whether a person may open one
	// environment, fresh.
	SiteAccess(ctx context.Context, siteID, env, email, persona string) (*Access, error)
	// Reaches is that of one person for every site, by the site's id.
	Reaches(ctx context.Context, email, persona string) (map[string]*Reach, error)
	Grants(ctx context.Context, siteID string) ([]Grant, error)
	GrantLevel(ctx context.Context, siteID, email string) (string, error)
	// HeldLevel is the level a person holds: their own grant's, or manage
	// through a manage team grant (#2910).
	HeldLevel(ctx context.Context, siteID, email string) (string, error)
	// SetGrant adds a person or persona, or changes their grant.
	SetGrant(ctx context.Context, siteID string, g *Grant) error
	// RemoveGrant removes the grant to an email or, with email "", a persona.
	RemoveGrant(ctx context.Context, siteID, email, persona string) error
	CreateJob(ctx context.Context, j *Job) error
	Job(ctx context.Context, id string) (*Job, error)
	ActiveJobs(ctx context.Context, siteID string) ([]Job, error)
	// ReportJob records a running job's progress and says whether it was asked
	// to stop.
	ReportJob(ctx context.Context, id string, p JobProgress) (stop bool, err error)
	FinishJob(ctx context.Context, id string, r JobResult) error
	StopJob(ctx context.Context, id string) error
}

var (
	nameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	envRE  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
)

// ValidateName checks a site's name: its form, and that both environments a
// new site starts with have an address that is one DNS label (ValidateLabel),
// which is where its length limit comes from (#2636). A name no environment
// could be added to is refused here, not when the environment is added.
func ValidateName(name string) error {
	if !nameRE.MatchString(name) || strings.Contains(name, reservedHyphens) || strings.HasSuffix(name, "-") {
		return fmt.Errorf("site name %q: start with a letter, then use letters, digits and single hyphens", name)
	}
	if longest := maxLabel - len(reservedHyphens) - len(EnvProd); ValidateLabel(name, EnvProd) != nil && len(name) > longest {
		return fmt.Errorf("site name %q has %d characters. It can have up to %d, because every address of the site adds \"--\" and an environment name to it", name, len(name), longest)
	}
	for _, env := range []string{EnvDev, EnvProd} {
		if err := ValidateLabel(name, env); err != nil {
			return fmt.Errorf("site name %q: %w", name, err)
		}
	}
	return nil
}

// NameFrom is the site name the text a person typed becomes (#2636):
// lowercased, every space, underscore and other separator a hyphen, any other
// character outside a-z and 0-9 dropped, repeated hyphens collapsed, and
// hyphens at either end removed. "My Website" becomes "my-website". The
// result is checked with ValidateName like any other name.
func NameFrom(input string) string {
	out := make([]byte, 0, len(input))
	hyphen := false
	for _, r := range strings.ToLower(input) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = utf8.AppendRune(out, r)
			hyphen = false
		case isSeparator(r) && !hyphen:
			out = append(out, '-')
			hyphen = true
		}
	}
	return strings.Trim(string(out), "-")
}

// isSeparator reports whether a typed character stands between words.
func isSeparator(r rune) bool {
	return unicode.IsSpace(r) || r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '+' || unicode.Is(unicode.Pd, r)
}

// EnvironmentNameRoom is how long an environment name a site of this name
// leaves room for: the longest ValidateEnvironment admits, or less when the
// site name and "--" leave fewer characters of a label (#2636).
func EnvironmentNameRoom(siteName string) int {
	return max(0, min(maxEnvName, maxLabel-len(siteName)-len(reservedHyphens)))
}

// maxEnvName is the longest name ValidateEnvironment admits.
const maxEnvName = 32

// ValidateEnvironment checks an environment's name.
func ValidateEnvironment(name string) error {
	if !envRE.MatchString(name) || strings.Contains(name, reservedHyphens) || strings.HasSuffix(name, "-") {
		return fmt.Errorf("environment name %q: a lowercase letter, then lowercase letters, digits and single hyphens, at most 32", name)
	}
	return nil
}

// maxLabel is the longest a DNS label may be.
const maxLabel = 63

// ReservedLabel reports whether a DNS label has "--" as its 3rd and 4th
// characters: RFC 5891 §4.2.3.1 reserves that form (the one "xn--" takes),
// and certificate authorities refuse to issue for it. The composed label of a
// site whose name is two characters always has it (#2611).
func ReservedLabel(label string) bool {
	return len(label) > reservedAt && strings.HasPrefix(label[reservedAt:], reservedHyphens)
}

// reservedAt is where RFC 5891 reserves "--" in a label: its 3rd and 4th
// characters.
const reservedAt = 2

// ReservedLabelNote is what a site whose composed addresses are reserved
// labels is told, "" for any other site: why its environments other than the
// main one have no address on the pages domain, and what to do instead
// (#2611).
func ReservedLabelNote(siteName, pagesDomain string) string {
	if !ReservedLabel(EnvLabel(siteName, "x")) {
		return ""
	}
	return fmt.Sprintf(`A two-character site name puts "--" in the 3rd and 4th characters of an address like %s.%s. `+
		`DNS reserves that form, so certificate authorities refuse it. The main address still works; give each other environment people use a domain.`,
		EnvLabel(siteName, "prod"), pagesDomain)
}

// EnvLabel is the one DNS label <site>--<env> under the pages domain: every
// environment's own address.
func EnvLabel(siteName, env string) string { return siteName + reservedHyphens + env }

// ParseEnvLabel splits a <site>--<env> label. Neither name may hold "--", so
// the first is the separator.
func ParseEnvLabel(label string) (siteName, env string, ok bool) {
	siteName, env, ok = strings.Cut(label, reservedHyphens)
	return siteName, env, ok && siteName != "" && env != ""
}

// ValidateLabel refuses an environment of a site whose address could not be
// one DNS label: longer than 63, or a form DNS reserves (ReservedLabel).
func ValidateLabel(siteName, env string) error {
	label := EnvLabel(siteName, env)
	if len(label) > maxLabel {
		return fmt.Errorf("address %s is %d characters, and one part of an address can be at most %d: choose a name of %d characters or fewer",
			label, len(label), maxLabel, max(1, maxLabel-len(siteName)-len(reservedHyphens)))
	}
	if ReservedLabel(label) {
		return fmt.Errorf(`address %s has "--" in its 3rd and 4th characters, the form DNS reserves for an encoded international domain name (RFC 5891), `+
			`so certificate authorities refuse it: a site name cannot be two characters`, label)
	}
	return nil
}

// Validate checks the record's own fields: its name, its description and each
// environment's name.
func (s *Site) Validate() error {
	if err := ValidateName(s.Name); err != nil {
		return err
	}
	if len(s.Description) > MaxDescription {
		return fmt.Errorf("description: at most %d bytes", MaxDescription)
	}
	for _, env := range s.Environments {
		if err := ValidateEnvironment(env.Name); err != nil {
			return err
		}
	}
	return nil
}

// NormalizeHost is hostname as a request's Host names it, lowercased, with no
// port or trailing dot.
func NormalizeHost(hostname string) string {
	h := strings.ToLower(strings.TrimSpace(hostname))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(h, ".")
}

// ValidateHostname checks a hostname a domain may map: a plain DNS name of at
// least two labels, with no wildcard or address.
func ValidateHostname(hostname string) error {
	if len(hostname) > maxHostLen || !hostRE.MatchString(hostname) || net.ParseIP(hostname) != nil {
		return fmt.Errorf("hostname %q: a DNS name such as www.example.com, with no wildcard, port or address", hostname)
	}
	return nil
}

// SameOrUnder reports whether host is domain or a name beneath it.
func SameOrUnder(host, domain string) bool {
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// KeepSetting is a change to an environment's release limit (#2602).
type KeepSetting struct {
	// Keep is the new limit; nil with Default false changes nothing.
	Keep *int
	// Default returns the environment to the deployment's default.
	Default bool
}

// errKeep is how a keep_releases a caller cannot have meant is refused.
var errKeep = errors.New(`keep_releases: a whole number (0 keeps every release) or "default"`)

// ParseKeep reads keep_releases as a caller sends it: a whole number, a
// string of digits, or "default". Absent or null changes nothing.
func ParseKeep(raw json.RawMessage) (KeepSetting, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return KeepSetting{}, nil
	}
	if !strings.HasPrefix(text, `"`) {
		return keepNumber(text)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return KeepSetting{}, errKeep
	}
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "default") {
		return KeepSetting{Default: true}, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return KeepSetting{}, errKeep
	}
	return KeepSetting{Keep: &n}, nil
}

// keepNumber reads a JSON number that is a whole number, which JSON Schema's
// integer admits written 50, 50.0 or 5e1.
func keepNumber(text string) (KeepSetting, error) {
	f, err := json.Number(text).Float64()
	if err != nil || f != math.Trunc(f) || f < 0 || f > math.MaxInt32 {
		return KeepSetting{}, errKeep
	}
	n := int(f)
	return KeepSetting{Keep: &n}, nil
}

// The access an environment's private addresses sign people in with (#2878).
const (
	AccessPlatform    = "platform"
	AccessApplication = "application"
)

// What a branch starts from (#2893): the files its original serves in prod or
// in dev, or none.
const (
	FromProd  = EnvProd
	FromDev   = EnvDev
	FromEmpty = "empty"
)

// The states of a branch.
const (
	BranchOpen     = "open"
	BranchReleased = "released"
	BranchClosed   = "closed"
)

// Branch is what a site is a branch of (#2893): the original it started from,
// the original's release it is compared with, and how it ended.
type Branch struct {
	OriginalID string `json:"original_id" example:"site_01J9"`
	Original   string `json:"original" example:"marketing"`
	// StartedFrom is whose files it started with: the original's prod or dev,
	// or empty.
	StartedFrom string `json:"started_from" enums:"prod,dev,empty" example:"prod"`
	// StartRelease is the original's release it started from, or for an empty
	// branch the one the original's prod served then; 0 for none.
	StartRelease int    `json:"start_release" example:"82"`
	Status       string `json:"status" enums:"open,released,closed" example:"open"`
	// Released is the release of the branch that was released, and
	// OriginalRelease the release of the original it became.
	Released        int        `json:"released,omitempty" example:"18"`
	OriginalRelease int        `json:"original_release,omitempty" example:"87"`
	CreatedBy       string     `json:"created_by"`
	CreatedAt       time.Time  `json:"created_at"`
	EndedBy         string     `json:"ended_by,omitempty"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
}

// Open reports whether a branch still takes releases.
func (b *Branch) Open() bool { return b != nil && b.Status == BranchOpen }

// ReadOnly is why a site takes no release, nil for one that takes them: a site
// that is no branch, and an open branch.
func (b *Branch) ReadOnly() error {
	if b == nil || b.Status == BranchOpen {
		return nil
	}
	return &BranchEndedError{Branch: *b}
}

// BranchEndedError refuses a change of a branch that was released or closed.
type BranchEndedError struct{ Branch Branch }

func (e *BranchEndedError) Error() string {
	on := ""
	if e.Branch.EndedAt != nil {
		on = " on " + e.Branch.EndedAt.UTC().Format("January 2, 2006")
	}
	if e.Branch.Status == BranchReleased {
		return fmt.Sprintf("this branch was released into %s%s, so it is read-only: make the change in %s, or start another branch of it",
			e.Branch.Original, on, e.Branch.Original)
	}
	return fmt.Sprintf("this branch of %s was closed%s, so it is read-only: start another branch of %s", e.Branch.Original, on, e.Branch.Original)
}

// BranchSummary is one branch as its original lists it.
type BranchSummary struct {
	Branch
	Name        string `json:"name" example:"marketing-2026"`
	Description string `json:"description"`
	OwnerEmail  string `json:"owner_email" example:"jane@example.com"`
	// Releases is how many releases the branch has published since the copy
	// it started with.
	Releases int `json:"releases" example:"4"`
	// ReleasedAt is when the last of them was made (#3393).
	ReleasedAt *time.Time `json:"last_release_at,omitempty"`
}

// RefPrefix starts the reference that names a site's files to the tools that
// read and edit content.
const RefPrefix = refscheme.Site

const refParts = 3

// Ref names part of an environment's file tree: one file, a folder when Path
// ends in a slash, or the whole tree when Path is empty.
type Ref struct {
	Site        string
	Environment string
	Path        string
	// Rendered reads what a release serves rather than the source it was
	// rendered from (#2920). It is no part of the reference.
	Rendered bool
}

// IsFile reports whether the reference names one file.
func (r Ref) IsFile() bool { return r.Path != "" && !strings.HasSuffix(r.Path, "/") }

// IsRef reports whether s is a site reference.
func IsRef(s string) bool { return strings.HasPrefix(refscheme.Canon(s), RefPrefix) }

// ParseRef reads mcp:site:<site>/<environment>[/<path>].
func ParseRef(s string) (Ref, error) {
	rest, ok := strings.CutPrefix(refscheme.Canon(s), RefPrefix)
	if !ok {
		return Ref{}, fmt.Errorf("not a site reference: %q", s)
	}
	parts := strings.SplitN(rest, "/", refParts)
	if len(parts) < refParts-1 || parts[0] == "" || parts[1] == "" {
		return Ref{}, fmt.Errorf("site reference %q: %s<site>/<environment>, then an optional file path", s, RefPrefix)
	}
	if err := ValidateEnvironment(parts[1]); err != nil {
		return Ref{}, fmt.Errorf("site reference %q: %w", s, err)
	}
	env, _ := CanonicalEnvironment(parts[1])
	ref := Ref{Site: parts[0], Environment: env}
	if len(parts) == refParts {
		ref.Path = parts[2]
	}
	return ref, nil
}

// NotServed refuses a promotion to an environment of the release asked, which
// from, the environment before it, does not serve: it serves now (#2617).
func NotServed(to, from string, asked int, now Release) error {
	return basedon.Current(asked, basedon.NewerError{
		Of: from, Noun: "release", Current: now.Number, By: now.CreatedBy, At: now.CreatedAt,
		Says: fmt.Sprintf("%s takes only the release %s serves, and %s serves release %d, not %d. Promote %s from %s to serve %d.",
			to, from, from, now.Number, asked, to, from, now.Number),
	})
}
