package promptedit

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// daily is what a person fills in for a new prompt.
func daily() Input {
	return Input{Name: new("daily"), DisplayName: new(" Daily sales "), Content: new("Sum up {day}."), Arguments: &[]prompt.Argument{{Name: "day"}}}
}

func TestANewPromptIsItsAuthorsDraft(t *testing.T) {
	d := newDesk(t)
	in := daily()
	in.Files, in.CollectionID, in.Tags = []string{"own", "for-all", "own"}, new("col-1"), &[]string{"sales"}
	// Who gets it is an administrator's to say, so a member's word is not heard.
	got, err := d.Create(context.Background(), owner, AdminInput{Input: in, Scope: new(prompt.ScopeGlobal), Owner: new(sam), Enabled: new(false)})
	require.NoError(t, err)
	assert.Equal(t, []string{lena, prompt.ScopePersonal, prompt.StatusDraft, "Daily sales", "col-1"},
		[]string{got.OwnerEmail, got.Scope, got.Status, got.DisplayName, got.CollectionID})
	assert.True(t, got.Enabled)
	assert.Equal(t, []string{"own", "for-all"}, d.links.of[got.ID], "each file once, in order")
	assert.True(t, d.served.names["daily"], "assistants find it")
}

func TestAnAdministratorMakesAPromptForOthers(t *testing.T) {
	d := newDesk(t)
	d.signsIn(sam, true)
	got, err := d.Create(context.Background(), admin, AdminInput{
		Input: daily(), Scope: new(prompt.ScopePersona), Personas: &[]string{"analysts"}, Owner: new(" Sam@Example.com "),
	})
	require.NoError(t, err)
	assert.Equal(t, []string{sam, prompt.StatusApproved, admin.Email}, []string{got.OwnerEmail, got.Status, got.ApprovedBy})
	assert.Equal(t, []string{"analysts"}, got.Personas)
}

func TestANewPromptIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		who    Actor
		change func(in *AdminInput)
		status int
		field  string
		says   string
	}{
		"nobody signed in":    {Actor{}, func(*AdminInput) {}, http.StatusForbidden, "", "Your account needs an email address"},
		"no title":            {owner, func(in *AdminInput) { in.DisplayName = new("  ") }, http.StatusBadRequest, "display_name", "Enter a name."},
		"no name":             {owner, func(in *AdminInput) { in.Name = nil }, http.StatusBadRequest, "name", "Enter a name for assistants."},
		"no text":             {owner, func(in *AdminInput) { in.Content = new("\n") }, http.StatusBadRequest, "content", "Enter the prompt text"},
		"a name with spaces":  {owner, func(in *AdminInput) { in.Name = new("my prompt") }, http.StatusBadRequest, "name", "lowercase letters"},
		"a tag too long":      {owner, func(in *AdminInput) { in.Tags = &[]string{strings.Repeat("x", 101)} }, http.StatusBadRequest, "tags", "100 characters"},
		"a deleted group":     {owner, func(in *AdminInput) { in.CollectionID = new("col-9") }, http.StatusBadRequest, "collection_id", "no longer exists"},
		"a name of hers":      {owner, func(in *AdminInput) { in.Name = new("weekly") }, http.StatusConflict, "name", "You already have a prompt with this name"},
		"a name of the shelf": {admin, func(in *AdminInput) { in.Name, in.Scope = new("monthly"), new(prompt.ScopeGlobal) }, http.StatusConflict, "name", "The library already has"},
		"no such scope":       {admin, func(in *AdminInput) { in.Scope = new("team") }, http.StatusBadRequest, "scope", "Select who"},
		"no persona":          {admin, func(in *AdminInput) { in.Scope = new(prompt.ScopePersona) }, http.StatusBadRequest, "personas", "at least one"},
		"an unknown persona": {admin, func(in *AdminInput) {
			in.Scope, in.Personas = new(prompt.ScopePersona), &[]string{"ghosts"}
		}, http.StatusBadRequest, "personas", "The persona “ghosts” does not exist"},
		"no such file":      {owner, func(in *AdminInput) { in.Files = []string{"gone"} }, http.StatusBadRequest, "files", "no longer exists"},
		"a file of another": {other, func(in *AdminInput) { in.Files = []string{"own"} }, http.StatusBadRequest, "files", "or you do not have access to it"},
		"a file for some of them": {admin, func(in *AdminInput) {
			in.Scope, in.Files = new(prompt.ScopeGlobal), []string{"staff"}
		}, http.StatusConflict, "files", "The file “Rota” is not available to everyone"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			in := AdminInput{Input: daily()}
			tc.change(&in)
			_, err := d.Create(context.Background(), tc.who, in)
			refused(t, err, tc.status, tc.field, tc.says)
			assert.Len(t, d.store.prompts, 3, "nothing was saved")
		})
	}
}

