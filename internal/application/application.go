// Package application is the record of an application built on the platform
// (#2411): one name for everything a bespoke system is made of — an
// application database schema with its migrations, managed scripts (an
// endpoint or a form is its script's binding), webhook sources and the portal
// assets that are its user interface — and its releases, each of which pins
// the migration version and every script's and asset's version.
//
// While a script or an asset belongs to a released application, the version
// its application's current release pins is the one a run executes and the
// portal serves; saving it changes nothing live until the next release. A
// part belongs to at most one application.
//
// An application has one owner. Everyone signed in reads it; its owner and
// administrators edit its record and its parts; administrators release, roll
// back, export and import, because a release changes the code behind a public
// endpoint and runs migrations on the target database. The owner does so in
// the first environment of two or more (#3753, owners.go).
package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// The kinds of part.
const (
	KindScript = "script"
	KindAsset  = "asset"
	KindSource = "source"
	// KindSchema is the application database schema the application holds
	// (#2539), at most one, identified as "<connection>/<schema>". Its
	// migrations are applied by releases; it is not pinned, since a release
	// records the migration version instead.
	KindSchema = "schema"
	// KindSite is one environment of a static site (#2518), identified as
	// "<site>/<environment>". A release pins the site's newest release number
	// and points the environment at it.
	KindSite = "site"
)

// Kinds is every kind of part, in the order a listing shows them.
var Kinds = []string{KindScript, KindAsset, KindSource, KindSchema, KindSite}

// The actions a release row records.
const (
	ActionRelease  = "release"
	ActionRollback = "rollback"
	ActionImport   = "import"
	// ActionPin is a release the platform made to hold an environment at what
	// it already runs (#3244): pinned when a second environment was added, or
	// on upgrade.
	ActionPin = "pin"
)

// Errors a caller reads by identity.
var (
	ErrNotFound   = errors.New("application not found")
	ErrNameTaken  = errors.New("an application with that name exists")
	ErrSchemaHeld = errors.New("another application holds that schema")
	ErrPartTaken  = errors.New("the part belongs to another application")
	ErrNoPart     = errors.New("the application has no such part")
	ErrNotAllowed = errors.New("not allowed")
	ErrNoRelease  = errors.New("the application has no such release")
	// ErrStale is a release recorded against a current release another
	// release has since moved.
	ErrStale = errors.New("another release of the application was recorded first")
	// ErrApprovalRequired is an agent's promote or rollback into an
	// environment only people release into (#2706, #2709): a person carries it
	// out in the portal.
	ErrApprovalRequired = errors.New("APPROVAL_REQUIRED")
)

