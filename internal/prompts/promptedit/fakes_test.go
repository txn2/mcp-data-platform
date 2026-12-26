package promptedit

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var (
	errDown = errors.New("db down")
	// day is when the prompts of a test were written.
	day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
)

// library is a prompt store in memory that refuses what the PostgreSQL store
// refuses: a write based on an older state, a taken name, a text that needs a
// review, and a request approved by somebody who does not say what they read.
type library struct {
	prompt.Store // what nothing here calls

	mu       sync.Mutex
	prompts  map[string]*prompt.Prompt
	versions map[string][]prompt.Version
	writes   int
	// fail is the error of a method, by its name.
	fail map[string]error
	// meanwhile runs once, before the next write: what somebody else saves.
	meanwhile func(l *library)
}

func (l *library) first(match func(p *prompt.Prompt) bool) *prompt.Prompt {
	for _, p := range l.prompts {
		if match(p) {
			out := *p
			return &out
		}
	}
	return nil
}

func (l *library) Get(_ context.Context, name string) (*prompt.Prompt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.first(func(p *prompt.Prompt) bool { return p.Name == name && p.Scope != prompt.ScopePersonal }), l.fail["Get"]
}

func (l *library) GetPersonal(_ context.Context, owner, name string) (*prompt.Prompt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.first(func(p *prompt.Prompt) bool {
		return p.Name == name && p.Scope == prompt.ScopePersonal && strings.EqualFold(p.OwnerEmail, owner)
	}), l.fail["GetPersonal"]
}

func (l *library) GetByID(_ context.Context, id string) (*prompt.Prompt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["GetByID"]; err != nil {
		return nil, err
	}
	return l.first(func(p *prompt.Prompt) bool { return p.ID == id }), nil
}

func (l *library) Create(_ context.Context, p *prompt.Prompt) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["Create"]; err != nil {
		return err
	}
	p.ID, p.Version = "new-1", 1
	return l.save(p)
}

func (l *library) DeleteByID(_ context.Context, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["DeleteByID"]; err != nil {
		return err
	}
	delete(l.prompts, id)
	return nil
}

func (l *library) save(p *prompt.Prompt) error {
	for id, other := range l.prompts {
		sameOwner := strings.EqualFold(other.OwnerEmail, p.OwnerEmail)
		personal, otherPersonal := p.Scope == prompt.ScopePersonal, other.Scope == prompt.ScopePersonal
		if id != p.ID && other.Name == p.Name && personal == otherPersonal && (!personal || sameOwner) {
			return prompt.ErrNameTaken
		}
	}
	l.writes++
	p.UpdatedAt = day.Add(time.Duration(l.writes) * time.Hour)
	kept := *p
	l.prompts[p.ID] = &kept
	return nil
}

// held is the prompt a write is about, when the write may be made.
func (l *library) held(ctx context.Context, id string) (*prompt.Prompt, error) {
	if hook := l.meanwhile; hook != nil {
		l.meanwhile = nil
		hook(l)
	}
	now := l.prompts[id]
	if now == nil {
		return nil, sql.ErrNoRows
	}
	return now, basedon.Check(ctx, now.BaseVersion(), "dana@example.com", now.UpdatedAt)
}

func (l *library) write(ctx context.Context, p *prompt.Prompt) error {
	now, err := l.held(ctx, p.ID)
	if err != nil {
		return err
	}
	if _, read := basedon.Version(ctx); !read && prompt.ApprovesRequest(now, p) {
		return prompt.Unread(now)
	}
	if prompt.RequiresReview(now, p) {
		return prompt.ErrVersionConflict
	}
	return l.save(p)
}

func (l *library) Update(ctx context.Context, p *prompt.Prompt) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["Update"]; err != nil {
		return err
	}
	return l.write(ctx, p)
}

func (l *library) UpdateWithVersion(ctx context.Context, p *prompt.Prompt, _ string) error {
	return l.Update(ctx, p)
}

func (l *library) CreateDraftVersion(_ context.Context, id string, proposed *prompt.Prompt, author string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(l.versions[id]) + 1
	l.versions[id] = append(l.versions[id], prompt.Version{
		PromptID: id, Version: n, Content: proposed.Content, Arguments: proposed.Arguments, Author: author, Status: prompt.VersionStatusDraft, Note: proposed.Note,
	})
	return n, nil
}

