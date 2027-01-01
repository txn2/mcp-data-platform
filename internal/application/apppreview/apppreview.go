// Package apppreview says what a promotion, a rollback and the next release of
// an application would do, before anyone does it (#3370, #3375). It decides
// nothing of its own: where a move goes, which site moves with it and which
// migration it applies or takes back come from the functions the move uses.
package apppreview

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
)

// Schema says what migrations a move would run.
type Schema interface {
	WouldApply(ctx context.Context, at appschema.Target, upTo int) ([]appschema.Named, error)
	WouldRevert(ctx context.Context, at appschema.Target, back appschema.Back) (*appschema.WouldRevert, error)
}

// Deps is what a preview reads.
type Deps struct {
	Release func(ctx context.Context, applicationID string, number int) (*application.Release, error)
	Schema  Schema
	// Serves is the release a site's environment serves; nil without sites.
	Serves func(ctx context.Context, site, env string) (int, error)
	// Names is the name of each of the automations.
	Names func(ctx context.Context, scriptIDs []string) (map[string]string, error)
	// Next is the number the application's next release gets.
	Next func(ctx context.Context, applicationID string) (int, error)
}

// Change is a part or a site a move takes from one version to another. From is
// 0 for one that is new, To is 0 for one that leaves.
type Change struct {
	Kind string `json:"kind" enums:"script,asset,site" example:"script"`
	ID   string `json:"id" example:"5b0c..."`
	// Name is the automation's name; "" for a page, which is named only to who
	// may open it.
	Name string `json:"name,omitempty" example:"Cancel old orders"`
	From int    `json:"from" example:"10"`
	To   int    `json:"to" example:"11"`
}

// Migrations is what a move does to the schema.
type Migrations struct {
	// Schema is where, "" for an application without tables.
	Schema string            `json:"schema,omitempty" example:"order_system"`
	Apply  []appschema.Named `json:"apply"`
	Revert []appschema.Named `json:"revert"`
	// Others are the ones among Revert that no release taken back applied: the
	// rollback is refused while there are any.
	Others []appschema.Named `json:"others"`
	// Missing are the ones the release to go back to needs and the schema does
	// not have: the rollback is refused while there are any, since it applies
	// none.
	Missing []appschema.Named `json:"missing"`
	// Kept says why a rollback would take no migration back.
	Kept string `json:"kept,omitempty"`
	// SharedWith are the environments that use the same schema, which a
	// rollback leaves as it is.
	SharedWith []string `json:"shared_with,omitempty" example:"prod"`
}

// Move is what a promotion or a rollback would do.
type Move struct {
	Action string `json:"action" enums:"promote,rollback" example:"promote"`
	// Environment is the one that changes, and From the one it follows on a
	// promotion.
	Environment string `json:"environment" example:"prod"`
	From        string `json:"from,omitempty" example:"dev"`
	// Release is the release it would run and Running the one it runs now.
	Release int `json:"release" example:"15"`
	Running int `json:"running" example:"14"`
	// RecordedAs is the release a rollback of the last environment is recorded
	// as, 0 for any other move.
	RecordedAs int        `json:"recorded_as,omitempty" example:"16"`
	Migrations Migrations `json:"migrations"`
	Parts      []Change   `json:"parts"`
	Sites      []Change   `json:"sites"`
	// Same is true when nothing but the number of the release changes.
	Same bool `json:"same"`
}

// Promote is what promoting out of env would do: release, or 0 for the one env
// runs.
func Promote(ctx context.Context, d Deps, a *application.Application, env string, release int) (*Move, error) {
	src, dst, err := application.Promotion(a, env)
	if err != nil {
		return nil, err
	}
	if release == 0 {
		release = src.Release
	}
	rel, running, err := d.both(ctx, a, release, dst.Release)
	if err != nil {
		return nil, err
	}
	m := &Move{Action: "promote", Environment: dst.Name, From: src.Name, Release: release, Running: dst.Release}
	if a.Schema != "" {
		at := target(a, dst)
		m.Migrations.Schema = at.Schema
		if m.Migrations.Apply, err = d.Schema.WouldApply(ctx, at, rel.MigrationVersion); err != nil {
			return nil, unread(err)
		}
	}
	return d.finish(ctx, m, rel, running, application.PinsCalling(a, rel.Pins, dst.Name))
}

