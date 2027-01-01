// Package appsvc is what a person does to an application (#2411), the one
// implementation the manage_application tool and the portal routes share:
// create it, edit its record and parts, release it, roll it back, and read
// where it stands. It holds the rules: everyone signed in reads an
// application; its owner and administrators edit it; a part is added by
// someone who owns that part (a webhook source, which only administrators
// manage, by an administrator). A release changes the code behind a public
// endpoint and runs migrations on the target database, so releasing,
// promoting and rolling back are for administrators, but for the first
// environment of an application that has two or more: its owner releases into
// that one and rolls it back (#3753, application.MayChange).
package appsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appcandidates"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/internal/application/appgate"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/appoutbox"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/scriptparts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Scripts reads scripts and their versions.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Assets reads portal assets.
type Assets interface {
	Get(ctx context.Context, id string) (*portaldomain.Asset, error)
}

// Sources reports whether a webhook source exists.
type Sources interface {
	Exists(ctx context.Context, name string) (bool, error)
}

// Schema is what a release does to the application's schema.
type Schema interface {
	State(ctx context.Context, connection, schema string) (*appschema.State, error)
	// StateIn, ApplyIn, RollbackIn and Baseline act on the schema an
	// environment runs in with the application's migrations (#2709).
	StateIn(ctx context.Context, at appschema.Target) (*appschema.State, error)
	ApplyIn(ctx context.Context, at appschema.Target, actor string, upTo int) (*appschema.Applied, error)
	RollbackIn(ctx context.Context, at appschema.Target, actor string, back appschema.Back) (*appschema.Reverted, error)
	Baseline(ctx context.Context, at appschema.Target, actor string, upTo int) error
	// Digest names the text of the source's migrations through version upTo.
	Digest(ctx context.Context, at appschema.Target, upTo int) (string, error)
}

// Service is the application operations.
type Service struct {
	// Moves lets one move of an application run at a time (#3584); nil is a
	// test of one caller.
	Moves application.MoveLock
	// MoveApprovals reads and files a person's decision on an agent's move
	// into an environment only people release into (#2968); nil refuses the
	// move.
	MoveApprovals MoveApprovals
	// Identity sets and reads application environments' own identity
	// providers and their sessions (#2878); nil refuses both.
	Identity      IdentityManager
	Store         application.Store
	Scripts       Scripts
	Assets        Assets
	AssetVersions portaldomain.VersionReader
	Sources       Sources
	Schema        Schema
	// Preparer prepares an application for environments of their own
	// (#2709); nil refuses Prepare and counts nothing before an
	// environment is added.
	Preparer Preparer
	// HasConnection reports whether an application database connection
	// (kind appdb) is named so, one another replica saved a moment ago
	// included (#2662); nil checks nothing.
	HasConnection func(ctx context.Context, name string) bool
	// Schedules, Activity and Lister describe parts and list the ones that
	// may be added (#2527); nil leaves out what each reads.
	Schedules Schedules
	Activity  SourceActivity
	Lister    appcandidates.CandidateLister
	// Webhooks reads the webhook sources each script runs for (#2434); nil
	// reads none.
	Webhooks Webhooks
	// Roles and Sealer create an application's run role when its schema is
	// added and keep its password sealed (#2539); without both no schema is
	// added. Reach lists the application database connections an actor may
	// hold a schema on; Members reports whether a role is a member of
	// another on a connection. Nil leaves out what each answers.
	Roles   Roles
	Sealer  Sealer
	Reach   func(ctx context.Context, actor application.Actor) ([]string, error)
	Members func(ctx context.Context, connection, member, role string) bool
	// Diagrams is what an application's diagram reads besides the stores
	// above (#2540).
	Diagrams DiagramDeps
	// Sites reads a site part and points its environment at a release
	// (#2518); nil adds no site.
	Sites Sites
	// Contracts reads what a site part serves and the contract a release
	// declares (#2679); nil checks no contract.
	Contracts ContractSites
	// Environments keeps the applications' environments and variables
	// (#2696); nil refuses every environment operation.
	Environments application.EnvironmentStore
	// RunningJob names a run of one of the application's scripts running
	// in environment env, last when env is its last environment, "" for
	// none (#3151); nil checks nothing.
	RunningJob func(ctx context.Context, applicationID, env string) (string, error)
	// Outboxes reads and enables the application's postgres outbox sources
	// waiting for their table (#3152); nil reads none.
	Outboxes appoutbox.Store
	// Counts keeps every application's counts for the lists (#3583); nil
	// keeps them in memory.
	Counts   applisting.Store
	counting sync.Once
	board    *applisting.Board
}

