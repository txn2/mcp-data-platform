package threadreach

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

var errNoRow = errors.New("not found")

type fakeAssets struct {
	portaldomain.AssetStore
	assets map[string]*portaldomain.Asset
}

func (f *fakeAssets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	if a, ok := f.assets[id]; ok {
		return a, nil
	}
	return nil, errNoRow
}

type fakeCollections struct {
	portaldomain.CollectionStore
	colls map[string]*portaldomain.Collection
}

func (f *fakeCollections) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	if c, ok := f.colls[id]; ok {
		return c, nil
	}
	return nil, errNoRow
}

type fakeShares struct {
	portaldomain.ShareStore
	byAsset  map[string][]portaldomain.Share
	assetErr error
	collPerm map[string]portaldomain.SharePermission // key: collectionID|email
	prompts  []portaldomain.SharedPromptRef
}

func (f *fakeShares) ListByAsset(_ context.Context, id string) ([]portaldomain.Share, error) {
	return f.byAsset[id], f.assetErr
}

func (*fakeShares) GetUserAssetPermissionViaCollection(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	return "", nil
}

func (f *fakeShares) GetUserCollectionPermission(_ context.Context, collID, _, email string) (portaldomain.SharePermission, error) {
	return f.collPerm[collID+"|"+email], nil
}

// GetUserCollectionPermissions answers each id as GetUserCollectionPermission does.
func (f *fakeShares) GetUserCollectionPermissions(ctx context.Context, ids []string, userID, email string) (map[string]portaldomain.SharePermission, error) {
	out := map[string]portaldomain.SharePermission{}
	for _, id := range ids {
		if p, err := f.GetUserCollectionPermission(ctx, id, userID, email); err == nil && p != "" {
			out[id] = p
		}
	}
	return out, nil
}

func (f *fakeShares) ListSharedPromptsWithUser(context.Context, string, string) ([]portaldomain.SharedPromptRef, error) {
	return f.prompts, nil
}

type fakePrompts struct {
	prompts map[string]*prompt.Prompt
}

func (f *fakePrompts) GetByID(_ context.Context, id string) (*prompt.Prompt, error) {
	return f.prompts[id], nil
}

type fakePages struct {
	knowledgepage.Store
	page *knowledgepage.Page
	err  error
}

func (f *fakePages) Get(context.Context, string) (*knowledgepage.Page, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.page == nil {
		return nil, knowledgepage.ErrNotFound
	}
	return f.page, nil
}

type fakeDirectory map[string][]string

func (d fakeDirectory) Get(_ context.Context, email string) (*user.User, error) {
	roles, ok := d[email]
	if !ok {
		return nil, user.ErrNotFound
	}
	return &user.User{Email: email, Roles: roles}, nil
}

func newReach(shares *fakeShares, pages *fakePages) *Reach {
	deleted := time.Now()
	assets := &fakeAssets{assets: map[string]*portaldomain.Asset{
		"a1":   {ID: "a1", OwnerID: "owner-sub", OwnerEmail: "owner@x.io"},
		"gone": {ID: "gone", OwnerEmail: "owner@x.io", DeletedAt: &deleted},
	}}
	colls := &fakeCollections{colls: map[string]*portaldomain.Collection{
		"c1": {ID: "c1", OwnerID: "owner-sub", OwnerEmail: "owner@x.io"},
	}}
	prompts := &fakePrompts{prompts: map[string]*prompt.Prompt{
		"personal": {ID: "personal", Scope: prompt.ScopePersonal, OwnerEmail: "owner@x.io"},
		"global":   {ID: "global", Scope: prompt.ScopeGlobal},
	}}
	checker := access.New(access.Config{
		Assets: assets, Collections: colls, Shares: shares, Prompts: nil,
		AdminRoles: []string{"admin"},
	})
	return New(Config{
		Access: checker, Assets: assets, Collections: colls, Prompts: prompts, KnowledgePages: pages,
		Directory: fakeDirectory{
			"persona@x.io":   {"analyst"},
			"admin@x.io":     {"admin"},
			"admincoll@x.io": {"admin"},
			"known@x.io":     {},
			"owner@x.io":     {},
		},
		PersonaName: func(roles []string) string {
			if len(roles) == 1 && roles[0] == "analyst" {
				return "analyst"
			}
			return ""
		},
	})
}

