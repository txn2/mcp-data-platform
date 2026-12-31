// Package apprwaits is who an approval request waits on (#3600): the people it
// names, whoever asked when they may decide it, the owner of what it is about,
// or the queue of those who may, and before any of them whoever took it or was
// handed it (#3710). It says who is asked. Who may decide stays
// approval.MayDecide.
package apprwaits

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
)

// People answers who the administrators and each persona's people are now.
type People struct {
	// Approvers lists the administrators' addresses; nil knows of none.
	Approvers func(ctx context.Context) []string
	// Members lists the people of a persona a request names; nil names nobody.
	Members func(ctx context.Context, persona string) []string
	// Left reports an address whose person can no longer sign in: nothing waits
	// on them. nil knows of nobody.
	Left func(email string) bool
	// Holdings reads whose a request is by hand (#3710); nil knows of none.
	Holdings Holdings
	// Days are the periods of Settings > Approvals; nil is the defaults.
	Days func(ctx context.Context) holding.Days
}

// Holdings reads whose requests are by hand (holding.Store).
type Holdings interface {
	States(ctx context.Context, kind string, ids []string) (map[string]holding.State, error)
}

// deciders is who may decide, as one reading of the queue finds them. Being
// allowed to decide is MayDecide's; this only says it of somebody who is not
// the caller.
type deciders struct {
	admins  map[string]bool
	left    func(email string) bool
	members func(persona string) []string
}

// deciders reads who the administrators are now, reader among them when they
// are one, and keeps each persona's people for the time of one reading.
func (p People) deciders(ctx context.Context, reader approval.Actor) deciders {
	d := deciders{admins: map[string]bool{}, left: p.Left}
	if p.Approvers != nil {
		for _, a := range p.Approvers(ctx) {
			d.admins[strings.ToLower(a)] = true
		}
	}
	if reader.Admin && reader.Email != "" {
		d.admins[strings.ToLower(reader.Email)] = true
	}
	known := map[string][]string{}
	d.members = func(persona string) []string {
		if _, ok := known[persona]; !ok && p.Members != nil {
			known[persona] = p.Members(ctx, persona)
		}
		return known[persona]
	}
	return d
}

// may reports whether the person with the address may decide r now.
func (d deciders) may(email string, r *approval.Request) bool {
	if email == "" || d.left != nil && d.left(email) {
		return false
	}
	who := approval.Actor{Email: email, Admin: d.admins[strings.ToLower(email)]}
	if !who.Admin {
		_, personas := named(r)
		who.Persona = strings.Join(slices.DeleteFunc(personas, func(p string) bool {
			return !slices.ContainsFunc(d.members(p), func(m string) bool { return strings.EqualFold(m, email) })
		}), personaname.Separator)
	}
	return approval.MayDecide(who, r)
}

// named are the people and the personas r names to decide it, none for a
// request that administrators decide.
func named(r *approval.Request) (people, personas []string) {
	if !r.ApproversDecide() {
		return nil, nil
	}
	for _, a := range r.Approvers {
		if strings.Contains(a, "@") {
			people = append(people, a)
		} else {
			personas = append(personas, a)
		}
	}
	return each(people), personas
}

// waitsOn is who r waits on (#3600), by the first rule that fits: the people it
// names, whoever asked when they may decide it, the owner of what it is about
// when they may, and otherwise the queue of those who may.
func (d deciders) waitsOn(r *approval.Request) waitson.On {
	people, personas := named(r)
	if who := slices.DeleteFunc(people, func(p string) bool { return !d.may(p, r) }); len(who) > 0 {
		return waitson.ByName(waitson.Named, "", who...)
	}
	if d.may(r.RequesterEmail, r) {
		return waitson.ByName(waitson.Asked, "", r.RequesterEmail)
	}
	if d.may(r.Owner, r) {
		return waitson.ByName(waitson.Owner, owned(r), r.Owner)
	}
	return waitson.InQueue(personas...)
}

// owned is what Owner owns.
func owned(r *approval.Request) string {
	switch r.SubjectKind {
	case approval.SubjectFile:
		return "file"
	case approval.SubjectSiteRelease, approval.SubjectSiteEnvironment:
		return "site"
	case approval.SubjectApplication, approval.SubjectApplicationEnvironment:
		return "application"
	}
	return "automation"
}

// group is the queue of those who may decide r, as reader is told it: the
// personas it names, the administrators for one of them, and the people it
// names for anybody else.
func group(reader approval.Actor, r *approval.Request) string {
	_, personas := named(r)
	switch {
	case len(personas) > 0:
		return waitson.InQueue(personas...).Queue
	case r.ApproversDecide() && len(r.Approvers) > 0 && !reader.Admin:
		return waitson.Approvers
	}
	return waitson.Administrators
}

// everybody is who may decide r now, each once: the administrators, and the
// people and the personas' people it names.
func (d deciders) everybody(r *approval.Request) []string {
	people, personas := named(r)
	for a := range d.admins {
		people = append(people, a)
	}
	for _, name := range personas {
		people = append(people, d.members(name)...)
	}
	out := slices.DeleteFunc(each(people), func(p string) bool { return !d.may(p, r) })
	slices.Sort(out)
	return out
}