// Webhooks reads webhook handlers (scriptevents.PostgresStore).
type Webhooks interface {
	Handlers(ctx context.Context, filter scriptevents.HandlerFilter) ([]scriptevents.Handler, error)
}

// Sites is what an application does with its site parts.
type Sites interface {
	// EnvironmentOwner is the owner of the site holding the environment.
	EnvironmentOwner(ctx context.Context, site, environment string) (string, error)
	// StepRelease is the release an application release pins a site
	// environment at: what the environment before it serves, the newest
	// release for dev (#2617).
	StepRelease(ctx context.Context, site, environment string) (int, error)
	ReleaseExists(ctx context.Context, site string, number int) bool
	ApplyPin(ctx context.Context, actorEmail, site, environment string, number int) error
	// MayPin refuses a move of a site's environment to a release that the
	// actor, not an administrator, could not make on the site itself (#3753).
	MayPin(ctx context.Context, actor application.Actor, site, environment string, number int) error
	// SiteEnvironments is every environment of every site (#2613).
	SiteEnvironments(ctx context.Context) ([]application.SiteEnvironment, error)
}

// RefusedError is an operation refused for a reason the caller can act on.
type RefusedError = application.RefusedError

// The words a pin's failure is written with.
const (
	siteLabel = "site "
	labelSep  = ": "
)

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Find reads an application by id or name.
func (s *Service) Find(ctx context.Context, ref string) (*application.Application, error) {
	if strings.HasPrefix(ref, "app_") {
		return s.Store.Get(ctx, ref)
	}
	return s.Store.GetByName(ctx, ref)
}

// Create makes an application owned by the actor.
func (s *Service) Create(ctx context.Context, actor application.Actor, a application.Application) (*application.Application, error) {
	if actor.Email == "" {
		return nil, refused("an application belongs to a person: sign in with an account that has an email")
	}
	a.ID, a.CurrentRelease, a.Parts = "", 0, nil
	a.OwnerEmail, a.CreatedBy = actor.Email, actor.Email
	if err := a.Validate(); err != nil {
		return nil, &RefusedError{Msg: err.Error()}
	}
	if err := application.CheckEnvironments(a.Environments); err != nil {
		return nil, err
	}
	if err := application.CheckNewName(a.Name); err != nil {
		return nil, &RefusedError{Msg: err.Error()}
	}
	if a.Connection != "" && s.HasConnection != nil && !s.HasConnection(ctx, a.Connection) {
		// Stored, a mistyped name surfaced only later, as a problem on the
		// application's page (#2491).
		return nil, refused("connection %q is not an application database connection (kind appdb) on this deployment; "+
			"name one, or leave connection and schema empty for an application with no database", a.Connection)
	}
	// A schema named at create is added as add_part adds one (#2539): the
	// application is created, then takes the schema on, and is not kept
	// when the schema is refused.
	connection, schema := a.Connection, a.Schema
	a.Connection, a.Schema = "", ""
	if err := s.Store.Create(ctx, &a); err != nil {
		return nil, err
	}
	if schema == "" {
		return &a, nil
	}
	held, err := s.addSchema(ctx, actor, &a, application.SchemaPartID(connection, schema))
	if err != nil {
		if delErr := s.Store.Delete(context.WithoutCancel(ctx), a.ID); delErr != nil {
			return nil, fmt.Errorf("the application the schema was refused for was not removed (%w): %w", delErr, err)
		}
		return nil, err
	}
	return held, nil
}