func TestCanOpen(t *testing.T) {
	shares := &fakeShares{
		byAsset: map[string][]portaldomain.Share{"a1": {
			{ID: "s1", AssetID: "a1", SharedWithEmail: "emailed@x.io", Permission: portaldomain.PermissionViewer},
			{ID: "s2", AssetID: "a1", SharedWithPersona: "analyst", Permission: portaldomain.PermissionViewer},
			{ID: "s3", AssetID: "a1", SharedWithEmail: "revoked@x.io", Revoked: true},
			{ID: "s4", AssetID: "a1", SharedWithUserID: "someone-sub"},
		}},
		collPerm: map[string]portaldomain.SharePermission{
			"c1|coll@x.io":      portaldomain.PermissionViewer,
			"c1|admincoll@x.io": portaldomain.PermissionViewer,
		},
		prompts: []portaldomain.SharedPromptRef{},
	}
	r := newReach(shares, &fakePages{page: &knowledgepage.Page{ID: "p1"}})
	ctx := context.Background()
	cases := []struct {
		name, email, kind, id string
		want                  bool
	}{
		{"owner by address", "owner@x.io", targetAsset, "a1", true},
		{"email share", "emailed@x.io", targetAsset, "a1", true},
		{"persona share", "persona@x.io", targetAsset, "a1", true},
		// An administrator somebody names is not one of the people an item
		// was shared with, although its page opens to them (#3100, #3626).
		{"administrator, no grant", "admin@x.io", targetAsset, "a1", false},
		{"administrator, collection no grant", "admin@x.io", targetCollection, "c1", false},
		{"administrator, collection share", "admincoll@x.io", targetCollection, "c1", true},
		{"revoked share", "revoked@x.io", targetAsset, "a1", false},
		{"no grant", "known@x.io", targetAsset, "a1", false},
		{"unknown address, no grant", "stranger@x.io", targetAsset, "a1", false},
		{"deleted asset", "owner@x.io", targetAsset, "gone", false},
		{"missing asset", "owner@x.io", targetAsset, "nope", false},
		{"collection owner by address", "owner@x.io", targetCollection, "c1", true},
		{"collection share", "coll@x.io", targetCollection, "c1", true},
		{"collection no grant", "known@x.io", targetCollection, "c1", false},
		{"missing collection", "owner@x.io", targetCollection, "nope", false},
		{"personal prompt owner", "owner@x.io", targetPrompt, "personal", true},
		{"personal prompt stranger", "known@x.io", targetPrompt, "personal", false},
		{"global prompt known person", "known@x.io", targetPrompt, "global", true},
		{"global prompt unknown address", "stranger@x.io", targetPrompt, "global", false},
		{"missing prompt", "owner@x.io", targetPrompt, "nope", false},
		{"knowledge page known person", "known@x.io", targetKnowledgePage, "p1", true},
		{"knowledge page unknown address", "stranger@x.io", targetKnowledgePage, "p1", false},
		{"standalone known person", "known@x.io", targetStandalone, "", true},
		{"standalone unknown address", "stranger@x.io", targetStandalone, "", false},
		{"unknown target type", "owner@x.io", "bogus", "x", false},
		{"empty address", "  ", targetAsset, "a1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := r.CanOpen(ctx, tc.email, tc.kind, tc.id); got != tc.want {
				t.Errorf("CanOpen(%q, %s/%s) = %v; want %v", tc.email, tc.kind, tc.id, got, tc.want)
			}
		})
	}
}