// Read is what says who each request that waits is waiting on, by its id, for
// reader. A decided request is not in it.
func (p People) Read(ctx context.Context, reader approval.Actor, of []*approval.Request) (map[string]holding.Asked, error) {
	out := map[string]holding.Asked{}
	of = slices.DeleteFunc(slices.Clone(of), func(r *approval.Request) bool { return r.Status != approval.StatusPending })
	if len(of) == 0 {
		return out, nil
	}
	states := map[string]holding.State{}
	if p.Holdings != nil {
		ids := make([]string, len(of))
		for i, r := range of {
			ids[i] = r.ID
		}
		var err error
		if states, err = p.Holdings.States(ctx, holding.KindApproval, ids); err != nil {
			return nil, fmt.Errorf("reading who requests wait on: %w", err)
		}
	}
	d := p.deciders(ctx, reader)
	for _, r := range of {
		out[r.ID] = holding.Asked{
			On: d.waitsOn(r), Since: r.CreatedAt, Group: group(reader, r), State: states[r.ID],
			May: func(email string) bool { return d.may(email, r) }, All: func() []string { return d.everybody(r) },
		}
	}
	return out, nil
}

// Reading is a reading of who requests wait on now, by the periods in force.
func (p People) Reading(ctx context.Context) holding.Reading {
	days := holding.Days{Show: holding.DefaultShowDays}
	if p.Days != nil {
		days = p.Days(ctx)
	}
	return holding.Reading{Now: time.Now(), Show: days.Show}
}

// WaitsOn is who each request that waits is waiting on, by its id, as reader
// is told: it is worked out on every read, so a person who may no longer decide
// is not left with it.
func (p People) WaitsOn(ctx context.Context, reader approval.Actor, of []*approval.Request) (map[string]waitson.On, error) {
	out := map[string]waitson.On{}
	asked, err := p.Read(ctx, reader, of)
	if err != nil || len(asked) == 0 {
		return out, err
	}
	reading := p.Reading(ctx)
	for id := range asked {
		out[id] = reading.On(reader.Email, asked[id])
	}
	return out, nil
}

// Teller tells an agent who requests wait on and where they open under baseURL,
// the platform's public address (approval.Service.Tell). A person outside, of
// an external persona, reads no address of somebody who works here. What cannot
// be read is left out: a request stands without it.
func (p People) Teller(baseURL string, outside func(ctx context.Context) bool) func(ctx context.Context, actor approval.Actor, of ...*approval.Request) {
	return func(ctx context.Context, actor approval.Actor, of ...*approval.Request) {
		waits, err := p.WaitsOn(ctx, actor, of)
		if err != nil {
			slog.WarnContext(ctx, "approvals: reading who requests wait on failed", "error", logsan.SanitizeForLog(err.Error()))
		}
		for _, r := range of {
			if r.Status != approval.StatusPending {
				continue
			}
			r.URL = approval.PortalLink(baseURL, r.ID)
			on, ok := waits[r.ID]
			if !ok {
				continue
			}
			if outside(ctx) {
				on = on.Told(actor.Email)
			}
			r.WaitsOn = &on
		}
	}
}

// queue is everybody who may answer a request that waits on nobody in
// particular: the people of each persona it names, and the administrators when
// it names them or that is nobody.
func (p People) queue(ctx context.Context, r *approval.Request) []string {
	_, personas := named(r)
	out := []string{}
	for _, name := range personas {
		if name != approval.Administrators && p.Members != nil {
			out = append(out, p.Members(ctx, name)...)
		}
	}
	if p.Approvers != nil && (len(out) == 0 || slices.Contains(personas, approval.Administrators)) {
		out = append(out, p.Approvers(ctx)...)
	}
	return slices.DeleteFunc(each(out), func(a string) bool { return p.Left != nil && p.Left(a) })
}

// byThemselves reports whether an administrator made r in the portal and may
// decide it there: they know it waits, and nobody is told (#2725). One their
// agent made they may not know of.
func byThemselves(actor approval.Actor, r *approval.Request) bool {
	return actor.Admin && !actor.Agent && !r.ApproversDecide()
}

// Asked is who is told that r, which actor filed, waits (#3600): the people it
// waits on, or everybody in its queue but its requester.
func (p People) Asked(ctx context.Context, actor approval.Actor, r *approval.Request) []string {
	if byThemselves(actor, r) {
		return nil
	}
	on := p.deciders(ctx, actor).waitsOn(r)
	if on.Queue == "" {
		return on.People
	}
	return slices.DeleteFunc(p.queue(ctx, r), func(a string) bool { return strings.EqualFold(a, r.RequesterEmail) })
}

// each is every address of people once, in the order they were named.
func each(people []string) []string {
	out := []string{}
	for _, p := range people {
		if p = strings.ToLower(p); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