// Update writes the description, when one is given, and, for an
// administrator, the owner. A nil description leaves it as it is: an update
// that moves the owner alone never empties it.
func (s *Service) Update(ctx context.Context, actor application.Actor, ref string, description *string, owner string) (*application.Application, error) {
	a, err := s.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	if description != nil {
		a.Description = *description
	}
	if owner != "" && owner != a.OwnerEmail {
		if !actor.Admin {
			return nil, fmt.Errorf("an administrator moves an application to another owner: %w", application.ErrNotAllowed)
		}
		a.OwnerEmail = owner
	}
	if err := a.Validate(); err != nil {
		return nil, &RefusedError{Msg: err.Error()}
	}
	a.ChangedBy = actor.Email
	if err := s.Store.Update(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Delete removes an application; its parts stay and run their newest
// versions again.
func (s *Service) Delete(ctx context.Context, actor application.Actor, ref string) error {
	a, err := s.editable(ctx, actor, ref)
	if err != nil {
		return err
	}
	ctx, done, err := s.held(ctx, &a)
	if err != nil {
		return err
	}
	defer done()
	if err := approvedLast(actor, a); err != nil {
		return err
	}
	// Deleting a released application puts each pinned part's newest version
	// live, which is what a release does.
	if a.CurrentRelease > 0 && !actor.Admin {
		return fmt.Errorf("deleting a released application changes what it serves, which is for administrators: %w", application.ErrNotAllowed)
	}
	// Its run role goes with it; the schema and its data stay (#2539).
	if a.Schema != "" && s.Roles != nil {
		if err := s.Roles.DropRunRole(ctx, a.Connection, a.Schema); err != nil {
			return fmt.Errorf("dropping the application's run role: %w", err)
		}
	}
	return s.Store.Delete(ctx, a.ID)
}

func (s *Service) editable(ctx context.Context, actor application.Actor, ref string) (*application.Application, error) {
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !a.MayEdit(actor) {
		return nil, fmt.Errorf("application %q is edited by its owner and administrators: %w", a.Name, application.ErrNotAllowed)
	}
	return a, nil
}

// AddPart adds a part the actor owns; a site part is linked.
func (s *Service) AddPart(ctx context.Context, actor application.Actor, ref, kind, id string) (*application.Application, error) {
	return s.AddPartMode(ctx, actor, ref, application.Part{Kind: kind, ID: id})
}

// AddPartMode adds a part the actor owns, a site part with the release mode
// asked for, linked when none is (#2679).
func (s *Service) AddPartMode(ctx context.Context, actor application.Actor, ref string, p application.Part) (*application.Application, error) {
	kind, id := p.Kind, p.ID
	a, err := s.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	mode, err := application.PartMode(kind, p.ReleaseMode)
	if err != nil {
		return nil, err
	}
	if kind == application.KindSchema {
		ctx, done, err := s.held(ctx, &a)
		if err != nil {
			return nil, err
		}
		defer done()
		return s.addSchema(ctx, actor, a, id)
	}
	id = application.CurrentSitePart(kind, id)
	if kind == application.KindSite {
		if err := application.SiteCalls(a, id); err != nil {
			return nil, err
		}
	}
	if err := s.mayAdd(ctx, actor, kind, id); err != nil {
		return nil, err
	}
	if kind == application.KindScript {
		if err := s.staysInside(ctx, a, id); err != nil {
			return nil, err
		}
	}
	if err := s.Store.AddPart(ctx, a.ID, application.Part{Kind: kind, ID: id, AddedBy: actor.Email, ReleaseMode: mode}); err != nil {
		if errors.Is(err, application.ErrPartTaken) {
			return nil, s.taken(ctx, kind, id)
		}
		return nil, err
	}
	return s.Store.Get(ctx, a.ID)
}

// taken names the application holding a part.
func (s *Service) taken(ctx context.Context, kind, id string) error {
	if other, err := s.Store.Owning(ctx, kind, id); err == nil {
		return fmt.Errorf("part %s %s belongs to application %q: %w", kind, id, other.Name, application.ErrPartTaken)
	}
	return application.ErrPartTaken
}

// errNoNewAssets refuses an asset as a new part, through every door: the tool,
// the portal and an import (#3367). An asset that is a part already stays one.
var errNoNewAssets = refused("an asset can no longer be added to an application; pages belong in a site, " +
	"whose environments are added as parts. Assets that are parts already keep working")

// mayAdd checks that the part exists and that the actor owns it.
func (s *Service) mayAdd(ctx context.Context, actor application.Actor, kind, id string) error {
	switch kind {
	case application.KindScript:
		return s.mayAddScript(ctx, actor, id)
	case application.KindAsset:
		return errNoNewAssets
	case application.KindSource:
		return s.mayAddSource(ctx, actor, id)
	case application.KindSite:
		return s.mayAddSite(ctx, actor, id)
	}
	return nil
}

func (s *Service) mayAddSite(ctx context.Context, actor application.Actor, id string) error {
	name, env, ok := application.ParseSitePartID(id)
	if !ok {
		return refused("site part %q: \"<site>/<environment>\"", id)
	}
	if s.Sites == nil {
		return refused("this deployment has no sites")
	}
	owner, err := s.Sites.EnvironmentOwner(ctx, name, env)
	if owner != "" && !actor.Admin && !strings.EqualFold(owner, actor.Email) {
		return fmt.Errorf("site %q is added to an application by its owner or an administrator: %w", name, application.ErrNotAllowed)
	}
	if err != nil {
		return refused("site part %q: %s", id, err.Error())
	}
	return nil
}

// applySitePins points each site part's environment at the release pins
// hold. An administrator's release or rollback, or one an administrator
// approved, stands in for the environment's own approval; an owner's was
// checked by mayPin. again is how a person points a site that failed at its
// release.
func (s *Service) applySitePins(ctx context.Context, actor application.Actor, pins []application.Pin, again string) error {
	for _, p := range pins {
		if p.Kind != application.KindSite || s.Sites == nil {
			continue
		}
		name, env, ok := application.ParseSitePartID(p.PartID)
		if !ok {
			continue
		}
		if err := s.Sites.ApplyPin(ctx, actor.Email, name, env, p.Version); err != nil {
			return &application.SiteLeftError{PartID: p.PartID, Release: p.Version, Again: again, Err: err}
		}
	}
	return nil
}

func (s *Service) mayAddScript(ctx context.Context, actor application.Actor, id string) error {
	sc, err := s.script(ctx, id)
	if err != nil {
		return err
	}
	if !actor.Admin && !sc.OwnedBy(actor.Email) {
		return fmt.Errorf("script %q is added to an application by its owner or an administrator: %w", sc.Name, application.ErrNotAllowed)
	}
	return nil
}

func (s *Service) mayAddSource(ctx context.Context, actor application.Actor, name string) error {
	if !actor.Admin {
		return fmt.Errorf("webhook sources are managed by administrators, who add them to an application: %w", application.ErrNotAllowed)
	}
	if s.Sources == nil {
		return refused("this deployment has no webhook sources")
	}
	ok, err := s.Sources.Exists(ctx, name)
	if err != nil {
		return fmt.Errorf("reading webhook source %q: %w", name, err)
	}
	if !ok {
		return refused("no webhook source named %q", name)
	}
	return nil
}

func (s *Service) script(ctx context.Context, id string) (*script.Script, error) {
	if _, err := uuid.Parse(id); err != nil || s.Scripts == nil {
		return nil, refused("no script with id %q", id)
	}
	sc, err := s.Scripts.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading script %s: %w", id, err)
	}
	if sc == nil {
		return nil, refused("no script with id %q", id)
	}
	return sc, nil
}

func (s *Service) asset(ctx context.Context, id string) (*portaldomain.Asset, error) {
	if s.Assets == nil {
		return nil, refused("no asset with id %q", id)
	}
	as, err := s.Assets.Get(ctx, id)
	if err != nil || as == nil || as.DeletedAt != nil {
		return nil, refused("no asset with id %q", id)
	}
	return as, nil
}

// RemovePart removes a part; it runs or serves its newest version again.
func (s *Service) RemovePart(ctx context.Context, actor application.Actor, ref, kind, id string) (*application.Application, error) {
	a, err := s.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	ctx, done, err := s.held(ctx, &a)
	if err != nil {
		return nil, err
	}
	defer done()
	if err := s.mayTakeOut(ctx, actor, a, kind, id); err != nil {
		return nil, err
	}
	if kind == application.KindSchema {
		return s.removeSchema(ctx, a, id)
	}
	if err := s.Store.RemovePart(ctx, a.ID, kind, id); err != nil {
		return nil, err
	}
	return s.Store.Get(ctx, a.ID)
}

// mayTakeOut refuses taking out a part to one who may not change what is live.
// Removing a part the current release pins puts its newest version live, which
// is what a release does.
func (s *Service) mayTakeOut(ctx context.Context, actor application.Actor, a *application.Application, kind, id string) error {
	if err := approvedLast(actor, a); err != nil {
		return err
	}
	if actor.Admin || a.CurrentRelease == 0 {
		return nil
	}
	cur, err := s.Store.Release(ctx, a.ID, a.CurrentRelease)
	if err != nil {
		return err
	}
	if cur.PinOf(kind, id) > 0 || kind == application.KindSchema {
		return fmt.Errorf("removing a part the current release pins changes what the application serves, "+
			"which is for administrators: %w", application.ErrNotAllowed)
	}
	return nil
}

// Status is where an application stands: its record, its current release,
// and what a release now would change.
type Status struct {
	Application *application.Application `json:"application"`
	Current     *application.Release     `json:"current_release"`
	// Pending is the parts whose newest version differs from the current
	// release's pin.
	Pending []application.PinChange `json:"pending"`
	// Migrations is where the schema's migrations stand; nil for an
	// application with no schema.
	Migrations *appschema.State `json:"migrations,omitempty"`
	// Schema is the schema part (#2539): its migration version, the one the
	// current release recorded, and its run role; nil for none.
	Schema *SchemaView `json:"schema,omitempty"`
	// Problems are parts a release would refuse (deleted, or unreadable),
	// and what the application's diagram finds (#2540).
	Problems []string `json:"problems"`
	// Findings are the diagram's findings, each saying whether a release
	// refuses it.
	Findings []appdiagram.Finding `json:"findings"`
	// SiteParts is each site part's mode, what it serves, where a release
	// would move it and whether it works with the contract (#2679).
	SiteParts []SitePartView `json:"site_parts"`
	// ScriptParts is each script part, its pins and its handlers (#2983).
	ScriptParts []scriptparts.View `json:"script_parts"`
	// Prepare is how many of the application's files name its schema or
	// roles (#2709), which refuses a new environment until prepare saves
	// their change; nil for an application holding no schema.
	Prepare *appprepare.Counts `json:"prepare,omitempty"`
}

// StatusOf reads where an application stands.
func (s *Service) StatusOf(ctx context.Context, ref string) (*Status, error) {
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	st := &Status{Application: a, Pending: []application.PinChange{}, Problems: []string{}}
	if a.CurrentRelease > 0 {
		if st.Current, err = s.Store.Release(ctx, a.ID, a.CurrentRelease); err != nil {
			return nil, err
		}
	}
	// Each part of the status is read on its own, all of them together: an
	// application with many parts takes the longest of them, not their sum
	// (#3583).
	var (
		reads        sync.WaitGroup
		pins         []application.Pin
		schemaBroken string
	)
	reads.Go(func() {
		var unpinned []pinProblem
		pins, unpinned = s.newestPins(ctx, a, nil)
		st.Problems = problemTexts(unpinned)
	})
	reads.Go(func() { st.Migrations, schemaBroken = s.migrationState(ctx, a) })
	reads.Go(func() { st.Schema = s.SchemaOf(ctx, a, st.Current) })
	reads.Go(func() { st.Prepare = s.toPrepare(ctx, a) })
	reads.Go(func() { st.Findings = s.findings(ctx, a) })
	reads.Go(func() { st.SiteParts = s.sitePartViews(ctx, a) })
	reads.Go(func() {
		st.ScriptParts = scriptparts.Views(ctx, a, scriptparts.Deps{
			Release: s.Store.Release, Script: s.script,
			Schedules: s.Schedules, Bindings: s.Diagrams.Bindings, EventSources: s.eventSources,
		})
	})
	reads.Wait()
	var prev []application.Pin
	if st.Current != nil {
		prev = st.Current.Pins
	}
	st.Pending = application.Diff(application.WithoutSites(prev, application.Unmoved(a, nil)), pins)
	if schemaBroken != "" {
		st.Problems = append(st.Problems, schemaBroken)
	}
	if st.Findings == nil {
		st.Findings = []appdiagram.Finding{}
	}
	st.Problems = append(st.Problems, appdiagram.Problems(&appdiagram.Diagram{Findings: st.Findings})...)
	return st, nil
}

// migrationState is where the last environment's schema stands, or why it
// could not be read; nil and "" for an application without one.
func (s *Service) migrationState(ctx context.Context, a *application.Application) (state *appschema.State, problem string) {
	if a.Schema == "" || s.Schema == nil {
		return nil, ""
	}
	state, err := s.Schema.State(ctx, a.Connection, a.Schema)
	if err != nil {
		return nil, "schema " + a.Connection + "/" + a.Schema + labelSep + err.Error()
	}
	return state, ""
}

// toPrepare is how much has to change before the application takes another
// environment, nil when nothing asks.
func (s *Service) toPrepare(ctx context.Context, a *application.Application) *appprepare.Counts {
	if a.Schema == "" || s.Preparer == nil {
		return nil
	}
	c, err := s.Preparer.Named(ctx, a)
	if err != nil {
		return nil
	}
	return &c
}

// newestPins pins each part a release moves at its newest version, naming
// the parts that cannot be pinned: a linked site part only when named moves
// it (#2679).
//
// A site part calling a later environment than the first is pinned at the
// site release the part of the same site calling the first environment is
// (#2709): what the first environment runs with this release is what a
// promote moves the later one to, and what a rollback to it returns. Only a
// site with no part calling the first environment is pinned one step on.
func (s *Service) newestPins(ctx context.Context, a *application.Application, named map[string]bool) (pins []application.Pin, problems []pinProblem) {
	pins = []application.Pin{}
	land, _ := application.Landing(a)
	later := []application.Part{}
	add := func(p application.Part) {
		pin, problem := s.newestPin(ctx, p)
		if problem != "" {
			problems = append(problems, pinProblem{part: p, text: problem})
		} else if pin.Version > 0 {
			pins = append(pins, pin)
		}
	}
	for _, p := range a.Parts {
		switch {
		case !application.Moves(p, named):
		case application.CallsLater(p, land):
			later = append(later, p)
		default:
			add(p)
		}
	}
	first := application.PinnedIn(pins, land)
	for _, p := range later {
		name, _, _ := application.ParseSitePartID(p.ID)
		if v, ok := first[name]; ok {
			pins = append(pins, application.Pin{Kind: application.KindSite, PartID: p.ID, Version: v})
			continue
		}
		add(p)
	}
	return pins, problems
}

// newestPin is one part pinned at its newest version, or why it cannot be;
// a webhook source pins nothing.
func (s *Service) newestPin(ctx context.Context, p application.Part) (pin application.Pin, problem string) {
	pin = application.Pin{Kind: p.Kind, PartID: p.ID}
	switch p.Kind {
	case application.KindScript:
		sc, err := s.script(ctx, p.ID)
		if err != nil {
			return pin, "script " + p.ID + labelSep + err.Error()
		}
		pin.Version = sc.Version
	case application.KindAsset:
		as, err := s.asset(ctx, p.ID)
		if err != nil {
			return pin, "asset " + p.ID + labelSep + err.Error()
		}
		pin.Version = as.CurrentVersion
	case application.KindSite:
		name, env, ok := application.ParseSitePartID(p.ID)
		if !ok || s.Sites == nil {
			return pin, siteLabel + p.ID + " cannot be read"
		}
		if _, err := s.Sites.EnvironmentOwner(ctx, name, env); err != nil {
			return pin, siteLabel + p.ID + labelSep + err.Error()
		}
		n, err := s.Sites.StepRelease(ctx, name, env)
		if err != nil {
			return pin, siteLabel + p.ID + labelSep + err.Error()
		}
		if n == 0 {
			return pin, siteLabel + p.ID + " has nothing to pin: " + noStepRelease(env)
		}
		pin.Version = n
	case application.KindSource:
		if s.Sources == nil {
			return pin, ""
		}
		if ok, err := s.Sources.Exists(ctx, p.ID); err != nil || !ok {
			return pin, "webhook source " + p.ID + " no longer exists"
		}
	}
	return pin, ""
}

// noStepRelease says why a site environment part has nothing to pin: the
// environment before it serves no release, or the site has none.
func noStepRelease(env string) string {
	if env == "dev" {
		return "the site has no release; publish one first"
	}
	return "the environment before " + env + " serves no release; promote one to it first"
}

// Release applies the application's pending migrations and pins every script
// and asset part at its newest version. A part that cannot be pinned, or a
// migration that fails, refuses the release and changes nothing.
func (s *Service) Release(ctx context.Context, actor application.Actor, ref, note string) (*application.Release, error) {
	return s.ReleaseAs(ctx, actor, ref, note, application.ActionRelease)
}

// ReleaseAs is Release recorded as action: an import's release is recorded
// as one.
func (s *Service) ReleaseAs(ctx context.Context, actor application.Actor, ref, note, action string) (*application.Release, error) {
	return s.makeRelease(ctx, actor, ref, ReleaseOptions{Note: note, Action: action})
}

// makeRelease is ReleaseAs with the site parts it moves and the contract it
// declares (#2679).
func (s *Service) makeRelease(ctx context.Context, actor application.Actor, ref string, o ReleaseOptions) (*application.Release, error) {
	if n := utf8.RuneCountInString(o.Note); n > application.MaxNote {
		return nil, refused("the note has %d characters; at most %d are kept", n, application.MaxNote)
	}
	o.mayForce = actor.Admin
	var a *application.Application
	ctx, done, err := s.heldFor(ctx, ref, &a, mayRelease(actor, o))
	if err != nil {
		return nil, err
	}
	defer done()
	application.Enter(ctx, application.StepChecking, 0, 0)
	plan, err := s.releasePins(ctx, a, o)
	if err != nil {
		return nil, err
	}
	named, pins := plan.named, plan.pins
	decidedBy, err := s.releaseGate(ctx, actor, a, pins)
	if err != nil {
		return nil, err
	}
	// A part loading one of the application's libraries at a version other
	// than the one this release pins is refused; the other findings are
	// recorded on the release (#2540).
	found := s.findings(ctx, a)
	if err := blocking(found); err != nil {
		return nil, err
	}
	env, running := application.Landing(a)
	prev, err := s.releaseOf(ctx, a, running)
	if err != nil {
		return nil, err
	}
	rel := application.Release{Action: o.Action, Note: o.Note, CreatedBy: actor.Email, Pins: pins}
	rel.Changes.Forced, rel.Changes.DecidedBy = plan.forced, decidedBy
	rel.MigrationVersion = prev.MigrationVersion
	rel.Changes.Applied = []int{}
	if err := s.releaseSchema(ctx, actor, a, &rel); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx) // what it applied is recorded when its caller has gone
	application.Enter(ctx, application.StepSwitching, 0, 0)
	rel.Changes.Parts = application.Diff(application.WithoutSites(prev.Pins, application.Unmoved(a, named)), pins)
	s.servedBefore(ctx, rel.Changes.Parts)
	rel.Changes.Findings = appdiagram.Problems(&appdiagram.Diagram{Findings: found})
	recorded, err := s.recordRelease(ctx, a.ID, application.Recorded{Release: rel, After: running, Environment: env})
	if err != nil {
		return nil, application.Unrecorded(err, rel.Changes.Applied, "were applied")
	}
	if err := s.afterRecord(ctx, actor, a, o.Contract != nil, application.PinsCalling(a, pins, env)); err != nil {
		return nil, err
	}
	return recorded, nil
}