// Application is the record.
type Application struct {
	ID          string `json:"id" example:"app_01J9..."`
	Name        string `json:"name" example:"shop"`
	Description string `json:"description" example:"The storefront, its API and its orders"`
	OwnerEmail  string `json:"owner_email" example:"jane@example.com"`
	// Connection and Schema are the application database schema whose
	// migrations a release applies. Empty for an application with none.
	Connection string `json:"connection" example:"orders"`
	Schema     string `json:"schema" example:"shop"`
	// SchemaAdoptedVersion is the migration version the schema had applied
	// when it was added to the application (#2539): migrations no release
	// applied, which a rollback never reverts.
	SchemaAdoptedVersion int `json:"schema_adopted_version" example:"0"`
	// CurrentRelease is the number of the release in force, 0 before the
	// first.
	CurrentRelease int `json:"current_release" example:"3"`
	// ContractVersion is the contract its front ends call (#2679), raised by
	// hand when a release breaks it; 0 declares none, and every front end is
	// compatible.
	ContractVersion int `json:"contract_version" example:"3"`
	// SecretConnections are the connections the secrets its scripts store
	// may be sent through (#3116), set by its owner or an administrator;
	// empty lets its scripts store none.
	SecretConnections []string  `json:"secret_connections"`
	CreatedBy         string    `json:"created_by" example:"jane@example.com"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	Parts             []Part    `json:"parts"`
	// Environments are where the application runs, in promotion order: a
	// release lands in the first, a promote copies an environment's release
	// to the next, and the last is what /endpoints/<name> and every handler
	// naming no environment run (#2696).
	Environments []Environment `json:"environments"`
	// Version goes with a save of the description, the owner or the contract
	// version, which is refused when somebody else saved since (#3369).
	Version string `json:"version,omitempty" example:"9f2c41d07ab35e18"`
	// ChangedBy is who an update is made by; never read back.
	ChangedBy string `json:"-"`
}

// Environment is one place the application runs (#2696).
type Environment struct {
	Name string `json:"name" example:"dev"`
	// Release is the release it runs, 0 for none yet.
	Release int `json:"release" example:"8"`
	// WhoMayRelease is who releases, promotes and rolls back into it (#2938):
	// anyone who manages the application, agents and scripts included, or
	// people, where a person does it in the portal.
	WhoMayRelease string `json:"who_may_release" enums:"anyone,people" example:"people"`
	// ReleasedOnly makes the environment run only the script versions its
	// release holds (#2938).
	ReleasedOnly bool `json:"released_only"`
	// Schema is the schema its runs read and write on the application's
	// connection (#2709), empty for an application holding none. An
	// environment that existed before #2709 uses the application's schema.
	Schema    string    `json:"schema" example:"orders_dev"`
	UpdatedBy string    `json:"updated_by" example:"jane@example.com"`
	UpdatedAt time.Time `json:"updated_at"`
	// Version goes with a save of the environment's rules, as an
	// application's does with its own (#3370).
	Version string `json:"version,omitempty" example:"0c81e6f2b9d4a753"`
	// Held is the run role created for a new environment's schema, stored
	// with it; never read back or serialized.
	Held *HeldSchema `json:"-"`
	// FirstPin is the release that holds the application's only environment
	// at what it runs, recorded in the transaction that adds this one, so a
	// failed add leaves no release behind (#3244); never read back.
	FirstPin *Recorded `json:"-"`
}

// Last is the environment /endpoints/<name> runs, nil for none.
func (a *Application) Last() *Environment {
	if len(a.Environments) == 0 {
		return nil
	}
	return &a.Environments[len(a.Environments)-1]
}

// EnvironmentNamed is the environment called name and its position; "" names
// the last.
func (a *Application) EnvironmentNamed(name string) (*Environment, int, bool) {
	if name == "" {
		if l := a.Last(); l != nil {
			return l, len(a.Environments) - 1, true
		}
		return nil, -1, false
	}
	for i := range a.Environments {
		if a.Environments[i].Name == name {
			return &a.Environments[i], i, true
		}
	}
	return nil, -1, false
}

// Move is one environment moved to a release: Number, decided while it ran
// Expect, by By (#2696).
type Move struct {
	Environment string
	Number      int
	Expect      int
	// From is the environment a promotion takes Number from, and must still
	// run it when the move is made; "" does not ask that.
	From string
	By   string
	// Action is MovePromote or MoveRollback for a move between environments,
	// what the application's history calls it (#3159).
	Action string
	// Spend uses the approval the move is made with, in the transaction that
	// makes it (#3753); nil for a move that needs none. Its error undoes the
	// move.
	Spend func(ctx context.Context, tx *sql.Tx) error
}

// The moves of an environment to a release.
const (
	MovePromote  = "promote"
	MoveRollback = "rollback"
)

// Variable is NAME=value in one environment, or the application-wide default
// when Environment is empty (#2696). A value is plain text; a stored secret
// is referenced in it as {{secret:<name>}} and filled when a request is sent.
type Variable struct {
	Environment string    `json:"environment" example:"prod"`
	Name        string    `json:"name" example:"API_BASE"`
	Value       string    `json:"value" example:"https://pay.example.com"`
	UpdatedBy   string    `json:"updated_by" example:"jane@example.com"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// VariablesFor is the variables a run in env sees: the defaults overlaid by
// env's own.
func VariablesFor(vars []Variable, env string) map[string]string {
	out := map[string]string{}
	for _, v := range vars {
		if v.Environment == "" {
			out[v.Name] = v.Value
		}
	}
	for _, v := range vars {
		if v.Environment == env && env != "" {
			out[v.Name] = v.Value
		}
	}
	return out
}

// EnvironmentRules is a change to who may release into an environment and
// whether it runs released versions alone (#2938); a nil field is left alone.
// OwnSchema true moves an environment that shares its schema onto one of its
// own (#3151); the store never reads it.
type EnvironmentRules struct {
	WhoMayRelease *string `json:"who_may_release,omitempty" enums:"anyone,people"`
	ReleasedOnly  *bool   `json:"released_only,omitempty"`
	OwnSchema     *bool   `json:"own_schema,omitempty"`
}

// Loosens reports whether r takes off a rule e has.
func (e *Environment) Loosens(r EnvironmentRules) bool {
	return (r.WhoMayRelease != nil && *r.WhoMayRelease == releasepolicy.Anyone && e.WhoMayRelease != releasepolicy.Anyone) ||
		(r.ReleasedOnly != nil && !*r.ReleasedOnly && e.ReleasedOnly)
}

// EnvironmentStore keeps an application's environments and variables
// (#2696).
type EnvironmentStore interface {
	// AddEnvironment inserts e after the environment named after, "" for
	// first.
	AddEnvironment(ctx context.Context, applicationID string, e Environment, after string) error
	// RemoveEnvironment removes an environment and its variables.
	RemoveEnvironment(ctx context.Context, applicationID, name string) error
	// SetEnvironmentRelease makes the environment m names run m.Number,
	// failing with ErrStale when it no longer runs m.Expect. Setting the last
	// environment's release makes it current and holds its pins.
	SetEnvironmentRelease(ctx context.Context, applicationID string, m Move) error
	// LastRollback is the release the environment was moved back to, when that
	// was the last move made there with a promotion or a rollback, else 0.
	LastRollback(ctx context.Context, applicationID, name string) (int, error)
	// SetEnvironmentRules changes who may release into it and what it runs.
	SetEnvironmentRules(ctx context.Context, applicationID, name string, r EnvironmentRules, by string) error
	// SetEnvironmentSchema makes the environment run in held's schema and
	// stores held's run role (#3151).
	SetEnvironmentSchema(ctx context.Context, applicationID, name string, held HeldSchema, by string) error
	Variables(ctx context.Context, applicationID string) ([]Variable, error)
	// SaveVariable gives one variable its values, all or nothing (#3376).
	SaveVariable(ctx context.Context, applicationID string, c VariableChange) error
}

// Part is one member of an application.
type Part struct {
	Kind string `json:"kind" example:"script"`
	// ID is the script's id, the asset's id, or the webhook source's name.
	ID      string    `json:"id" example:"5b0c..."`
	AddedBy string    `json:"added_by" example:"jane@example.com"`
	AddedAt time.Time `json:"added_at"`
	// ReleaseMode is a site environment part's (#2679): linked, served as a
	// front end of the application and moved only by promote and rollback,
	// or coupled, moved one step by every application release and returned
	// by every rollback. "" for every other kind.
	ReleaseMode string `json:"release_mode,omitempty" example:"linked"`
}

// The release modes a site environment part takes (#2679).
const (
	ModeLinked  = "linked"
	ModeCoupled = "coupled"
)

// ValidMode reports whether mode is a site part's release mode.
func ValidMode(mode string) bool { return mode == ModeLinked || mode == ModeCoupled }

// Pin is the version a release holds a script or an asset at.
type Pin struct {
	Kind    string `json:"kind" example:"script"`
	PartID  string `json:"part_id" example:"5b0c..."`
	Version int    `json:"version" example:"4"`
}

// PinChange is a part whose pinned version a release moved. From is 0 for a
// part the previous release did not pin; To is 0 for one this release does
// not.
type PinChange struct {
	Kind   string `json:"kind"`
	PartID string `json:"part_id"`
	From   int    `json:"from"`
	To     int    `json:"to"`
}

// Changes is what a release did.
type Changes struct {
	Parts []PinChange `json:"parts"`
	// Applied and Reverted are the migration versions the release applied or
	// reverted, in the order it ran them.
	Applied  []int `json:"applied"`
	Reverted []int `json:"reverted"`
	// MigrationsKept says why a rollback left migrations applied: a
	// migration between the two releases has no down migration.
	MigrationsKept string `json:"migrations_kept,omitempty"`
	// Findings are what the application's diagram found at the release that
	// did not refuse it (#2540).
	Findings []string `json:"findings,omitempty"`
	// Forced is each site part an administrator released over though its
	// release does not work with the contract (#2679).
	Forced []string `json:"forced,omitempty"`
	// DecidedBy is how a person let an agent's move go ahead (#2968):
	// elicitation (asked in the agent's client) or approval (a request
	// approved in the portal); empty when no person's decision was needed.
	DecidedBy string `json:"decided_by,omitempty"`
}

// Release is one release row and its pins.
type Release struct {
	Number int    `json:"number" example:"3"`
	Action string `json:"action" example:"release"`
	// MigrationVersion is the highest migration the release holds applied.
	MigrationVersion int `json:"migration_version" example:"7"`
	// Restored is the release a rollback restored the pins of.
	Restored  int       `json:"restored,omitempty" example:"2"`
	Changes   Changes   `json:"changes"`
	Note      string    `json:"note,omitempty"`
	CreatedBy string    `json:"created_by" example:"admin@example.com"`
	CreatedAt time.Time `json:"created_at"`
	Pins      []Pin     `json:"pins"`
}

// Normalize makes what a release did not change empty lists.
func (c *Changes) Normalize() {
	if c.Parts == nil {
		c.Parts = []PinChange{}
	}
	if c.Applied == nil {
		c.Applied = []int{}
	}
	if c.Reverted == nil {
		c.Reverted = []int{}
	}
}

// PinOf is the version the release pins the part at, 0 for none.
func (r *Release) PinOf(kind, id string) int {
	if r == nil {
		return 0
	}
	for _, p := range r.Pins {
		if p.Kind == kind && p.PartID == id {
			return p.Version
		}
	}
	return 0
}

// Diff is the pins that move from prev to next, in next's order and then
// prev's pins that next drops.
func Diff(prev, next []Pin) []PinChange {
	before := make(map[[2]string]int, len(prev))
	for _, p := range prev {
		before[[2]string{p.Kind, p.PartID}] = p.Version
	}
	out := []PinChange{}
	seen := make(map[[2]string]bool, len(next))
	for _, p := range next {
		k := [2]string{p.Kind, p.PartID}
		seen[k] = true
		if before[k] != p.Version {
			out = append(out, PinChange{Kind: p.Kind, PartID: p.PartID, From: before[k], To: p.Version})
		}
	}
	for _, p := range prev {
		if !seen[[2]string{p.Kind, p.PartID}] {
			out = append(out, PinChange{Kind: p.Kind, PartID: p.PartID, From: p.Version})
		}
	}
	return out
}

// nameRE is what an application's name may be: a lowercase slug.
var nameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// MaxDescription bounds the description.
const MaxDescription = 2000

// MaxNote bounds a release's note, in characters, and MaxContract the contract
// version an application declares.
const (
	MaxNote     = 2000
	MaxContract = 9999
)

// CheckContract refuses a contract version outside of 0, for none, to
// MaxContract.
func CheckContract(version int) error {
	if version < 0 || version > MaxContract {
		return refused("the contract version is a whole number from 1 to %d, or 0 for none", MaxContract)
	}
	return nil
}

// CheckNewName refuses a name an application cannot be given, created or
// renamed (#2875): one that is not a lowercase slug, and one holding "--",
// which is <site>--<env>, a site environment's address on the pages domain
// (#2604) that an application holding the name would take over.
func CheckNewName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("name %q: a lowercase letter, then lowercase letters, digits and hyphens, at most 63", name)
	}
	if strings.Contains(name, "--") {
		return fmt.Errorf("name %q: \"--\" is kept for site environment addresses; use single hyphens", name)
	}
	return nil
}

