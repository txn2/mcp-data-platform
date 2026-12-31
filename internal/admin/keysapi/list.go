package keysapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/lastused"
	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// The states of a key, the first that holds.
const (
	StateEnded    = "ended"
	StateNoAccess = "owner_no_access"
	StateNothing  = "nothing"
	StateEndsSoon = "ends_soon"
	StateWorks    = "works"
)

var stateLabels = map[string]string{
	StateEnded: "Ended", StateNoAccess: "Its owner has No access", StateNothing: "Can use nothing",
	StateEndsSoon: "Expires within 7 days", StateWorks: "Working",
}

// Why a key can use nothing.
const (
	WhyNoPersona    = "no_persona"       // no persona has one of its roles
	WhyOwnerNone    = "owner_no_persona" // it follows its owner, who has none
	WhyExternal     = "external_persona" // its persona is for external people
	WhyOwnerUnknown = "owner_unknown"    // its owner is no longer known here
	WhyUnconfirmed  = "not_confirmed"    // who it was made for is not known
)

// What an administrator should look at of a key.
const (
	AttentionUnconfirmed = "unconfirmed"
	AttentionWasContact  = "was_contact"
)

// attention is the field that says what an administrator has to look at.
const attention = "attention"

// Whom a key belongs to, and where it is set.
const (
	belongsPerson  = "person"
	belongsProgram = "program"
	setFile        = "file"
	setPortal      = "portal"
)

const (
	soon      = 7 * 24 * time.Hour
	none      = "none"
	madeOwner = "owner"
	unknown   = "unknown"
)

// List is the page of keys asked for.
type List struct {
	listquery.Counts
	Keys []Key `json:"keys"`
	// Broken is how many keys of all do not work.
	Broken int `json:"broken" example:"2"`
	// Attention is how many keys of all have something to look at.
	Attention int `json:"attention" example:"1"`
	// CanMake is false without a database: keys are then only in the
	// configuration file.
	CanMake bool `json:"can_make"`
}

// One is a key with its place in the list the request describes.
type One struct {
	Key
	Place listquery.Place `json:"place"`
}

// list handles GET /api/v1/admin/api-keys/list.
//
// @Summary      List API keys
// @Description  Every API key, those people made for themselves and those of the configuration file among them, with what each can do, its state, when it was last used and its calls of the last 7 days. Search looks through the name, what it is for, the owner's name and address, whom to ask, the roles, the personas and who made it. Filters: f.state, f.belongs_to, f.persona (none for no persona), f.last_used, f.made_by (owner, file, unknown or an address), f.set_in, f.attention (unconfirmed, was_contact, none). Orders: name, last, end, made. A key's value is never returned.
// @Tags         Auth Keys
// @Produce      json
// @Param        q         query  string  false  "Words to look for"
// @Param        sort      query  string  false  "name, last, end or made; with a minus for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Keys on a page, 50 by default and 200 at most"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	l := h.keyList()
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the API keys", err)
		return
	}
	keys, err := h.all(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the API keys", err)
		return
	}
	out := List{CanMake: h.cfg.Store != nil}
	for _, k := range keys {
		if broken(k.State) {
			out.Broken++
		}
		if k.Attention != "" {
			out.Attention++
		}
	}
	out.Keys, out.Counts = l.Of(keys, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func broken(state string) bool {
	return state == StateEnded || state == StateNoAccess || state == StateNothing
}

// get handles GET /api/v1/admin/api-keys/{name}.
//
// @Summary      One API key
// @Description  One key as the list shows it. With the list's own q, f.* and sort, place says where it stands in that list and which come before and after it.
// @Tags         Auth Keys
// @Produce      json
// @Param        name  path   string  true   "The key's name"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  One
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/{name} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	l, name := h.keyList(), r.PathValue(pathName)
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the API key", err)
		return
	}
	keys, err := h.all(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	k, err := keyIn(keys, name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, One{Key: k, Place: l.Place(keys, req, func(k Key) string { return k.Name }, name)})
}

func (h *handler) key(ctx context.Context, name string) (Key, error) {
	keys, err := h.all(ctx)
	if err != nil {
		return Key{}, err
	}
	return keyIn(keys, name)
}

func keyIn(keys []Key, name string) (Key, error) {
	i := slices.IndexFunc(keys, func(k Key) bool { return k.Name == name })
	if i < 0 {
		return Key{}, errNotThere
	}
	return keys[i], nil
}