// releaseGate refuses a release that moves a site its actor may not move, and
// asks for a person where only people release: they decide this release, its
// number and the versions it pins, so a save after they were asked is not
// released on their word.
func (s *Service) releaseGate(ctx context.Context, actor application.Actor, a *application.Application, pins []application.Pin) (decidedBy string, err error) {
	if len(a.Environments) == 0 {
		return "", nil
	}
	if err := s.mayPin(ctx, actor, application.PinsCalling(a, pins, a.Environments[0].Name)); err != nil {
		return "", fmt.Errorf("nothing was released: %w", err)
	}
	return s.gate().Pass(ctx, actor, a, &a.Environments[0], Move{Action: MoveRelease, Detail: appgate.PinsDetail(pins)})
}

// afterRecord finishes a recorded release: the contract it declared becomes
// the application's (#2679), and each site part it moves is pointed at its
// pin.
func (s *Service) afterRecord(ctx context.Context, actor application.Actor, a *application.Application, contract bool, pins []application.Pin) error {
	if contract {
		if err := s.Store.SetContract(ctx, a.ID, a.ContractVersion, actor.Email); err != nil {
			return fmt.Errorf("the release was recorded, but its contract %d was not saved: %w", a.ContractVersion, err)
		}
	}
	return s.applySitePins(ctx, actor, pins, "releasing again does")
}