// Rollback is what taking env back to release to would do, 0 for the one before
// the release it runs. An application without environments is one place, named
// "".
func Rollback(ctx context.Context, d Deps, a *application.Application, env string, to int) (*Move, error) {
	if len(a.Environments) == 0 && env == "" {
		one := *a
		one.Environments = []application.Environment{{Release: a.CurrentRelease}}
		a = &one
	}
	e, to, err := application.RollbackPlace(ctx, a, env, to, d.Release)
	if err != nil {
		return nil, err
	}
	rel, running, err := d.both(ctx, a, to, e.Release)
	if err != nil {
		return nil, err
	}
	m := &Move{Action: "rollback", Environment: e.Name, Release: to, Running: e.Release}
	if application.LastOrOnly(a, e.Name) {
		if m.RecordedAs, err = d.Next(ctx, a.ID); err != nil {
			return nil, err
		}
	}
	if err := d.reverted(ctx, a, e, appschema.Back{To: rel.MigrationVersion, Needs: rel.MigrationVersion, From: running.MigrationVersion}, &m.Migrations); err != nil {
		return nil, err
	}
	return d.finish(ctx, m, rel, running, application.PinsCalling(a, application.RollbackSitePins(a, running, rel), e.Name))
}

// reverted is what the schema of e loses on the way back.
func (d Deps) reverted(ctx context.Context, a *application.Application, e *application.Environment, back appschema.Back, m *Migrations) error {
	if a.Schema == "" {
		return nil
	}
	at := target(a, e)
	m.Schema = at.Schema
	_, i, _ := a.EnvironmentNamed(e.Name)
	if !application.Exclusive(a, i) {
		m.SharedWith = application.Sharers(a, i)
		return nil
	}
	back.To = max(back.To, a.SchemaAdoptedVersion)
	would, err := d.Schema.WouldRevert(ctx, at, back)
	if err != nil {
		return unread(err)
	}
	m.Revert, m.Others, m.Missing, m.Kept = would.Revert, would.Others, would.Missing, would.Kept
	return nil
}

// both is the release a move goes to and the one that runs, an empty one for
// none.
func (d Deps) both(ctx context.Context, a *application.Application, to, now int) (rel, running *application.Release, err error) {
	if rel, err = d.Release(ctx, a.ID, to); err != nil {
		return nil, nil, fmt.Errorf("reading release %d: %w", to, err)
	}
	if now == 0 {
		return rel, &application.Release{}, nil
	}
	if running, err = d.Release(ctx, a.ID, now); err != nil {
		return nil, nil, fmt.Errorf("reading release %d: %w", now, err)
	}
	return rel, running, nil
}

// finish adds the parts and the sites that change, and whether anything does.
func (d Deps) finish(ctx context.Context, m *Move, rel, running *application.Release, moves []application.Pin) (*Move, error) {
	var err error
	if m.Parts, err = d.Changes(ctx, application.Diff(running.Pins, rel.Pins)); err != nil {
		return nil, err
	}
	if m.Sites, err = d.sites(ctx, moves); err != nil {
		return nil, err
	}
	m.Migrations.none()
	m.Same = len(m.Parts)+len(m.Sites)+len(m.Migrations.Apply)+len(m.Migrations.Revert) == 0
	return m, nil
}

func (m *Migrations) none() {
	if m.Apply == nil {
		m.Apply = []appschema.Named{}
	}
	if m.Revert == nil {
		m.Revert = []appschema.Named{}
	}
	if m.Others == nil {
		m.Others = []appschema.Named{}
	}
	if m.Missing == nil {
		m.Missing = []appschema.Named{}
	}
}