func TestANewPromptGoesWithItsFilesOrNotAtAll(t *testing.T) {
	d := newDesk(t)
	in := daily()
	in.Files, d.links.err = []string{"for-all"}, errDown
	_, err := d.Create(context.Background(), owner, AdminInput{Input: in})
	require.ErrorIs(t, err, errDown)
	assert.NotContains(t, d.store.prompts, "new-1", "its name stays free for the next try")
	assert.False(t, d.served.names["daily"])

	d.Files = nil
	_, err = d.Create(context.Background(), owner, AdminInput{Input: in})
	refused(t, err, http.StatusBadRequest, "files", "File storage is not set up")
}

func TestAPersonsOwnPromptChangesAtOnce(t *testing.T) {
	d := newDesk(t)
	got, err := d.Save(context.Background(), owner, theirs, AdminInput{Content: new("Sum up {shop}."), Arguments: &[]prompt.Argument{{Name: "shop"}}, Note: " One shop "})
	require.NoError(t, err)
	assert.Zero(t, got.PendingVersion)
	assert.Equal(t, "Sum up {{shop}}.", got.Prompt.Content)
	assert.Equal(t, "Prompt weekly", got.Prompt.DisplayName, "what was not sent stays")
}

func TestTheTextOfTheLibraryWaits(t *testing.T) {
	d := newDesk(t)
	d.store.versions[shared] = d.store.versions[shared][:1]
	in := AdminInput{Content: new("Sum up the month."), Name: new("month"), Arguments: &[]prompt.Argument{{Name: "month"}}, Note: "Shorter"}
	got, err := d.Save(context.Background(), admin, shared, in)
	require.NoError(t, err)
	assert.Equal(t, 2, got.PendingVersion)
	assert.Equal(t, []string{"text", "values"}, got.Waits)
	assert.Equal(t, "Sum up monthly.", got.Prompt.Content, "people get the text there was")
	assert.Equal(t, "month", got.Prompt.Name)
	assert.Equal(t, map[string]bool{"month": true, "stock": true}, d.served.names, "the old name is gone")
	assert.Equal(t, "Shorter", d.store.versions[shared][1].Note)

	in = AdminInput{Content: new("Sum up last month."), ApproveText: true}
	got, err = d.Save(context.Background(), admin, shared, in)
	require.NoError(t, err)
	assert.True(t, got.Approved)
	assert.Empty(t, got.Waits)
	assert.Equal(t, "Sum up last month.", got.Prompt.Content)

	d.store.fail["ApproveVersion"] = errDown
	_, err = d.Save(context.Background(), admin, shared, AdminInput{Content: new("Another"), ApproveText: true})
	require.ErrorIs(t, err, errDown)
}

func TestWhoMayChangeAPrompt(t *testing.T) {
	d := newDesk(t)
	d.store.prompts["sys"] = &prompt.Prompt{ID: "sys", Name: "sys", OwnerEmail: lena, Scope: prompt.ScopeGlobal, Source: prompt.SourceSystem, Enabled: true}
	d.store.prompts["off"] = &prompt.Prompt{ID: "off", Name: "off", OwnerEmail: sam, Scope: prompt.ScopeGlobal}
	for name, tc := range map[string]struct {
		who    Actor
		id     string
		status int
		says   string
	}{
		"a draft of another person":   {other, theirs, http.StatusNotFound, "or you do not have access to it"},
		"one for another persona":     {other, forStaff, http.StatusNotFound, "or you do not have access to it"},
		"one switched off":            {owner, "off", http.StatusNotFound, "or you do not have access to it"},
		"one that is not there":       {admin, "nowhere", http.StatusNotFound, "no longer exists"},
		"one of the library":          {other, shared, http.StatusForbidden, "You no longer have permission to edit"},
		"her own in the library":      {owner, shared, http.StatusForbidden, "Only an administrator"},
		"one of the portal's setup":   {admin, "sys", http.StatusForbidden, "defined in the server configuration"},
		"nobody, of one without them": {Actor{}, theirs, http.StatusNotFound, "or you do not have access to it"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := d.Save(context.Background(), tc.who, tc.id, AdminInput{Description: new("x")})
			refused(t, err, tc.status, "", tc.says)
		})
	}
}

