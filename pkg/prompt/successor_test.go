package prompt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

var errDown = errors.New("db down")

// shelf is a store of a few prompts, read as the real one reads them.
type shelf struct {
	plainStore
	prompts []Prompt
	fail    map[string]error
}

func (s *shelf) first(method string, is func(p *Prompt) bool) (*Prompt, error) {
	if err := s.fail[method]; err != nil {
		return nil, err
	}
	for _, p := range s.prompts {
		if is(&p) {
			return &p, nil
		}
	}
	return nil, nil //nolint:nilnil // interface contract
}

func (s *shelf) Get(_ context.Context, name string) (*Prompt, error) {
	return s.first("Get", func(p *Prompt) bool { return p.Scope != ScopePersonal && p.Name == name })
}

func (s *shelf) GetPersonal(_ context.Context, owner, name string) (*Prompt, error) {
	return s.first("GetPersonal", func(p *Prompt) bool { return p.Scope == ScopePersonal && p.OwnerEmail == owner && p.Name == name })
}

func (s *shelf) GetByID(_ context.Context, id string) (*Prompt, error) {
	return s.first("GetByID", func(p *Prompt) bool { return p.ID == id })
}

const lena, sam = "lena@example.com", "sam@example.com"

func aShelf() *shelf {
	return &shelf{fail: map[string]error{}, prompts: []Prompt{
		{ID: "1", Name: "weekly", Scope: ScopeGlobal, OwnerEmail: lena, Status: StatusApproved},
		{ID: "2", Name: "weekly-2", Scope: ScopeGlobal, OwnerEmail: sam, Status: StatusApproved},
		{ID: "3", Name: "waiting", Scope: ScopeGlobal, OwnerEmail: sam, Status: StatusDraft},
		{ID: "4", Name: "mine", Scope: ScopePersonal, OwnerEmail: lena, Status: StatusApproved},
		{ID: "5", Name: "mine-2", Scope: ScopePersonal, OwnerEmail: lena, Status: StatusApproved},
		{ID: "6", Name: "theirs", Scope: ScopePersonal, OwnerEmail: sam, Status: StatusApproved},
	}}
}

func TestWhichPromptTakesThePlace(t *testing.T) {
	s := aShelf()
	shared, own := &s.prompts[0], &s.prompts[3]
	for _, tt := range []struct {
		name, named string
		of          *Prompt
		want, says  string
	}{
		{"one of the library by its name", "weekly-2", shared, "2", ""},
		{"one of the library by its id", "2", shared, "2", ""},
		{"a shared one for a personal one", "weekly", own, "1", ""},
		{"another of the same owner", "mine-2", own, "5", ""},
		{"a personal one for a shared one", "mine", shared, "", "everyone who has this one can open"},
		{"a personal one of somebody else", "6", own, "", "everyone who has this one can open"},
		{"one that is not there", "gone", shared, "", `no prompt "gone"`},
		{"itself", "weekly", shared, "", "cannot replace itself"},
		{"one that is not approved", "waiting", shared, "", "is not approved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Successor(context.Background(), s, tt.of, tt.named)
			if tt.says != "" {
				require.ErrorIs(t, err, ErrNoSuccessor)
				assert.ErrorContains(t, err, tt.says)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.ID)
		})
	}
	for _, method := range []string{"Get", "GetPersonal", "GetByID"} {
		s.fail = map[string]error{method: errDown}
		_, err := Successor(context.Background(), s, shared, "gone")
		require.ErrorIs(t, err, errDown, method)
		assert.NotErrorIs(t, err, ErrNoSuccessor, "a store that is down is not a wrong choice")
	}
}

func TestAReplacedPromptKeepsWhichOneTookItsPlace(t *testing.T) {
	s := aShelf()
	before := s.prompts[0]
	after := before
	after.Status, after.SupersededBy = StatusSuperseded, "2"
	require.NoError(t, LinkSuccessor(context.Background(), s, &before, &after))
	assert.Equal(t, []string{"weekly-2", "2"}, []string{after.SupersededBy, after.SupersededByID}, "its name is shown, and its id outlives a new name")

	after.SupersededBy = "gone"
	require.ErrorIs(t, LinkSuccessor(context.Background(), s, &before, &after), ErrNoSuccessor)
	// One replaced before keeps its answer, also when that prompt is gone since.
	was := after
	require.NoError(t, LinkSuccessor(context.Background(), s, &was, &after))
	assert.Equal(t, "gone", after.SupersededBy)
	none := before
	none.Status = StatusSuperseded
	require.NoError(t, LinkSuccessor(context.Background(), s, &before, &none), "replaced by none that is named")
	assert.Empty(t, none.SupersededByID)
}

func TestARefusedRequestSaysWhoAndWhy(t *testing.T) {
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	p := Prompt{Scope: ScopePersonal, ReviewRequested: true, RequestedScope: ScopeGlobal, RequestMessage: "please"}
	p.RefusePromotion("ada@example.com", "Name the table.", at)
	assert.Equal(t, []any{"ada@example.com", "Name the table.", &at}, []any{p.RefusedBy, p.Refusal, p.RefusedAt})
	assert.False(t, p.ReviewRequested)
	assert.Empty(t, p.RequestedScope)
	assert.Equal(t, ScopePersonal, p.Scope)
}