func (l *library) ListVersions(_ context.Context, id string) ([]prompt.Version, error) {
	return l.versions[id], nil
}

func (l *library) GetVersion(_ context.Context, id string, n int) (*prompt.Version, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["GetVersion"]; err != nil {
		return nil, err
	}
	if n < 1 || n > len(l.versions[id]) {
		return nil, nil //nolint:nilnil // the store's answer for a version that is not there
	}
	out := l.versions[id][n-1]
	return &out, nil
}

func (l *library) ApproveVersion(ctx context.Context, id string, n int, by string) (*prompt.Prompt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["ApproveVersion"]; err != nil {
		return nil, err
	}
	now, err := l.held(ctx, id)
	if err != nil {
		return nil, err
	}
	v := &l.versions[id][n-1]
	if v.Status != prompt.VersionStatusDraft {
		return nil, prompt.ErrVersionConflict
	}
	at := day
	v.Status, v.ApprovedBy, v.ApprovedAt = prompt.VersionStatusApplied, by, &at
	now.Content, now.Arguments, now.Version = v.Content, v.Arguments, n
	return now, nil
}

func (l *library) RejectVersion(_ context.Context, id string, n int, by, reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := &l.versions[id][n-1]
	v.Status, v.RefusedBy, v.Refusal = prompt.VersionStatusRejected, by, reason
	return nil
}

func (l *library) ChangeRequest(ctx context.Context, id string, change func(p *prompt.Prompt) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fail["ChangeRequest"]; err != nil {
		return err
	}
	before, err := l.held(ctx, id)
	if err != nil {
		return err
	}
	after := *before
	if err := change(&after); err != nil {
		return err
	}
	if _, read := basedon.Version(ctx); !read && prompt.ApprovesRequest(before, &after) {
		return prompt.Unread(before)
	}
	return l.save(&after)
}

// shares is the shares that were made and ended.
type shares struct {
	made    []*portaldomain.Share
	revoked []string
	err     error
}

func (s *shares) Insert(_ context.Context, share *portaldomain.Share) error {
	if s.err == nil {
		s.made = append(s.made, share)
	}
	return s.err
}

func (s *shares) Revoke(_ context.Context, id string) error {
	s.revoked = append(s.revoked, id)
	return s.err
}

// served is the names assistants find prompts by.
type served struct {
	mu    sync.Mutex
	names map[string]bool
}

func (s *served) RegisterRuntimePrompt(p *prompt.Prompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names[p.Name] = true
}

func (s *served) UnregisterRuntimePrompt(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.names, name)
}

// links is the files of each prompt.
type links struct {
	prompt.AttachmentStore
	of  map[string][]string
	err error
}

func (l *links) Attach(_ context.Context, a prompt.Attachment) error {
	if l.err == nil {
		l.of[a.PromptID] = append(l.of[a.PromptID], a.ResourceID)
	}
	return l.err
}

func (l *links) ListByPrompt(_ context.Context, id string) ([]prompt.Attachment, error) {
	out := make([]prompt.Attachment, 0, len(l.of[id]))
	for _, r := range l.of[id] {
		out = append(out, prompt.Attachment{PromptID: id, ResourceID: r})
	}
	return out, l.err
}

// files is the managed files, by their id.
type files struct {
	resource.Store
	of  map[string]*resource.Resource
	err error
}

func (f *files) Get(_ context.Context, id string) (*resource.Resource, error) {
	if f.err != nil {
		return nil, f.err
	}
	if res := f.of[id]; res != nil {
		return res, nil
	}
	return nil, sql.ErrNoRows
}

// groups is the collections there are.
type groups struct {
	prompt.CollectionStore
	ids []string
	err error
}

func (g *groups) GetCollection(_ context.Context, id string) (*prompt.Collection, error) {
	if g.err != nil || !slices.Contains(g.ids, id) {
		return nil, g.err
	}
	return &prompt.Collection{ID: id}, nil
}

