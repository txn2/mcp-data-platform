package projectsecret

import (
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// related is the secrets that relate to some projects, in the order found.
type related struct {
	facts *facts
	// root is the project asked about: a reason from another is said to come
	// through it.
	root  project.Ref
	order []string
	found map[string]*entry
}

// entry is one related secret and why.
type entry struct {
	// totp reports a name written as a one-time code's.
	totp    bool
	linked  bool
	reasons []Reason
}

// of works out the secrets of projects, the first of them the project asked
// about and the nearest to it first: a reason found in several is given once,
// from the nearest.
func (f *facts) of(projects []project.Ref) *related {
	r := &related{facts: f, root: projects[0], found: map[string]*entry{}}
	for _, p := range projects {
		conns := []string{}
		for _, l := range f.links[p.ID] {
			switch l.Kind {
			case project.KindApplication:
				r.application(p, f.apps[l.ItemID])
			case project.KindConnection:
				conns = append(conns, l.ItemID)
			case project.KindSecret:
				r.add(p, l.ItemID, Reason{Why: WhyLinked, Text: "Linked by an administrator"})
				r.found[l.ItemID].linked = r.found[l.ItemID].linked || p.ID == r.root.ID
			}
			conns = append(conns, f.uses[project.ItemRef{Kind: l.Kind, ID: l.ItemID}]...)
		}
		r.connections(p, conns)
	}
	return r
}

// add notes why a secret, named as a placeholder looks it up, relates to p.
func (r *related) add(p project.Ref, lookup string, why Reason) {
	name, totp := secretref.IsTOTPName(lookup)
	if !totp {
		name = lookup
	}
	if name == "" {
		return
	}
	e := r.found[name]
	if e == nil {
		e = &entry{}
		r.found[name] = e
		r.order = append(r.order, name)
	}
	e.totp = e.totp || totp
	if slices.ContainsFunc(e.reasons, func(o Reason) bool { return o.Why == why.Why && o.Text == why.Text }) {
		return
	}
	if p.ID != r.root.ID {
		why.Project, why.ProjectName = p.ID, p.Name
	}
	e.reasons = append(e.reasons, why)
}

// application adds what a linked application stores and names.
func (r *related) application(p project.Ref, app Application) {
	for _, s := range app.Stored {
		r.add(p, s.Name, Reason{Why: WhyStored, Text: "Stored by the application " + app.Name, Application: app.Name})
	}
	for _, n := range app.Names {
		where := app.Name
		if n.Environment != "" {
			where += "/" + n.Environment
		}
		why := Reason{Why: WhySignIn, Text: "Client secret of the sign-in for " + where, Application: app.Name, Environment: n.Environment}
		if n.Variable != "" {
			why.Why, why.Variable, why.Text = WhyVariable, n.Variable, "Used as "+n.Variable+" in "+where
		}
		r.add(p, n.Secret, why)
	}
}

// connections adds the secrets the named connections send, and then the ones
// allowed on them that they do not.
func (r *related) connections(p project.Ref, ids []string) {
	for _, c := range r.facts.conns {
		if !slices.ContainsFunc(ids, c.named) {
			continue
		}
		for _, name := range c.Names {
			r.add(p, name, Reason{Why: WhySent, Text: "Sent by connection " + c.Name, Connection: c.Name})
		}
		for _, name := range sortedNames(r.facts.stored) {
			if slices.Contains(r.facts.stored[name].AllowConnections, c.FilledFor) && !slices.Contains(c.Names, name) {
				r.add(p, name, Reason{Why: WhyAllowed, Text: "Allowed on connection " + c.Name, Connection: c.Name})
			}
		}
	}
}

// named reports whether a link's or a use's connection id names c: by kind
// and name, or by name alone (#2999), under its own name or the one calls
// address it by.
func (c Connection) named(id string) bool {
	kind, name := project.SplitConnectionID(id)
	return (kind == "" || kind == c.Kind) && (name == c.Name || name == c.FilledFor)
}

func sortedNames(stored map[string]secretstore.Secret) []string {
	out := make([]string, 0, len(stored))
	for name := range stored {
		out = append(out, name)
	}
	slices.SortFunc(out, namesort.Compare)
	return out
}

// view is the related secrets as actor sees them. An administrator sees every
// one. Whoever may change a linked application sees by name that
// application's own secrets, as its Secrets card lists them, with the reasons
// that come from applications they may change. Every other secret is counted.
// One of those that a setting of theirs names is counted for it as well as
// for what else relates it: counted once, naming a guessed secret in a
// variable would leave the count as it was only when that secret is already
// among the project's, and tell them it is there.
func (r *related) view(actor project.Actor) *View {
	out := &View{Named: []Secret{}}
	for _, name := range r.order {
		e := r.found[name]
		if actor.Admin {
			out.Named = append(out.Named, r.secret(name, e, e.reasons))
			continue
		}
		theirs := slices.DeleteFunc(slices.Clone(e.reasons), func(w Reason) bool { return !r.facts.apps[w.Application].Editable })
		if r.ownsName(name) && len(theirs) > 0 {
			out.Named = append(out.Named, r.secret(name, e, theirs))
			continue
		}
		if len(theirs) > 0 {
			out.Hidden++
		}
		if len(theirs) < len(e.reasons) {
			out.Hidden++
		}
	}
	slices.SortStableFunc(out.Named, func(a, b Secret) int { return namesort.Compare(shortName(a.Name), shortName(b.Name)) })
	return out
}

// ownsName reports whether name is a secret of an application the reader may
// change, which they can list on the application.
func (r *related) ownsName(name string) bool {
	app := r.ownApp(name)
	return app != nil && app.Editable
}

// ownApp is the linked application name belongs to, nil for a secret an
// administrator stores or one of an application that is not linked.
func (r *related) ownApp(name string) *Application {
	appName, _, ok := secretref.AppName(name)
	if !ok {
		return nil
	}
	if app, ok := r.facts.apps[appName]; ok {
		return &app
	}
	return nil
}

// shortName is a secret's own name, without the application's.
func shortName(name string) string {
	if _, own, ok := secretref.AppName(name); ok {
		return own
	}
	return name
}

// secret is one related secret with the reasons its reader sees. Only an
// administrator is given one that is not an application's own.
func (r *related) secret(name string, e *entry, seen []Reason) Secret {
	out := Secret{Name: name, Kind: secretstore.KindValue, AllowConnections: []string{}, AllowPersonas: []string{}, Reasons: seen}
	if e.totp {
		out.Kind = secretstore.KindTOTP
	}
	if appName, _, ok := secretref.AppName(name); ok {
		out.Application = appName
		r.applicationSecret(&out)
		return out
	}
	out.Linked = e.linked
	s, ok := r.facts.stored[name]
	if !ok {
		out.NotStored = true
		return out
	}
	out.Kind, out.Description, out.UpdatedBy, out.UpdatedAt = s.Kind, s.Description, s.UpdatedBy, &s.UpdatedAt
	out.AllowConnections = append(out.AllowConnections, s.AllowConnections...)
	out.AllowPersonas = append(out.AllowPersonas, s.AllowPersonas...)
	out.Path = "/portal/admin/secrets/" + url.PathEscape(name)
	return out
}

// applicationSecret fills in an application's own secret: one row, however many people stored their own.
func (r *related) applicationSecret(out *Secret) {
	app := r.ownApp(out.Name)
	if app == nil {
		return
	}
	out.Path = "/portal/applications/" + url.PathEscape(app.Name)
	out.AllowConnections = append(out.AllowConnections, app.Connections...)
	out.NotStored = true
	for _, s := range app.Stored {
		if s.Name != out.Name {
			continue
		}
		out.NotStored, out.Kind = false, s.Kind
		if s.Person != "" {
			out.People++
		} else {
			out.UpdatedBy = s.SetBy
		}
		if out.UpdatedAt == nil || s.SetAt.After(*out.UpdatedAt) {
			at := s.SetAt
			out.UpdatedAt = &at
		}
	}
}

// Names is the settings naming a secret that one variable's value holds.
func Names(variable, environment, value string) []Named {
	held := secretref.Names(value)
	out := make([]Named, 0, len(held))
	for _, name := range held {
		out = append(out, Named{Secret: name, Variable: variable, Environment: strings.TrimSpace(environment)})
	}
	return out
}