func TestAnApprovalNeedsTheVersionThatWasRead(t *testing.T) {
	p := &Prompt{Version: 4, RequestedVersion: 4}
	assert.ErrorContains(t, Unread(p), "send the version you read")
	p.Version = 5
	refused := Unread(p)
	assert.ErrorContains(t, refused, "changed after it was offered")
	assert.Equal(t, []int{4, 5}, []int{refused.Asked, refused.Current})
	p.RequestedVersion = 0
	assert.ErrorContains(t, Unread(p), "send the version you read", "a request of the release before does not name one")

	personal, shared := &Prompt{Scope: ScopePersonal, ReviewRequested: true}, &Prompt{Scope: ScopeGlobal}
	assert.True(t, ApprovesRequest(personal, shared))
	assert.False(t, ApprovesRequest(personal, personal))
	assert.False(t, ApprovesRequest(&Prompt{Scope: ScopePersonal}, shared), "nobody asked")
}

func TestWhatAnAssistantIsTold(t *testing.T) {
	assert.Contains(t, NotAsRead(Unread(&Prompt{Version: 1})), "waits for an administrator")
	read := (&Prompt{UpdatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}).BaseVersion()
	stale := basedon.Check(basedon.With(context.Background(), read), "2026-12-24T09:00:00Z", sam, time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC))
	require.Error(t, stale)
	assert.Contains(t, NotAsRead(stale), "get the prompt again")
	assert.Empty(t, NotAsRead(errDown))
}

// asks is a store that changes a request itself.
type asks struct {
	shelf
	err error
}

func (s *asks) ChangeRequest(_ context.Context, _ string, change func(p *Prompt) error) error {
	if s.err != nil {
		return s.err
	}
	return change(&s.prompts[0])
}

func TestTheRequestOfAPromptIsChanged(t *testing.T) {
	offer := func(p *Prompt) error { p.ReviewRequested = true; return nil }
	refuse := func(*Prompt) error { return errDown }
	ctx := context.Background()

	own := &asks{shelf: *aShelf()}
	require.NoError(t, ChangeRequest(ctx, own, "1", offer))
	assert.True(t, own.prompts[0].ReviewRequested)
	assert.Nil(t, own.updated, "the whole prompt is not written over")
	require.ErrorIs(t, ChangeRequest(ctx, own, "1", refuse), errDown)
	own.err = errDown
	require.ErrorIs(t, ChangeRequest(ctx, own, "1", offer), errDown)

	plain := aShelf()
	require.NoError(t, ChangeRequest(ctx, plain, "4", offer))
	require.NotNil(t, plain.updated)
	assert.Equal(t, "4", plain.updated.ID)
	assert.True(t, plain.updated.ReviewRequested)
	plain.updated = nil
	require.ErrorIs(t, ChangeRequest(ctx, plain, "4", refuse), errDown)
	assert.Nil(t, plain.updated, "a change that is refused writes nothing")
	require.ErrorContains(t, ChangeRequest(ctx, plain, "9", offer), "not found")
	plain.err = errDown
	require.ErrorIs(t, ChangeRequest(ctx, plain, "4", offer), errDown)
	plain.fail["GetByID"] = errDown
	require.ErrorIs(t, ChangeRequest(ctx, plain, "4", offer), errDown)
}

func TestATextThatLeavesTheLibraryNeedsNoReview(t *testing.T) {
	before, after := approvedGlobal(), approvedGlobal()
	after.Content, after.Scope = "new", ScopePersonal
	assert.False(t, RequiresReview(before, after))
	before.Scope = ScopePersonal
	assert.False(t, RequiresReview(before, after))
}

func TestAnEditKeepsTheVersionItWasReadIn(t *testing.T) {
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	before, after := approvedGlobal(), approvedGlobal()
	before.UpdatedAt = at
	s := &reads{}
	_, err := ApplyEdit(context.Background(), s, before, after, lena)
	require.NoError(t, err)
	assert.Equal(t, before.BaseVersion(), s.from, "a change somebody made meanwhile is not undone")
	_, err = ApplyEdit(basedon.With(context.Background(), "as the page read it"), s, before, after, lena)
	require.NoError(t, err)
	assert.Equal(t, "as the page read it", s.from)
	waits := *before
	waits.Scope, waits.ReviewRequested = ScopePersonal, true
	_, err = ApplyEdit(context.Background(), s, &waits, after, lena)
	require.NoError(t, err)
	assert.Empty(t, s.from, "nobody has said that they read a request they approve")
}

// reads keeps the version its last write was said to begin from.
type reads struct {
	plainStore
	from string
}

func (s *reads) Update(ctx context.Context, _ *Prompt) error {
	s.from, _ = basedon.Version(ctx)
	return nil
}

func TestTheNameAndTheDescriptionOfACollectionAreBounded(t *testing.T) {
	long := strings.Repeat("\u00e9", maxCollectionDescriptionLength)
	require.NoError(t, ValidateCollectionDescription(long), "counted in letters, not in bytes")
	require.ErrorContains(t, ValidateCollectionDescription(long+"x"), "at most")
}