const (
	lena     = "lena@example.com"
	sam      = "sam@example.com"
	theirs   = "11111111-0000-4000-8000-000000000001" // a draft of lena's
	shared   = "11111111-0000-4000-8000-000000000002" // of lena's too, in the library
	forStaff = "11111111-0000-4000-8000-000000000003" // approved for store managers
)

var (
	owner = Actor{UserID: "u-lena", Email: lena, Persona: "store-managers", Claims: resource.Claims{Sub: "u-lena", Email: lena, Personas: []string{"store-managers"}}}
	other = Actor{UserID: "u-sam", Email: sam, Persona: "analysts", Claims: resource.Claims{Sub: "u-sam", Email: sam, Personas: []string{"analysts"}}}
	admin = Actor{UserID: "u-ada", Email: "ada@example.com", Persona: "admin", Admin: true, Claims: resource.Claims{Sub: "u-ada", Email: "ada@example.com", IsAdmin: true}}
)

// desk is a service over the fakes.
type desk struct {
	*Service
	store  *library
	shares *shares
	served *served
	links  *links
	files  *files
	groups *groups
	db     sqlmock.Sqlmock
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	of := func(id, name, scope, status string) *prompt.Prompt {
		return &prompt.Prompt{
			ID: id, Name: name, DisplayName: "Prompt " + name, Content: "Sum up " + name + ".", OwnerEmail: lena, Scope: scope, Status: status,
			Source: prompt.SourceOperator, Enabled: true, Version: 1, UpdatedAt: day, Personas: []string{}, Tags: []string{}, Arguments: []prompt.Argument{},
		}
	}
	d := &desk{
		store: &library{
			prompts: map[string]*prompt.Prompt{
				theirs:   of(theirs, "weekly", prompt.ScopePersonal, prompt.StatusDraft),
				shared:   of(shared, "monthly", prompt.ScopeGlobal, prompt.StatusApproved),
				forStaff: of(forStaff, "stock", prompt.ScopePersona, prompt.StatusApproved),
			},
			versions: map[string][]prompt.Version{}, fail: map[string]error{},
		},
		shares: &shares{}, served: &served{names: map[string]bool{"monthly": true, "stock": true}},
		links: &links{of: map[string][]string{}}, groups: &groups{ids: []string{"col-1"}},
		files: &files{of: map[string]*resource.Resource{
			"for-all": {ID: "for-all", DisplayName: "Price list", Scope: resource.ScopeGlobal},
			"own":     {ID: "own", DisplayName: "Notes", Scope: resource.ScopeUser, ScopeID: "u-lena"},
			"staff":   {ID: "staff", DisplayName: "Rota", Scope: resource.ScopePersona, ScopeID: "store-managers"},
		}},
		db: mock,
	}
	d.store.prompts[forStaff].Personas = []string{"store-managers"}
	d.store.versions[shared] = []prompt.Version{{PromptID: shared, Version: 1, Content: "Sum up monthly.", Status: prompt.VersionStatusApplied}}
	d.Service = &Service{
		DB: db, Store: d.store, Collections: d.groups, Attachments: d.links, Files: d.files, Shares: d.shares, Registrar: d.served,
		PersonaExists: func(name string) bool { return name == "store-managers" || name == "analysts" },
		IsAdmin:       func(context.Context) bool { return true },
	}
	return d
}

// signsIn answers that a person can sign in, or that nobody has the address.
func (d *desk) signsIn(email string, there bool) {
	rows := sqlmock.NewRows([]string{"email"})
	if there {
		rows.AddRow(email)
	}
	d.db.ExpectQuery("SELECT u.email FROM users").WithArgs(email).WillReturnRows(rows)
}

// readTheirs is ctx of somebody who read the prompt theirs as it is now.
func (d *desk) readTheirs() context.Context {
	return basedon.With(context.Background(), d.store.prompts[theirs].BaseVersion())
}

// refused checks a refusal with its status, its field and a part of its words.
func refused(t *testing.T, err error, status int, field, says string) {
	t.Helper()
	var got *RefusedError
	require.ErrorAs(t, err, &got)
	require.Equal(t, status, got.Status, got.Msg)
	require.Equal(t, field, got.Field, got.Msg)
	require.Contains(t, got.Msg, says)
}