func TestAChangeIsRefused(t *testing.T) {
	d := newDesk(t)
	for name, tc := range map[string]struct {
		in     AdminInput
		status int
		field  string
		says   string
	}{
		"files":            {AdminInput{Files: []string{"own"}}, http.StatusBadRequest, "files", "on the page of the prompt"},
		"a long note":      {AdminInput{Note: strings.Repeat("x", prompt.MaxNote+1)}, http.StatusBadRequest, "", "300 characters"},
		"an emptied text":  {AdminInput{Content: new("")}, http.StatusBadRequest, "content", "Enter the prompt text"},
		"a long title":     {AdminInput{DisplayName: new(strings.Repeat("x", prompt.MaxDisplayName+1))}, http.StatusBadRequest, "", "200 characters"},
		"a name that took": {AdminInput{Name: new("other")}, http.StatusConflict, "name", "You already have a prompt"},
	} {
		t.Run(name, func(t *testing.T) {
			d.store.prompts["o"] = &prompt.Prompt{ID: "o", Name: "other", OwnerEmail: lena, Scope: prompt.ScopePersonal}
			_, err := d.Save(context.Background(), owner, theirs, tc.in)
			refused(t, err, tc.status, tc.field, tc.says)
		})
	}
	assert.Equal(t, day, d.store.prompts[theirs].UpdatedAt, "nothing was written")
}

// saysMeanwhile is what somebody else saves between the reading and the write.
func saysMeanwhile(id string) func(l *library) {
	return func(l *library) {
		p := *l.prompts[id]
		p.Description = "Said by Dana"
		_ = l.save(&p)
	}
}

func TestWhatSomebodyElseSavedIsKept(t *testing.T) {
	d := newDesk(t)
	d.store.meanwhile = saysMeanwhile(theirs)
	got, err := d.Save(context.Background(), owner, theirs, AdminInput{Category: new("sales")})
	require.NoError(t, err)
	assert.Equal(t, []string{"sales", "Said by Dana"}, []string{got.Prompt.Category, got.Prompt.Description})

	ctx := d.readTheirs()
	d.store.meanwhile = saysMeanwhile(theirs)
	_, err = d.Save(ctx, owner, theirs, AdminInput{Category: new("stock")})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale, "the person named what they read, so they are asked")
	assert.Equal(t, "sales", d.store.prompts[theirs].Category)
}

func TestAnAdministratorGivesAPromptAway(t *testing.T) {
	d := newDesk(t)
	d.signsIn(sam, true)
	_, err := d.Save(context.Background(), admin, theirs, AdminInput{Owner: new(sam), KeepAccess: true})
	require.NoError(t, err)
	assert.Equal(t, sam, d.store.prompts[theirs].OwnerEmail)
	require.Len(t, d.shares.made, 1)
	assert.Equal(t, []string{theirs, lena}, []string{d.shares.made[0].PromptID, d.shares.made[0].SharedWithEmail}, "the owner it had still opens it")

	d.signsIn("ghost@example.com", false)
	_, err = d.Save(context.Background(), admin, theirs, AdminInput{Owner: new("ghost@example.com")})
	refused(t, err, http.StatusBadRequest, "owner", "There is no active account with this address")
	_, err = d.Save(context.Background(), admin, theirs, AdminInput{Owner: new(" ")})
	refused(t, err, http.StatusBadRequest, "owner", "Select a person")
	d.db.ExpectQuery("SELECT u.email").WillReturnError(errDown)
	_, err = d.Save(context.Background(), admin, theirs, AdminInput{Owner: new(lena)})
	require.ErrorIs(t, err, errDown)
}

func TestAPromptGoesToOthersOnlyAsItWasRead(t *testing.T) {
	d := newDesk(t)
	everyone := AdminInput{Scope: new(prompt.ScopeGlobal)}
	_, err := d.Save(context.Background(), admin, theirs, everyone)
	var unread *basedon.NewerError
	require.ErrorAs(t, err, &unread)
	assert.Equal(t, prompt.ScopePersonal, d.store.prompts[theirs].Scope)

	got, err := d.Save(d.readTheirs(), admin, theirs, everyone)
	require.NoError(t, err)
	assert.Equal(t, []string{prompt.ScopeGlobal, prompt.StatusApproved, admin.Email}, []string{got.Prompt.Scope, got.Prompt.Status, got.Prompt.ApprovedBy})
	assert.True(t, d.served.names["weekly"])
}

