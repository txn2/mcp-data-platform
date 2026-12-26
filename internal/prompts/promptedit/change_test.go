package promptedit

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// readAll is the versions of prompts as a person read them.
func (d *desk) readAll(ids ...string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		out[" "+strings.ToUpper(id)] = d.store.prompts[id].BaseVersion()
	}
	return out
}

// reasons is why each prompt was left out.
func reasons(c *Changed) map[string]string {
	out := map[string]string{}
	for _, s := range c.Skipped {
		out[s.ID] = s.Reason
	}
	return out
}

func TestAChangeOfManyIsCheckedFirst(t *testing.T) {
	many := make([]string, bulkroute.MaxItems+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	one := []string{theirs}
	for name, tc := range map[string]struct {
		who    Actor
		action string
		ids    []string
		args   Args
		status int
		field  string
		says   string
	}{
		"none":               {admin, ActionOff, []string{" ", ""}, Args{}, http.StatusBadRequest, "ids", "between 1 and 500"},
		"too many":           {admin, ActionOff, many, Args{}, http.StatusBadRequest, "ids", "between 1 and 500"},
		"no such action":     {admin, "burn", one, Args{}, http.StatusBadRequest, "action", "“burn”"},
		"a member's no":      {owner, ActionOff, one, Args{}, http.StatusForbidden, "", "Only an administrator"},
		"no such collection": {owner, ActionCollection, one, Args{CollectionID: "col-9"}, http.StatusBadRequest, "collection_id", "This collection no longer exists"},
		"nobody":             {admin, ActionOwner, one, Args{}, http.StatusBadRequest, "owner", "Select a person"},
		"no people":          {admin, ActionPeople, one, Args{Scope: "all"}, http.StatusBadRequest, "scope", "Select who"},
		"no persona":         {admin, ActionPeople, one, Args{Scope: prompt.ScopePersona}, http.StatusBadRequest, "personas", "at least one"},
		"no replacement":     {admin, ActionReplace, one, Args{}, http.StatusBadRequest, "by", "Select a prompt"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newDesk(t).Change(context.Background(), tc.who, tc.action, tc.ids, tc.args)
			refused(t, err, tc.status, tc.field, tc.says)
		})
	}
}

func TestAMemberDeletesOnlyTheirOwn(t *testing.T) {
	d := newDesk(t)
	got, err := d.Change(context.Background(), owner, ActionDelete, []string{" " + strings.ToUpper(theirs), theirs, shared, "gone"}, Args{})
	require.NoError(t, err)
	assert.Equal(t, 3, got.Requested, "one named twice is one")
	assert.Equal(t, []string{theirs}, got.Applied)
	assert.Equal(t, map[string]string{shared: "Only an administrator can edit prompts in the library.", "gone": bulkroute.ReasonHidden}, reasons(got))
	assert.Nil(t, got.Undo, "what is deleted does not come back")
	assert.NotContains(t, d.store.prompts, theirs)

	got, err = d.Change(context.Background(), other, ActionDelete, []string{forStaff}, Args{})
	require.NoError(t, err)
	assert.Equal(t, bulkroute.ReasonHidden, reasons(got)[forStaff], "the same words as for one that is not there")
}