// A signed-in administrator reads what is said about an asset and a collection
// as they open its page (#3626); nothing else opens to them by it.
func TestDecide_AnAdministratorInPerson(t *testing.T) {
	r := newReach(&fakeShares{}, &fakePages{})
	ada, joe := &access.User{UserID: "ada", Email: "ada@x.io", Roles: []string{"admin"}}, &access.User{UserID: "joe", Email: "joe@x.io"}
	for _, tc := range []struct {
		kind, id   string
		admin, joe Outcome
	}{
		{targetAsset, "a1", Open, Denied},
		{targetAsset, "gone", Missing, Missing},
		{targetCollection, "c1", Open, Denied},
	} {
		if got := r.Decide(context.Background(), ada, true, tc.kind, tc.id); got != tc.admin {
			t.Errorf("administrator, %s %s = %v; want %v", tc.kind, tc.id, got, tc.admin)
		}
		if got := r.Decide(context.Background(), joe, true, tc.kind, tc.id); got != tc.joe {
			t.Errorf("person without a share, %s %s = %v; want %v", tc.kind, tc.id, got, tc.joe)
		}
	}
}

func TestDecideOutcomes(t *testing.T) {
	ctx := context.Background()
	u := &access.User{UserID: "u", Email: "known@x.io"}
	r := newReach(&fakeShares{assetErr: errors.New("boom")}, &fakePages{err: errors.New("boom")})
	if got := r.Decide(ctx, u, true, targetAsset, "a1"); got != Failed {
		t.Errorf("share lookup failure = %v; want Failed", got)
	}
	if got := r.Decide(ctx, u, true, targetKnowledgePage, "p1"); got != Failed {
		t.Errorf("page lookup failure = %v; want Failed", got)
	}
	if got := r.Decide(ctx, u, true, "bogus", ""); got != BadTarget {
		t.Errorf("unknown kind = %v; want BadTarget", got)
	}
	if got := r.Decide(ctx, nil, true, targetAsset, "a1"); got != Failed {
		t.Errorf("no user = %v; want Failed", got)
	}
	var nilReach *Reach
	if nilReach.CanOpen(ctx, "a@x.io", targetAsset, "a1") {
		t.Error("a nil Reach admits nobody")
	}
	empty := New(Config{Access: access.New(access.Config{})})
	for _, kind := range []string{targetAsset, targetCollection, targetPrompt, targetKnowledgePage} {
		if got := empty.Decide(ctx, u, true, kind, "x"); got != Unavailable {
			t.Errorf("%s with no store = %v; want Unavailable", kind, got)
		}
	}
	deleted := time.Now()
	gonePage := newReach(&fakeShares{}, &fakePages{page: &knowledgepage.Page{ID: "p", DeletedAt: &deleted}})
	if got := gonePage.Decide(ctx, u, true, targetKnowledgePage, "p"); got != Missing {
		t.Errorf("deleted page = %v; want Missing", got)
	}
}