// siteBack is how a person points a site a rollback left where it was.
const siteBack = "rolling back the site itself does (on its page in the portal, or manage_site)"

// promoteAgain is how a person points a site a promotion to env left.
func promoteAgain(release int, env string) string {
	return fmt.Sprintf("promoting release %d again does (in the portal: the menu of %s)", release, env)
}

// releaseSchema applies the application's pending migrations for a release,
// recording what it applied; an application with no schema applies none.
func (s *Service) releaseSchema(ctx context.Context, actor application.Actor, a *application.Application, rel *application.Release) error {
	if a.Schema == "" {
		return nil
	}
	var land *application.Environment
	if len(a.Environments) > 0 {
		land = &a.Environments[0]
	}
	applied, err := s.applyToEnvironment(ctx, appgate.Leave{Actor: actor}, a, land, appschema.AllVersions)
	if err != nil {
		return fmt.Errorf("nothing was released: %w", err)
	}
	rel.Changes.Applied, rel.MigrationVersion = applied.Versions, applied.Head
	return nil
}

// current is the application's current release, an empty one before the
// first.
func (s *Service) current(ctx context.Context, a *application.Application) (*application.Release, error) {
	if a.CurrentRelease == 0 {
		return &application.Release{Pins: []application.Pin{}}, nil
	}
	return s.Store.Release(ctx, a.ID, a.CurrentRelease)
}