func TestAFileStandsInTheWay(t *testing.T) {
	d := newDesk(t)
	d.links.of[theirs] = []string{"deleted", "own"}
	everyone := AdminInput{Scope: new(prompt.ScopeGlobal)}
	_, err := d.Save(d.readTheirs(), admin, theirs, everyone)
	refused(t, err, http.StatusConflict, "scope", "“Notes”")

	blocked, err := d.Blocked(context.Background(), theirs, prompt.ScopePersonal, nil)
	require.NoError(t, err)
	assert.Empty(t, blocked, "the owner opens it")
	d.files.err = errDown
	_, err = d.Blocked(context.Background(), theirs, prompt.ScopeGlobal, nil)
	require.ErrorIs(t, err, errDown, "a file that could not be read is not taken for one that opens")
	d.links.err = errDown
	_, err = d.Blocked(context.Background(), theirs, prompt.ScopeGlobal, nil)
	require.ErrorIs(t, err, errDown)
}

func TestAnEarlierTextIsUsedAgain(t *testing.T) {
	d := newDesk(t)
	_, err := d.Save(context.Background(), admin, shared, AdminInput{Content: new("New"), ApproveText: true})
	require.NoError(t, err)
	got, err := d.UseAgain(context.Background(), admin, shared, 1)
	require.NoError(t, err)
	assert.Equal(t, 3, got.PendingVersion, "an earlier text of the library waits too")
	assert.Equal(t, []string{"Sum up monthly.", "Text of version 1"}, []string{d.store.versions[shared][2].Content, d.store.versions[shared][2].Note})

	_, err = d.UseAgain(context.Background(), admin, shared, 9)
	refused(t, err, http.StatusNotFound, "", "version does not exist")
	_, err = d.UseAgain(context.Background(), other, theirs, 1)
	refused(t, err, http.StatusNotFound, "", "do not have access to it")
	d.store.fail["GetVersion"] = errDown
	_, err = d.UseAgain(context.Background(), admin, shared, 1)
	require.ErrorIs(t, err, errDown)
}

func TestWhetherANameIsFree(t *testing.T) {
	d := newDesk(t)
	ask := func(name, id, of string, library bool) string {
		pr := &prompt.Prompt{ID: id, Name: name, OwnerEmail: of, Scope: prompt.ScopePersonal}
		if library {
			pr.Scope = prompt.ScopeGlobal
		}
		reason, err := d.Available(context.Background(), owner, pr)
		require.NoError(t, err)
		return reason
	}
	assert.Empty(t, ask("free", "", lena, false))
	assert.Empty(t, ask("weekly", theirs, lena, false), "its own name")
	assert.Empty(t, ask("weekly", "", sam, false), "another person's prompts have their own names")
	assert.Contains(t, ask("weekly", "", lena, false), "You already have a prompt")
	assert.Contains(t, ask("monthly", "", lena, true), "The library already has")
	assert.Contains(t, ask("Weekly!", "", lena, false), "lowercase letters")
	reason, err := d.Available(context.Background(), admin, &prompt.Prompt{Name: "weekly", OwnerEmail: lena, Scope: prompt.ScopePersonal})
	require.NoError(t, err)
	assert.Contains(t, reason, "A prompt with this name already exists")
	d.store.fail["Get"] = errDown
	_, err = d.Available(context.Background(), owner, &prompt.Prompt{Name: "monthly", Scope: prompt.ScopeGlobal})
	require.ErrorIs(t, err, errDown)
}

func TestWhatTheDatabaseFailsAtIsNoRefusal(t *testing.T) {
	for _, method := range []string{"GetByID", "Update"} {
		d := newDesk(t)
		d.store.fail[method] = errDown
		_, err := d.Save(context.Background(), owner, theirs, AdminInput{Category: new("x")})
		require.ErrorIs(t, err, errDown, method)
	}
	d := newDesk(t)
	d.groups.err = errDown
	_, err := d.Save(context.Background(), owner, theirs, AdminInput{CollectionID: new("col-1")})
	require.ErrorIs(t, err, errDown)
	d.store.fail["Create"] = errDown
	_, err = d.Create(context.Background(), owner, AdminInput{Input: daily()})
	require.ErrorIs(t, err, errDown)
}