// Changes is the automations and pages among changes, with their names.
func (d Deps) Changes(ctx context.Context, changes []application.PinChange) ([]Change, error) {
	out, ids := []Change{}, []string{}
	for _, c := range changes {
		if c.Kind == application.KindSite {
			continue
		}
		out = append(out, Change{Kind: c.Kind, ID: c.PartID, From: c.From, To: c.To})
		if c.Kind == application.KindScript {
			ids = append(ids, c.PartID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	names, err := d.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("reading the names of the automations: %w", err)
	}
	for i := range out {
		out[i].Name = names[out[i].ID]
	}
	return out, nil
}

// sites is the site environments a move takes to another release than the one
// they serve.
func (d Deps) sites(ctx context.Context, pins []application.Pin) ([]Change, error) {
	out := []Change{}
	if d.Serves == nil {
		return out, nil
	}
	for _, p := range pins {
		if p.Kind == application.KindSite {
			out = append(out, Change{Kind: p.Kind, ID: p.PartID, To: p.Version})
		}
	}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(readsAtOnce)
	for i := range out {
		site, env, ok := application.ParseSitePartID(out[i].ID)
		if !ok {
			continue
		}
		g.Go(func() (err error) {
			out[i].From, err = d.Serves(ctx, site, env)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what the sites serve: %w", err)
	}
	moved := out[:0]
	for _, c := range out {
		if c.From != c.To {
			moved = append(moved, c)
		}
	}
	return moved, nil
}

const readsAtOnce = 4

func target(a *application.Application, e *application.Environment) appschema.Target {
	return appschema.Target{Connection: a.Connection, Source: a.Schema, Schema: application.EnvironmentSchema(a, e)}
}

// UnreadError is a preview that could not read the database, whose own words
// stay out of the answer.
type UnreadError struct{ Err error }

func (*UnreadError) Error() string {
	return "where the migrations of this database stand could not be read; try again"
}

// Unwrap is the cause, for the log.
func (e *UnreadError) Unwrap() error { return e.Err }

func unread(err error) error { return &UnreadError{Err: err} }

// Next is what the next release would do.
type Next struct {
	Number int `json:"number" example:"16"`
	// Environment is where it lands, "" for an application without
	// environments, and Since the release it runs now, 0 before the first.
	Environment string `json:"environment" example:"dev"`
	Since       int    `json:"since" example:"15"`
	// Migrations are the ones it applies; their names are told to the owner
	// and to administrators.
	Migrations []appschema.Named `json:"migrations"`
	// Parts are the automations and pages it moves, and the sites that move
	// with every release.
	Parts []Change `json:"parts"`
	// Sites are the ones a release can move beside it.
	Sites []Change `json:"sites_to_choose"`
	// Total is how many things change.
	Total int `json:"total" example:"4"`
}

// landing is the migrations the next release applies where it lands.
func landing(ctx context.Context, d Deps, a *application.Application) ([]appschema.Named, error) {
	if a.Schema == "" {
		return []appschema.Named{}, nil
	}
	var land *application.Environment
	if len(a.Environments) > 0 {
		land = &a.Environments[0]
	}
	out, err := d.Schema.WouldApply(ctx, target(a, land), appschema.AllVersions)
	if err != nil {
		return nil, unread(err)
	}
	return out, nil
}

// NextRelease is what the next release of a would do: pending is what differs from
// the release that runs, and step where each linked site would move.
func (d Deps) NextRelease(ctx context.Context, a *application.Application, pending []application.PinChange, choices []Change, named bool) (*Next, error) {
	env, since := application.Landing(a)
	out := &Next{Environment: env, Since: since, Migrations: []appschema.Named{}, Sites: choices}
	if out.Sites == nil {
		out.Sites = []Change{}
	}
	var err error
	if out.Number, err = d.Next(ctx, a.ID); err != nil {
		return nil, err
	}
	if out.Parts, err = d.Changes(ctx, pending); err != nil {
		return nil, err
	}
	for _, c := range pending {
		if c.Kind == application.KindSite {
			out.Parts = append(out.Parts, Change{Kind: c.Kind, ID: c.PartID, From: c.From, To: c.To})
		}
	}
	if out.Migrations, err = landing(ctx, d, a); err != nil {
		return nil, err
	}
	for i := range out.Migrations {
		if !named {
			out.Migrations[i].Name = ""
		}
	}
	out.Total = len(out.Parts) + len(out.Migrations)
	return out, nil
}