func TestPromptsAreSwitchedOffAndTheStepIsKept(t *testing.T) {
	d := newDesk(t)
	d.Register(undo.New(d.DB))
	d.store.prompts[forStaff].Enabled = false
	d.db.ExpectExec("INSERT INTO undo_steps").
		WithArgs(sqlmock.AnyArg(), undoKind, ActionOff, admin.Email, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	got, err := d.Change(context.Background(), admin, ActionOff, []string{shared, forStaff}, Args{})
	require.NoError(t, err)
	assert.Equal(t, []string{shared}, got.Applied)
	assert.Equal(t, "It is already off.", reasons(got)[forStaff])
	assert.NotNil(t, got.Undo)
	assert.False(t, d.store.prompts[shared].Enabled)
	assert.False(t, d.served.names["monthly"], "assistants do not find it any more")

	d.db.ExpectExec("INSERT INTO undo_steps").WillReturnError(errDown)
	got, err = d.Change(context.Background(), admin, ActionOn, []string{shared}, Args{})
	require.NoError(t, err, "the change was made")
	assert.Nil(t, got.Undo, "and nothing is offered that cannot be kept")
	assert.True(t, d.served.names["monthly"])
	require.NoError(t, d.db.ExpectationsWereMet())
}

func TestTheLifeOfAPrompt(t *testing.T) {
	d := newDesk(t)
	do := func(action string, args Args, ids ...string) *Changed {
		t.Helper()
		got, err := d.Change(context.Background(), admin, action, ids, args)
		require.NoError(t, err)
		return got
	}
	got := do(ActionOutdated, Args{}, shared, theirs)
	assert.Equal(t, prompt.StatusDeprecated, d.store.prompts[shared].Status)
	assert.Equal(t, "It is a draft.", reasons(got)[theirs])

	assert.Equal(t, map[string]string{shared: "Review it first.", forStaff: "It is already approved."}, reasons(do(ActionAgain, Args{}, shared, forStaff)))
	do(ActionAgain, Args{Versions: d.readAll(shared)}, shared)
	assert.Equal(t, prompt.StatusApproved, d.store.prompts[shared].Status)

	d.store.prompts[theirs].ReviewRequested = true
	assert.Equal(t, "It has a pending request. Review the request first.", reasons(do(ActionApprove, Args{}, theirs))[theirs])
	d.store.prompts[theirs].ReviewRequested = false
	do(ActionApprove, Args{Versions: d.readAll(theirs)}, theirs)
	assert.Equal(t, []string{prompt.StatusApproved, admin.Email}, []string{d.store.prompts[theirs].Status, d.store.prompts[theirs].ApprovedBy})
}

func TestOnePromptThatIsNotAsReadIsAnError(t *testing.T) {
	d := newDesk(t)
	d.store.prompts[shared].Status, d.store.prompts[forStaff].Status = prompt.StatusDeprecated, prompt.StatusDeprecated
	_, err := d.Change(context.Background(), admin, ActionAgain, []string{shared}, Args{})
	var unread *basedon.NewerError
	require.ErrorAs(t, err, &unread)

	old := map[string]string{shared: "2020-01-01T00:00:00Z", forStaff: d.store.prompts[forStaff].BaseVersion()}
	_, err = d.Change(context.Background(), admin, ActionAgain, []string{shared}, Args{Versions: old})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)

	got, err := d.Change(context.Background(), admin, ActionAgain, []string{shared, forStaff}, Args{Versions: old})
	require.NoError(t, err)
	assert.Equal(t, []string{forStaff}, got.Applied)
	assert.Equal(t, "dana@example.com has changed the prompt since you opened it. Reload and review it first.", reasons(got)[shared])
	assert.Equal(t, "The prompt has been changed since you opened it. Reload and review it first.", notAsRead(&basedon.StaleError{}))
}

func TestPromptsGoToACollection(t *testing.T) {
	d := newDesk(t)
	got, err := d.Change(context.Background(), owner, ActionCollection, []string{theirs}, Args{CollectionID: "col-1"})
	require.NoError(t, err)
	assert.Equal(t, []string{theirs}, got.Applied, "a member files their own prompts")
	assert.Equal(t, "col-1", d.store.prompts[theirs].CollectionID)
	got, err = d.Change(context.Background(), admin, ActionCollection, []string{theirs, shared}, Args{CollectionID: "col-1"})
	require.NoError(t, err)
	assert.Equal(t, "It is already in this collection.", reasons(got)[theirs])
	got, err = d.Change(context.Background(), admin, ActionCollection, []string{theirs, forStaff}, Args{})
	require.NoError(t, err)
	assert.Equal(t, "It is not in a collection.", reasons(got)[forStaff])
	assert.Empty(t, d.store.prompts[theirs].CollectionID)
}

func TestPromptsGetAnotherOwner(t *testing.T) {
	d := newDesk(t)
	d.store.prompts["same"] = &prompt.Prompt{ID: "same", Name: "weekly", OwnerEmail: "kim@example.com", Scope: prompt.ScopePersonal, UpdatedAt: day}
	d.store.prompts["his"] = &prompt.Prompt{ID: "his", Name: "his", OwnerEmail: sam, Scope: prompt.ScopePersonal, UpdatedAt: day}
	d.signsIn(sam, true)
	got, err := d.Change(context.Background(), admin, ActionOwner, []string{theirs, shared, "his"}, Args{Owner: sam, KeepAccess: true})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{theirs, shared}, got.Applied)
	assert.Equal(t, "This person is already the owner.", reasons(got)["his"])
	require.Len(t, d.shares.made, 1, "the library needs no share")
	assert.Equal(t, lena, d.shares.made[0].SharedWithEmail)

	d.signsIn(sam, true)
	got, err = d.Change(context.Background(), admin, ActionOwner, []string{"same"}, Args{Owner: sam})
	require.NoError(t, err)
	assert.Contains(t, reasons(got)["same"], "has a prompt with the same name")
}

