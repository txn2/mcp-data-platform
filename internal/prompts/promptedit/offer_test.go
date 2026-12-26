package promptedit

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

func toStaff() Offer {
	return Offer{Scope: prompt.ScopePersona, Personas: []string{"store-managers"}, Message: " They ask me for it. "}
}

// offered is a desk where lena offered her prompt to the store managers.
func offered(t *testing.T) *desk {
	t.Helper()
	d := newDesk(t)
	_, err := d.Offer(context.Background(), owner, theirs, toStaff())
	require.NoError(t, err)
	return d
}

func TestAnOwnerOffersAPrompt(t *testing.T) {
	d := offered(t)
	got := d.store.prompts[theirs]
	assert.True(t, got.ReviewRequested)
	assert.Equal(t, []string{prompt.ScopePersona, "They ask me for it.", lena}, []string{got.RequestedScope, got.RequestMessage, got.RequestedBy})
	assert.Equal(t, prompt.ScopePersonal, got.Scope, "nobody has it yet")

	_, err := d.Offer(context.Background(), owner, theirs, toStaff())
	refused(t, err, http.StatusConflict, "", "A request is already pending")

	got, err = d.TakeBack(context.Background(), owner, theirs)
	require.NoError(t, err)
	assert.False(t, got.ReviewRequested)
	assert.Empty(t, got.RequestMessage)
}

func TestAnOfferIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		who    Actor
		id     string
		change func(d *desk, in *Offer)
		status int
		field  string
		says   string
	}{
		"of another person":  {admin, theirs, func(*desk, *Offer) {}, http.StatusForbidden, "", "Only the owner"},
		"of the library":     {owner, shared, func(*desk, *Offer) {}, http.StatusConflict, "", "already in the library"},
		"that he cannot see": {other, theirs, func(*desk, *Offer) {}, http.StatusNotFound, "", "do not have access to it"},
		"out of use":         {owner, theirs, func(d *desk, _ *Offer) { d.store.prompts[theirs].Status = prompt.StatusDeprecated }, http.StatusConflict, "", "is deprecated and cannot be shared"},
		"to nobody":          {owner, theirs, func(_ *desk, in *Offer) { in.Scope = "" }, http.StatusBadRequest, "scope", "Select who"},
		"to no persona":      {owner, theirs, func(_ *desk, in *Offer) { in.Personas = nil }, http.StatusBadRequest, "personas", "at least one"},
		"with many words":    {owner, theirs, func(_ *desk, in *Offer) { in.Message = strings.Repeat("x", 1001) }, http.StatusBadRequest, "", "1000 characters"},
		"with a private file": {owner, theirs, func(d *desk, in *Offer) {
			d.links.of[theirs], in.Scope = []string{"own"}, prompt.ScopeGlobal
		}, http.StatusConflict, "scope", "“Notes”"},
	} {
		t.Run(name, func(t *testing.T) {
			d, in := newDesk(t), toStaff()
			tc.change(d, &in)
			_, err := d.Offer(context.Background(), tc.who, tc.id, in)
			refused(t, err, tc.status, tc.field, tc.says)
			assert.False(t, d.store.prompts[tc.id].ReviewRequested)
		})
	}
	d := newDesk(t)
	d.store.fail["ChangeRequest"] = errDown
	_, err := d.Offer(context.Background(), owner, theirs, toStaff())
	require.ErrorIs(t, err, errDown)
}

func TestARequestIsRefusedWithAReason(t *testing.T) {
	d := offered(t)
	_, err := d.Decide(context.Background(), owner, theirs, Decision{Approve: true})
	require.ErrorIs(t, err, ErrNotFound, "a member learns nothing of the requests")
	_, err = d.Decide(context.Background(), admin, theirs, Decision{Reason: "  "})
	refused(t, err, http.StatusBadRequest, "reason", "Enter a reason")
	_, err = d.Decide(context.Background(), admin, theirs, Decision{Reason: strings.Repeat("x", prompt.MaxRefusal+1)})
	refused(t, err, http.StatusBadRequest, "", "500 characters")

	got, err := d.Decide(context.Background(), admin, theirs, Decision{Reason: " Name the table. "})
	require.NoError(t, err)
	assert.Equal(t, []string{"Name the table.", admin.Email, prompt.ScopePersonal}, []string{got.Refusal, got.RefusedBy, got.Scope})

	_, err = d.Decide(context.Background(), admin, theirs, Decision{Approve: true})
	assert.EqualError(t, err, admin.Email+" has already declined this request.")
	_, err = d.TakeBack(context.Background(), owner, theirs)
	var decided *DecidedError
	require.ErrorAs(t, err, &decided, "it cannot be taken back any more")
	assert.False(t, decided.Approved)
	_, err = d.TakeBack(context.Background(), admin, theirs)
	refused(t, err, http.StatusForbidden, "", "Only the owner")
}