// actorName is who a release's migrations are recorded as applied by.
func actorName(actor application.Actor, a *application.Application) string {
	return actor.Email + " (application " + a.Name + ")"
}

// rollbackLast restores the pins of an earlier release of an application that
// is held — back.To, or the release before the current one for 0 — and reverts
// the migrations applied since when each has a down migration; the rollback
// records which it reverted, or why it reverted none, and how a person
// decided it.
func (s *Service) rollbackLast(ctx context.Context, actor application.Actor, a *application.Application, back application.Back, decidedBy string) (*application.Release, error) {
	target, err := s.rollbacks().Target(ctx, a, back.To)
	if err != nil {
		return nil, err
	}
	prev, err := s.current(ctx, a)
	if err != nil {
		return nil, err
	}
	if err := s.pinsReadable(ctx, "rolled back", target.Pins); err != nil {
		return nil, err
	}
	rel := application.Release{
		Action: application.ActionRollback, Restored: target.Number, CreatedBy: actor.Email,
		Pins: target.Pins, MigrationVersion: prev.MigrationVersion,
	}
	rel.Changes.Reverted, rel.Changes.DecidedBy = []int{}, decidedBy
	// A rollback reverts the migrations of a schema only the last
	// environment runs in (#2709); one it shares is left alone. Migrations
	// applied before the schema was added were applied by no release, and no
	// rollback reverts them (#2539).
	reverted, ok, err := s.revertEnvironment(ctx, actor, a, len(a.Environments)-1,
		appschema.Back{To: target.MigrationVersion, Needs: target.MigrationVersion, From: prev.MigrationVersion, Shown: back.Reverts})
	if err != nil {
		return nil, notRolledBack(err)
	}
	if ok {
		rel.Changes.Reverted, rel.Changes.MigrationsKept, rel.MigrationVersion = reverted.Versions, reverted.Kept, reverted.Head
	}
	rel.Changes.Parts = application.Diff(prev.Pins, target.Pins)
	ctx = context.WithoutCancel(ctx) // what it took back is recorded when its caller has gone
	recorded, err := s.recordRelease(ctx, a.ID, application.Recorded{Release: rel, After: a.CurrentRelease})
	if err != nil {
		return nil, application.Unrecorded(err, rel.Changes.Reverted, "were taken back")
	}
	if err := s.applySitePins(ctx, actor, application.PinsCalling(a, application.RollbackSitePins(a, prev, target), application.LastName(a)), siteBack); err != nil {
		return nil, err
	}
	return recorded, nil
}