func TestEligibleAndFilter(t *testing.T) {
	shares := &fakeShares{byAsset: map[string][]portaldomain.Share{"a1": {
		{ID: "s2", AssetID: "a1", SharedWithPersona: "analyst", Permission: portaldomain.PermissionViewer},
	}}}
	r := newReach(shares, &fakePages{})
	got, err := r.Eligible(context.Background(), mention.Target{Type: targetAsset, ID: "a1"},
		[]string{"persona@x.io", "stranger@x.io", "owner@x.io"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "persona@x.io" || got[1] != "owner@x.io" {
		t.Errorf("Eligible = %v; want the persona-share recipient and the owner, in order", got)
	}
	if out := r.Filter(context.Background(), targetAsset, "a1", nil); out == nil || len(out) != 0 {
		t.Errorf("Filter(nil) = %#v; want an empty list", out)
	}
}

func TestPersonOf(t *testing.T) {
	r := newReach(&fakeShares{}, &fakePages{})
	p := r.personOf(context.Background(), " Persona@X.io ")
	if !p.Known || p.Persona != "analyst" || p.User.Email != "persona@x.io" {
		t.Errorf("personOf = %+v", p)
	}
	if p.User.UserID == "" {
		t.Error("a named person is judged under a non-empty id, so an id share with no id never matches")
	}
	noDir := New(Config{})
	if p := noDir.personOf(context.Background(), "a@x.io"); p.Known {
		t.Error("with no directory nobody is known")
	}
}

// KnownPerson is Person for an address the directory holds, and nil for one
// it does not, so the link guard can tell "no record" from "no roles".
func TestKnownPerson(t *testing.T) {
	r := newReach(&fakeShares{}, &fakePages{})
	u, persona := r.KnownPerson(context.Background(), "", " Persona@X.io ")
	if u == nil || u.Email != "persona@x.io" || persona != "analyst" || len(u.Roles) != 1 {
		t.Errorf("KnownPerson(recorded) = %+v, %q", u, persona)
	}
	if u, persona := r.KnownPerson(context.Background(), "", "stranger@x.io"); u != nil || persona != "" {
		t.Errorf("KnownPerson(unrecorded) = %+v, %q; want nil", u, persona)
	}
}

// Person judges a record's owner under the id and address it records, with
// the directory's roles; Access is the checker the decisions are made with.
func TestPersonAndAccess(t *testing.T) {
	r := newReach(&fakeShares{}, &fakePages{})
	u, persona := r.Person(context.Background(), "owner-sub", " Persona@X.io ")
	if u.UserID != "owner-sub" || u.Email != "persona@x.io" || persona != "analyst" || len(u.Roles) != 1 {
		t.Errorf("Person = %+v, %q", u, persona)
	}
	if u, persona := r.Person(context.Background(), "nobody-sub", ""); u.UserID != "nobody-sub" || persona != "" || u.Roles != nil {
		t.Errorf("Person with no address = %+v, %q", u, persona)
	}
	if r.Access() == nil || !r.Access().IsAdmin(&access.User{Roles: []string{"admin"}}) {
		t.Error("Access is the reach's checker")
	}
	if r.PersonaName([]string{"analyst"}) != "analyst" || New(Config{}).PersonaName([]string{"analyst"}) != "" {
		t.Error("PersonaName resolves through the configured resolver, and to nothing without one")
	}
}

// scopedPages answers a page to the readers it names, taken from the context
// as the page store takes them.
type scopedPages struct {
	knowledgepage.Store
	readers map[string]bool
}

func (s *scopedPages) Get(ctx context.Context, id string) (*knowledgepage.Page, error) {
	if middleware.GetPlatformContext(ctx) != nil {
		return nil, errors.New("read as the tool call's caller")
	}
	if u := access.GetUser(ctx); u == nil || !s.readers[u.Email] {
		return nil, knowledgepage.ErrNotFound
	}
	return &knowledgepage.Page{ID: id}, nil
}

// A named person is judged by the pages they read, whoever the context's
// caller is: the author of a message, a tool call's caller, or nobody.
func TestCanOpen_JudgesAPagesReaderNotTheContextsCaller(t *testing.T) {
	r := newReach(&fakeShares{}, nil)
	r.cfg.KnowledgePages = &scopedPages{readers: map[string]bool{"known@x.io": true}}
	bg := context.Background()
	for name, ctx := range map[string]context.Context{
		"background":            bg,
		"a reader's request":    access.ContextWithUser(bg, &access.User{Email: "known@x.io"}),
		"another's request":     access.ContextWithUser(bg, &access.User{Email: "owner@x.io"}),
		"a tool call's context": middleware.WithPlatformContext(bg, &middleware.PlatformContext{UserEmail: "known@x.io"}),
	} {
		if !r.CanOpen(ctx, "known@x.io", targetKnowledgePage, "p1") {
			t.Errorf("%s: the page's reader is refused", name)
		}
		if r.CanOpen(ctx, "owner@x.io", targetKnowledgePage, "p1") {
			t.Errorf("%s: a person who does not read the page is admitted", name)
		}
	}
}

func TestCallerOpens(t *testing.T) {
	r := newReach(&fakeShares{}, nil)
	r.cfg.KnowledgePages = &scopedPages{readers: map[string]bool{"new@x.io": true}}
	as := func(email string) context.Context {
		return access.ContextWithUser(context.Background(), &access.User{Email: email})
	}
	if ok, err := r.CallerOpens(as("new@x.io"), targetKnowledgePage, "p1"); err != nil || !ok {
		t.Errorf("a reader the directory does not hold yet = %v, %v; want true", ok, err)
	}
	if ok, err := r.CallerOpens(as("known@x.io"), targetKnowledgePage, "p1"); err != nil || ok {
		t.Errorf("a person who does not read the page = %v, %v; want false", ok, err)
	}
	if _, err := r.CallerOpens(context.Background(), targetKnowledgePage, "p1"); err == nil {
		t.Error("no caller must be an error, not an answer")
	}
}

// brokenDirectory is a directory that cannot be read.
type brokenDirectory struct{}

func (brokenDirectory) Get(context.Context, string) (*user.User, error) {
	return nil, errors.New("the database stopped")
}

// What is told to a person or kept from them for good tells "no" from a check
// that did not complete: of the page, or of who the person is (#3738).
func TestStillOpens(t *testing.T) {
	ctx := context.Background()
	r := newReach(&fakeShares{}, nil)
	pages := &scopedPages{readers: map[string]bool{"known@x.io": true}}
	r.cfg.KnowledgePages = pages
	const spaced = " KNOWN@x.io"
	for email, want := range map[string]bool{"known@x.io": true, spaced: true, "owner@x.io": false, "nobody@x.io": false, "": false} {
		if got, err := r.StillOpens(ctx, email, targetKnowledgePage, "p1"); err != nil || got != want {
			t.Errorf("%q = %v, %v; want %v", email, got, err, want)
		}
	}
	r.cfg.KnowledgePages = &fakePages{err: errors.New("the database stopped")}
	if _, err := r.StillOpens(ctx, "known@x.io", targetKnowledgePage, "p1"); err == nil {
		t.Error("a page that could not be read is an answer")
	}
	r.cfg.KnowledgePages = &fakePages{err: knowledgepage.ErrNotFound}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: []string{}, Err: errors.New("the database stopped")}
	})
	_, err := r.StillOpens(ctx, "known@x.io", targetKnowledgePage, "p1")
	knowledgepage.SetProjectScope(nil)
	if err == nil {
		t.Error("a page hidden because the reader's projects could not be read is an answer")
	}
	r.cfg.KnowledgePages, r.cfg.Directory = pages, brokenDirectory{}
	if _, err := r.StillOpens(ctx, "known@x.io", targetKnowledgePage, "p1"); err == nil {
		t.Error("a person who could not be read is an answer")
	}
	if r.CanOpen(ctx, "known@x.io", targetKnowledgePage, "p1") {
		t.Error("CanOpen admits a person who could not be read")
	}
}