// read is everything a list of keys is made of.
type read struct {
	stored []apikeystore.Record
	uses   map[string]time.Time
	calls  map[string]int
	people map[string]people.Entry
	inv    personaaccess.Inventory
}

func (h *handler) read(ctx context.Context) (read, error) {
	out := read{people: map[string]people.Entry{}}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { out.inv = h.cfg.Inventory(ctx); return nil })
	if h.cfg.Store != nil {
		g.Go(func() (err error) { out.stored, err = h.cfg.Store.Records(ctx); return err })
		g.Go(func() (err error) { out.uses, err = h.cfg.Store.FileKeyUses(ctx); return err })
	}
	if h.cfg.Calls != nil {
		g.Go(func() (err error) { out.calls, err = h.cfg.Calls(ctx); return err })
	}
	if h.cfg.People != nil {
		g.Go(func() error {
			entries, err := h.cfg.People.Store.Directory(ctx, "")
			for _, e := range entries {
				out.people[e.Email] = e
			}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return read{}, fmt.Errorf("reading the api keys: %w", err)
	}
	return out, nil
}

// all is every key, by its state now.
func (h *handler) all(ctx context.Context) ([]Key, error) {
	from, err := h.read(ctx)
	if err != nil {
		return nil, err
	}
	b := builder{h: h, read: from, now: h.cfg.Now(), access: map[string]Access{}}
	keys, inFile := []Key{}, map[string]bool{}
	for _, k := range h.cfg.Held() {
		// The key of the file answers for a name that both have.
		if k.Source == "database" {
			continue
		}
		inFile[k.Name] = true
		keys = append(keys, b.fileKey(k))
	}
	for _, rec := range from.stored {
		if !inFile[rec.Name] {
			keys = append(keys, b.storedKey(rec))
		}
	}
	return keys, nil
}

// builder makes the keys of one answer.
type builder struct {
	read
	h      *handler
	now    time.Time
	access map[string]Access
}

func (b *builder) fileKey(k auth.APIKeySummary) Key {
	out := Key{
		Name: k.Name, Label: k.Name, Description: k.Description, Roles: orEmpty(k.Roles), SetIn: setFile, ExpiresAt: k.ExpiresAt,
		Attributes: k.Attributes, Calls: b.calls[k.Name], BelongsTo: belongsProgram, Contact: contact(k.Email), Address: auth.SyntheticEmail(k.Name),
	}
	if at, ok := b.uses[k.Name]; ok {
		out.LastUsedAt = &at
	}
	b.finish(&out, k.UserEmail, false)
	return out
}

func (b *builder) storedKey(r apikeystore.Record) Key {
	created := r.CreatedAt
	out := Key{
		ID: r.ID, Name: r.Name, Label: r.Name, Description: r.Description, Roles: orEmpty(r.Roles), SetIn: setPortal, ExpiresAt: r.ExpiresAt,
		Attributes: r.Attributes, Calls: b.calls[r.Name], BelongsTo: belongsProgram, Contact: contact(r.Email),
		LastUsedAt: r.LastUsedAt, CreatedAt: &created, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy, Version: r.Version(),
	}
	if r.CreatedAt.Before(r.UseKnownSince) {
		out.UseKnownSince = &r.UseKnownSince
	}
	if label, own := strings.CutPrefix(r.Name, apikeyissue.SelfIssuedName("", r.UserEmail)); own && r.UserEmail != "" {
		out.Label, out.Self = label, r.CreatedBy == r.UserEmail
	} else if apikeyissue.IsSelfIssuedName(r.Name) {
		out.Reserved = true
	}
	switch {
	case r.Unconfirmed:
		out.Attention = AttentionUnconfirmed
	case r.WasContact:
		out.Attention = AttentionWasContact
	}
	if r.UserEmail == "" {
		out.Address = auth.SyntheticEmail(r.ActsAs)
	}
	b.finish(&out, r.UserEmail, r.UnverifiedAddress)
	return out
}

// contact is the address somebody gave for a program's key; the one the
// platform makes up for a key without one is nobody to ask.
func contact(email string) string {
	if strings.HasSuffix(email, "@"+auth.SyntheticEmailDomain) {
		return ""
	}
	return email
}

// finish adds whose the key is, what it can do and its state.
func (b *builder) finish(k *Key, owner string, unverified bool) {
	roles, known := k.Roles, true
	if owner != "" {
		k.BelongsTo, k.Contact, k.Address = belongsPerson, "", ""
		k.Owner, roles, known = b.owner(owner, k.Roles, unverified)
	}
	k.Access = b.can(roles)
	switch {
	case k.Attention == AttentionUnconfirmed:
		k.Access = Access{Personas: []PersonaRef{}, Nothing: WhyUnconfirmed}
	case !known:
		k.Access = Access{Personas: []PersonaRef{}, Nothing: WhyOwnerUnknown}
	case k.Access.Nothing == WhyNoPersona && owner != "" && len(k.Roles) == 0:
		k.Access.Nothing = WhyOwnerNone
	}
	k.State = b.state(*k)
}

// owner is the person at address, and what the key presents: its own roles, or
// theirs, by the rule a request with the key is resolved with.
func (b *builder) owner(address string, own []string, unverified bool) (_ *Owner, roles []string, known bool) {
	if b.h.cfg.People == nil {
		return &Owner{Email: address}, own, true
	}
	e, ok := b.people[b.h.cfg.People.Resolver.RecordOf(address)]
	if !ok {
		return &Owner{Email: address}, nil, false
	}
	o := &Owner{Email: b.h.cfg.People.Resolver.PrimaryOf(e.Email), FirstName: e.FirstName, LastName: e.LastName, NoAccess: e.NoAccess}
	switch {
	case e.NoAccess:
		return o, nil, true
	case len(own) > 0:
		return o, own, true
	}
	p := e.Person()
	p.Unverified = unverified
	return o, b.h.cfg.People.RolesOf(p), true
}

func (b *builder) state(k Key) string {
	switch {
	case k.ExpiresAt != nil && !k.ExpiresAt.After(b.now):
		return StateEnded
	case k.Owner != nil && k.Owner.NoAccess:
		return StateNoAccess
	case k.Access.Nothing != "":
		return StateNothing
	case k.ExpiresAt != nil && k.ExpiresAt.Sub(b.now) <= soon:
		return StateEndsSoon
	}
	return StateWorks
}

// can is what somebody presenting roles can do. Many keys share their roles,
// so an answer is kept.
func (b *builder) can(roles []string) Access {
	key := strings.Join(roles, "\x00")
	if got, ok := b.access[key]; ok {
		return got
	}
	a := b.h.accessOf(roles, b.inv)
	b.access[key] = a
	return a
}

func (h *handler) accessOf(roles []string, inv personaaccess.Inventory) Access {
	a := Access{Personas: []PersonaRef{}}
	p, ok := h.cfg.Personas.GetForRoles(roles)
	if !ok {
		a.Use = personaaccess.Use{ToolsTotal: len(inv.Tools), ConnectionsTotal: len(inv.Connections)}
		a.Nothing = WhyNoPersona
		return a
	}
	for _, held := range p.Held() {
		a.Personas = append(a.Personas, PersonaRef{Name: held.Name, DisplayName: cmp.Or(held.DisplayName, held.Name)})
	}
	a.Use = personaaccess.UseOf(p, inv)
	a.Administrator = h.cfg.Personas.AdminRule(h.cfg.AdminPersona)(roles)
	if p.External {
		a.Nothing = WhyExternal
	}
	return a
}

// keyList is how the keys are searched, filtered and ordered.
func (h *handler) keyList() listquery.Memory[Key] {
	now := h.cfg.Now()
	return listquery.Memory[Key]{
		Text:   searched,
		Owners: owners,
		Name:   func(k Key) []string { return []string{k.Name} },
		Filters: map[string]func(Key) []string{
			"state":      func(k Key) []string { return []string{k.State} },
			"belongs_to": func(k Key) []string { return []string{k.BelongsTo} },
			"persona":    personaNames,
			"last_used":  func(k Key) []string { return []string{used(k, now)} },
			"made_by":    func(k Key) []string { return []string{madeBy(k)} },
			"set_in":     func(k Key) []string { return []string{k.SetIn} },
			attention:    func(k Key) []string { return []string{cmp.Or(k.Attention, none)} },
		},
		Sorts: map[string]func(a, b Key) int{
			"name": byName,
			"last": func(a, b Key) int { return lastused.Compare(a.LastUsedAt, b.LastUsedAt) },
			"end":  byEnd,
			"made": func(a, b Key) int { return lastused.Compare(a.CreatedAt, b.CreatedAt) },
		},
		Default: byName,
		Labels: map[string]func(string) string{
			"state":      func(v string) string { return stateLabels[v] },
			"belongs_to": label(map[string]string{belongsPerson: "Person", belongsProgram: "Program"}),
			"persona":    h.personaLabel,
			"last_used":  lastused.Label,
			"made_by":    label(map[string]string{setFile: "Configuration file", madeOwner: "Owner", unknown: "Unknown"}),
			"set_in":     label(map[string]string{setFile: "Configuration file", setPortal: "Portal"}),
			attention: label(map[string]string{
				AttentionUnconfirmed: "Confirmation required", AttentionWasContact: "Previously used the permissions of its contact", none: "Nothing",
			}),
		},
	}
}

func label(words map[string]string) func(string) string {
	return func(v string) string { return words[v] }
}

func (h *handler) personaLabel(name string) string {
	if name == none {
		return "None"
	}
	if p, ok := h.cfg.Personas.Get(name); ok {
		return p.DisplayName
	}
	return ""
}

func searched(k Key) []string {
	out := []string{k.Name, k.Description}
	if k.Owner == nil {
		out = append(out, "a program")
	}
	for _, p := range k.Access.Personas {
		out = append(out, p.Name, p.DisplayName)
	}
	return append(out, k.Roles...)
}

// owners are the people a key is found by: its own, its contact, and who made it.
func owners(k Key) []listquery.Owner {
	out := []listquery.Owner{{Address: k.Contact}, {Address: k.Address}, {Address: k.CreatedBy}}
	if k.Owner != nil {
		out = append(out, listquery.Owner{Address: k.Owner.Email, Name: k.Owner.FirstName + " " + k.Owner.LastName})
	}
	return out
}

func personaNames(k Key) []string {
	if len(k.Access.Personas) == 0 {
		return []string{none}
	}
	out := make([]string, 0, len(k.Access.Personas))
	for _, p := range k.Access.Personas {
		out = append(out, p.Name)
	}
	return out
}

func used(k Key, now time.Time) string {
	if k.LastUsedAt == nil && (k.UseKnownSince != nil || k.SetIn == setFile) {
		return lastused.Unknown
	}
	return lastused.Group(k.LastUsedAt, now)
}

func madeBy(k Key) string {
	switch {
	case k.SetIn == setFile:
		return setFile
	case k.Self:
		return madeOwner
	}
	return cmp.Or(k.CreatedBy, unknown)
}

func byName(a, b Key) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Name, b.Name))
}