// Validate checks the record's own fields.
func (a *Application) Validate() error {
	if !nameRE.MatchString(a.Name) {
		return fmt.Errorf("name %q: a lowercase letter, then lowercase letters, digits and hyphens, at most 63", a.Name)
	}
	if n := utf8.RuneCountInString(a.Description); n > MaxDescription {
		return fmt.Errorf("the description has %d characters; at most %d are kept", n, MaxDescription)
	}
	if (a.Connection == "") != (a.Schema == "") {
		return errors.New("connection and schema are named together, or neither")
	}
	if a.OwnerEmail == "" {
		return errors.New("an application needs an owner with an email")
	}
	for _, p := range a.Parts {
		if !ValidKind(p.Kind) {
			return fmt.Errorf("part %s: kind %q is not one of %v", p.ID, p.Kind, Kinds)
		}
	}
	return nil
}

// ValidKind reports whether kind names a kind of part.
func ValidKind(kind string) bool {
	return kind == KindScript || kind == KindAsset || kind == KindSource || kind == KindSchema || kind == KindSite
}

// SchemaPartID is the id the schema part goes by: "<connection>/<schema>".
func SchemaPartID(connection, schema string) string { return connection + "/" + schema }

// ParseSchemaPartID reads a schema part's id: "<connection>/<schema>", or
// the schema alone, which leaves connection empty for the caller to choose.
func ParseSchemaPartID(id string) (connection, schema string) {
	id = strings.TrimSpace(id)
	if c, s, ok := strings.Cut(id, "/"); ok {
		return strings.TrimSpace(c), strings.TrimSpace(s)
	}
	return "", id
}