func TestARequestIsApprovedByWhoReadIt(t *testing.T) {
	d := offered(t)
	_, err := d.Decide(context.Background(), admin, theirs, Decision{Approve: true})
	var unread *basedon.NewerError
	require.ErrorAs(t, err, &unread)
	assert.True(t, d.store.prompts[theirs].ReviewRequested)

	got, err := d.Decide(d.readTheirs(), admin, theirs, Decision{Approve: true})
	require.NoError(t, err)
	assert.Equal(t, []string{prompt.ScopePersona, prompt.StatusApproved, admin.Email}, []string{got.Scope, got.Status, got.ApprovedBy})
	assert.Equal(t, []string{"store-managers"}, got.Personas)
	assert.True(t, d.served.names["weekly"])
	_, err = d.Decide(context.Background(), admin, theirs, Decision{Reason: "Late"})
	assert.EqualError(t, err, admin.Email+" has already approved this request.")
}

func TestAnApprovalThatCannotBe(t *testing.T) {
	d := offered(t)
	d.store.prompts["o"] = &prompt.Prompt{ID: "o", Name: "weekly", Scope: prompt.ScopeGlobal}
	_, err := d.Decide(d.readTheirs(), admin, theirs, Decision{Approve: true})
	refused(t, err, http.StatusConflict, "name", "The library already has a prompt with this name")
	delete(d.store.prompts, "o")

	d.links.of[theirs] = []string{"own"}
	_, err = d.Decide(d.readTheirs(), admin, theirs, Decision{Approve: true})
	refused(t, err, http.StatusConflict, "", "“Notes”")
	delete(d.links.of, theirs)

	// The owner asks for everyone while the administrator reads the request for
	// the store managers.
	d.store.meanwhile = func(l *library) { l.prompts[theirs].RequestedScope = prompt.ScopeGlobal }
	_, err = d.Decide(d.readTheirs(), admin, theirs, Decision{Approve: true})
	refused(t, err, http.StatusConflict, "", "changed in the meantime. Your decision was not saved")
	d.store.meanwhile = func(l *library) { l.prompts[theirs].ReviewRequested = false }
	_, err = d.Decide(d.readTheirs(), admin, theirs, Decision{Approve: true})
	var decided *DecidedError
	require.ErrorAs(t, err, &decided)
	assert.Equal(t, "This request is no longer pending.", decided.Error())
}

func TestANewTextIsDecided(t *testing.T) {
	d := newDesk(t)
	for _, text := range []string{"Second", "Third"} {
		_, err := d.Save(context.Background(), admin, shared, AdminInput{Content: &text})
		require.NoError(t, err)
	}
	got, err := d.Decide(context.Background(), admin, shared, Decision{Version: 2, Reason: "Too short"})
	require.NoError(t, err)
	assert.Equal(t, "Sum up monthly.", got.Content)
	assert.Equal(t, "Too short", d.store.versions[shared][1].Refusal)

	got, err = d.Decide(context.Background(), admin, shared, Decision{Version: 3, Approve: true})
	require.NoError(t, err)
	assert.Equal(t, "Third", got.Content)
	_, err = d.Decide(context.Background(), admin, shared, Decision{Version: 3, Approve: true})
	assert.EqualError(t, err, admin.Email+" has already approved this request.")
	_, err = d.Decide(context.Background(), admin, shared, Decision{Version: 7, Approve: true})
	refused(t, err, http.StatusNotFound, "", "version does not exist")
	d.store.fail["GetVersion"] = errDown
	_, err = d.Decide(context.Background(), admin, shared, Decision{Version: 3, Approve: true})
	require.ErrorIs(t, err, errDown)
}

func TestTheLaterAnswerIsTold(t *testing.T) {
	early, late := day, day.Add(time.Hour)
	var got *DecidedError
	require.ErrorAs(t, answered("ada", &early, "kim", &late), &got)
	assert.Equal(t, DecidedError{By: "kim", At: late}, *got)
	require.ErrorAs(t, answered("ada", &late, "kim", &early), &got)
	assert.Equal(t, DecidedError{By: "ada", At: late, Approved: true}, *got)
}