func TestPromptsAreForOtherPeople(t *testing.T) {
	d := newDesk(t)
	args := Args{Scope: prompt.ScopePersona, Personas: []string{"store-managers"}}
	got, err := d.Change(context.Background(), admin, ActionPeople, []string{theirs, shared, forStaff}, args)
	require.NoError(t, err)
	assert.Equal(t, []string{shared}, got.Applied)
	assert.Equal(t, []string{"store-managers"}, d.store.prompts[shared].Personas)
	assert.Equal(t, map[string]string{theirs: "It is a draft. Review it first.", forStaff: "It is already available to these people."}, reasons(got))

	args.Versions = d.readAll(theirs)
	got, err = d.Change(context.Background(), admin, ActionPeople, []string{theirs}, args)
	require.NoError(t, err)
	assert.Equal(t, []string{theirs}, got.Applied, "one draft that was read goes to them, approved")
	assert.Equal(t, prompt.StatusApproved, d.store.prompts[theirs].Status)
}

// The administrator who gives a prompt to others is its approver, also when
// somebody else approved an earlier text of it. An outdated one stays outdated.
func TestWhoGivesAPromptToOthersApprovedIt(t *testing.T) {
	for status, approver := range map[string]string{prompt.StatusApproved: admin.Email, prompt.StatusDeprecated: lena} {
		d := newDesk(t)
		d.store.prompts[theirs].Status, d.store.prompts[theirs].ApprovedBy = status, lena
		got, err := d.Change(context.Background(), admin, ActionPeople, []string{theirs}, Args{Scope: prompt.ScopeGlobal, Versions: d.readAll(theirs)})
		require.NoError(t, err)
		require.Equal(t, []string{theirs}, got.Applied)
		assert.Equal(t, []string{prompt.ScopeGlobal, status, approver},
			[]string{d.store.prompts[theirs].Scope, d.store.prompts[theirs].Status, d.store.prompts[theirs].ApprovedBy})
	}
}

func TestAPromptTakesThePlaceOfAnother(t *testing.T) {
	d := newDesk(t)
	d.store.prompts[shared].ReviewRequested = true
	got, err := d.Change(context.Background(), admin, ActionReplace, []string{shared}, Args{By: "stock"})
	require.NoError(t, err)
	assert.Equal(t, []string{shared}, got.Applied)
	old := d.store.prompts[shared]
	assert.Equal(t, []string{prompt.StatusSuperseded, "stock", forStaff}, []string{old.Status, old.SupersededBy, old.SupersededByID})
	assert.False(t, old.ReviewRequested)

	for by, says := range map[string]string{"stock": "a prompt cannot replace itself", "weekly": "that everyone who has this one can open", "nothing": "there is no prompt"} {
		got, err = d.Change(context.Background(), admin, ActionReplace, []string{forStaff}, Args{By: by})
		require.NoError(t, err)
		assert.Contains(t, reasons(got)[forStaff], says, by)
		assert.NotContains(t, reasons(got)[forStaff], prompt.ErrNoSuccessor.Error())
	}
	got, err = d.Change(context.Background(), admin, ActionReplace, []string{shared}, Args{By: "stock"})
	require.NoError(t, err)
	assert.Equal(t, "It has been replaced.", reasons(got)[shared])
}

func TestAFailureIsToldForEachPrompt(t *testing.T) {
	d := newDesk(t)
	d.store.fail["Update"] = errDown
	_, err := d.Change(context.Background(), admin, ActionOff, []string{shared, forStaff}, Args{})
	require.ErrorIs(t, err, errDown, "nothing was changed")

	d = newDesk(t)
	d.shares.err = errDown
	d.signsIn(sam, true)
	got, err := d.Change(context.Background(), admin, ActionOwner, []string{shared, theirs}, Args{Owner: sam, KeepAccess: true})
	require.NoError(t, err)
	assert.Equal(t, []string{shared}, got.Applied)
	assert.Equal(t, "The change could not be saved. Try again.", reasons(got)[theirs])
	assert.Equal(t, lena, d.store.prompts[theirs].OwnerEmail, "she keeps a prompt that could not be shared with her")

	d = newDesk(t)
	d.store.fail["Update"] = errDown
	d.signsIn(sam, true)
	_, err = d.Change(context.Background(), admin, ActionOwner, []string{theirs}, Args{Owner: sam, KeepAccess: true})
	require.ErrorIs(t, err, errDown)
	require.Len(t, d.shares.made, 1)
	assert.Equal(t, []string{d.shares.made[0].ID}, d.shares.revoked, "no share is left of a change that was not made")
}