// ParseSitePartID reads a site part's id: "<site>/<environment>".
func ParseSitePartID(id string) (siteName, environment string, ok bool) {
	siteName, environment, ok = strings.Cut(strings.TrimSpace(id), sitePartSep)
	return siteName, environment, ok && siteName != "" && environment != ""
}

// sitePartSep separates a site part id's site from its environment.
const sitePartSep = "/"

// SitePartID is a site part's id, the form ParseSitePartID reads.
func SitePartID(siteName, environment string) string { return siteName + sitePartSep + environment }

// SiteEnvironment is one environment of a site, as the search for parts to
// add lists it (#2613).
type SiteEnvironment struct {
	Site        string
	Environment string
	Owner       string
	UpdatedAt   time.Time
}

// HeldSchema is a schema an application takes on: where it is, the
// migration version it had applied, who added it, and the run role its
// scripts' statements log in as, with the role's password sealed.
type HeldSchema struct {
	Connection     string
	Schema         string
	AdoptedVersion int
	AddedBy        string
	Role           string
	SealedPassword string
}

// RunRole is an application's run role as stored: the role, and its
// password sealed.
type RunRole struct {
	ApplicationID  string
	Connection     string
	Schema         string
	Role           string
	SealedPassword string
}

// ErrNoRunRole is an application holding no run role.
var ErrNoRunRole = errors.New("the application has no run role")