// byEnd puts the key that ends first in front, and those that never end last.
func byEnd(a, b Key) int {
	if a.ExpiresAt == nil || b.ExpiresAt == nil {
		return -lastused.Compare(a.ExpiresAt, b.ExpiresAt)
	}
	return a.ExpiresAt.Compare(*b.ExpiresAt)
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// PersonaChoice is a persona a key can be given.
type PersonaChoice struct {
	PersonaRef
	// Role is the role a key gets for it: one that gives this persona and no
	// other. Empty when no role does, and the persona cannot be chosen.
	Role   string `json:"role" example:"sales"`
	Access Access `json:"access"`
}

// personas handles GET /api/v1/admin/api-keys/personas.
//
// @Summary      The personas a key can be given
// @Description  Every persona with the role that gives only it, which a key made for the persona gets, and what it can do. A persona without such a role cannot be chosen.
// @Tags         Auth Keys
// @Produce      json
// @Success      200  {array}  PersonaChoice
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/personas [get]
func (h *handler) personas(w http.ResponseWriter, r *http.Request) {
	inv := h.cfg.Inventory(r.Context())
	all := h.cfg.Personas.All()
	out := make([]PersonaChoice, 0, len(all))
	for _, p := range all {
		c := PersonaChoice{Name: p.Name, DisplayName: cmp.Or(p.DisplayName, p.Name), Role: h.roleFor(p)}
		if c.Role != "" {
			c.Access = h.accessOf([]string{c.Role}, inv)
		} else {
			c.Access = Access{Personas: []PersonaRef{}}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b PersonaChoice) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName)), strings.Compare(a.Name, b.Name))
	})
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// roleFor is a role that gives p and nothing else, "" when there is none.
func (h *handler) roleFor(p *persona.Persona) string {
	roles := slices.Clone(p.Roles)
	for role, name := range h.cfg.RoleMapping {
		if name == p.Name {
			roles = append(roles, role)
		}
	}
	slices.Sort(roles[len(p.Roles):])
	for _, role := range roles {
		if held := h.cfg.Personas.HeldForRolesIf([]string{role}, persona.CombineAll); len(held) == 1 && held[0].Name == p.Name {
			return role
		}
	}
	return ""
}