// The topics of a project are for whoever opens the project, judged as the
// person asked about, and to anybody else the project is not there (#3597). A
// team that could not be read is no answer.
func TestProject(t *testing.T) {
	defer knowledgepage.SetProjectScope(nil)
	var down error
	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		u := access.GetUser(ctx)
		return knowledgepage.ProjectAccess{Projects: map[string][]string{"known@x.io": {"prj_1"}}[u.Email], All: u.Email == "owner@x.io", Err: down}
	})
	r := newReach(&fakeShares{}, nil)
	bg := access.ContextWithUser(context.Background(), &access.User{Email: "known@x.io"})
	for _, c := range []struct {
		email, project string
		want           bool
	}{
		{"known@x.io", "prj_1", true},
		{"known@x.io", "prj_2", false},
		{"known@x.io", "", false},
		{"owner@x.io", "prj_2", true},
		{"nobody@x.io", "prj_1", false},
	} {
		if got := r.CanOpen(bg, c.email, targetProject, c.project); got != c.want {
			t.Errorf("CanOpen(%s, %s) = %v; want %v", c.email, c.project, got, c.want)
		}
		if got, err := r.StillOpens(bg, c.email, targetProject, c.project); err != nil || got != c.want {
			t.Errorf("StillOpens(%s, %s) = %v, %v; want %v", c.email, c.project, got, err, c.want)
		}
	}
	u := &access.User{Email: "known@x.io"}
	if got := r.Decide(bg, u, true, targetProject, "prj_2"); got != Missing {
		t.Errorf("a project they are not on = %v; want Missing", got)
	}
	down = errors.New("the database stopped")
	if got := r.Decide(bg, u, true, targetProject, "prj_1"); got != Failed {
		t.Errorf("a team that is not read = %v; want Failed", got)
	}
	if _, err := r.StillOpens(bg, "known@x.io", targetProject, "prj_1"); err == nil {
		t.Error("a team that is not read is an answer")
	}
}