// Actor is who acts on an application. Subject and Roles are the session's
// identity and authority, which a part an import writes runs under: they
// come from the caller's own session, MCP or portal alike.
type Actor struct {
	Email   string
	Admin   bool
	Subject string
	Roles   []string
	// Agent is true for a call an agent made: every manage_application call,
	// and a request a tool call made to the platform's own API (selfcall.ByTool:
	// the platform-admin connection, a managed script's self-call). An agent's
	// move into an environment only people release into is refused (#2709).
	Agent bool
	// Run is true for a call a managed script's run made. An automation never
	// releases on its owner's behalf (#3753).
	Run bool
	// Decided is the key of the move the person accepted in their client
	// (#2968), "" for none: the agent's move with that key goes ahead.
	Decided string
}

// MayEdit reports whether the actor edits the application's record and
// parts: its owner or an administrator.
func (a *Application) MayEdit(actor Actor) bool {
	return actor.Admin || (actor.Email != "" && actor.Email == a.OwnerEmail)
}

// Recorded is a release to record: the row, its pins, and the current
// release it was decided against.
type Recorded struct {
	Release Release
	// After is the release the environment ran when the release was decided;
	// the record fails with ErrStale when another release moved it.
	After int
	// Environment is where the release lands, "" for the last (#2696).
	Environment string
}