// pinsReadable refuses pins whose version can no longer be read, for a move
// that would have been done to them.
func (s *Service) pinsReadable(ctx context.Context, done string, pins []application.Pin) error {
	for _, p := range pins {
		if !s.readable(ctx, p) {
			return refused("nothing was %s: %s %s version %d cannot be read", done, p.Kind, p.PartID, p.Version)
		}
	}
	return nil
}

// readable reports whether a pinned version can still be read.
func (s *Service) readable(ctx context.Context, p application.Pin) bool {
	switch p.Kind {
	case application.KindScript:
		if s.Scripts == nil {
			return false
		}
		v, err := s.Scripts.GetVersion(ctx, p.PartID, p.Version)
		return err == nil && v != nil
	case application.KindSite:
		name, _, ok := application.ParseSitePartID(p.PartID)
		return ok && s.Sites != nil && s.Sites.ReleaseExists(ctx, name, p.Version)
	case application.KindAsset:
		if s.AssetVersions == nil {
			return false
		}
		v, err := s.AssetVersions.GetByVersion(ctx, p.PartID, p.Version)
		return err == nil && v != nil
	}
	return true
}

// IdentityManager sets and reads application environments' own identity
// providers and their sessions (#2878): appidentity.Manager.
type IdentityManager interface {
	Set(ctx context.Context, actor application.Actor, ref string, p appidentity.Provider, reason string) (*appidentity.SetResult, error)
	Remove(ctx context.Context, actor application.Actor, ref, env string) error
	Providers(ctx context.Context, actor application.Actor, ref string) ([]appidentity.Provider, error)
	Sessions(ctx context.Context, actor application.Actor, ref, env string) ([]appidentity.Session, error)
	EndSession(ctx context.Context, actor application.Actor, ref, env, id string) (int, error)
	SessionCounts(ctx context.Context, actor application.Actor, ref string) (map[string]int, error)
}