// Store keeps applications, their parts and their releases.
type Store interface {
	Create(ctx context.Context, a *Application) error
	Get(ctx context.Context, id string) (*Application, error)
	GetByName(ctx context.Context, name string) (*Application, error)
	// List is every application, by name.
	List(ctx context.Context) ([]Application, error)
	// Page is limit applications by name from offset on, and how many there
	// are in all.
	Page(ctx context.Context, limit, offset int) (apps []Application, total int, err error)
	// Update writes the description and owner.
	Update(ctx context.Context, a *Application) error
	// SetContract writes the contract version alone.
	SetContract(ctx context.Context, applicationID string, version int, by string) error
	// Delete removes the application, its parts and releases, and clears the
	// released version its parts were held at.
	Delete(ctx context.Context, id string) error
	AddPart(ctx context.Context, applicationID string, p Part) error
	// SetPartMode changes a site environment part's release mode (#2679).
	SetPartMode(ctx context.Context, applicationID, id, mode string) error
	// RemovePart removes the part and clears the released version it was
	// held at.
	RemovePart(ctx context.Context, applicationID, kind, id string) error
	// Owning is the application a part belongs to, ErrNotFound for none.
	Owning(ctx context.Context, kind, id string) (*Application, error)
	// SetSchema makes the application hold a schema and stores its run role,
	// in one transaction: ErrSchemaHeld when another application holds it.
	SetSchema(ctx context.Context, applicationID string, h HeldSchema) error
	// SetRunRole stores the run role of the schema the application holds.
	SetRunRole(ctx context.Context, applicationID string, h HeldSchema) error
	// ClearSchema takes the schema and its run role off the application.
	ClearSchema(ctx context.Context, applicationID string) error
	// Holding is the application holding schema on connection, ErrNotFound
	// for none.
	Holding(ctx context.Context, connection, schema string) (*Application, error)
	// RunRoleOf is the run role of the application's own schema,
	// ErrNoRunRole for none.
	RunRoleOf(ctx context.Context, applicationID string) (*RunRole, error)
	// RunRoleIn is the run role of the schema environment env ("" for the
	// last) runs in (#2709), ErrNoRunRole for none.
	RunRoleIn(ctx context.Context, applicationID, env string) (*RunRole, error)
	Releases(ctx context.Context, applicationID string) ([]Release, error)
	Release(ctx context.Context, applicationID string, number int) (*Release, error)
	// Record writes a release and its pins, makes it current, and holds each
	// pinned part at its version, in one transaction.
	Record(ctx context.Context, applicationID string, r Recorded) (*Release, error)
}

var (
	envNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	varNameRE = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
)

// MaxVariableValue is the most characters a variable's value holds.
const MaxVariableValue = 8 << 10

// CheckEnvironment refuses an environment name the store would not hold.
func CheckEnvironment(e Environment) error {
	if !envNameRE.MatchString(e.Name) {
		return fmt.Errorf("environment %q: a lowercase letter, then lowercase letters, digits and hyphens, at most 32", e.Name)
	}
	if e.WhoMayRelease == "" {
		return nil
	}
	return releasepolicy.Check(e.WhoMayRelease)
}

// CheckVariable refuses a variable the store would not hold.
func CheckVariable(v Variable) error {
	if !varNameRE.MatchString(v.Name) {
		return fmt.Errorf("variable %q: an uppercase letter or underscore, then uppercase letters, digits and underscores, at most 64", v.Name)
	}
	if n := utf8.RuneCountInString(v.Value); n > MaxVariableValue {
		return fmt.Errorf("the value of %s has %d characters; at most %d are kept", v.Name, n, MaxVariableValue)
	}
	return nil
}
