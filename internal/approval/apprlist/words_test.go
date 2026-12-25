package apprlist

import (
	"cmp"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
)

func saying(kind, status, reader string, r *approval.Request, now Facts) Words {
	p := &Page{Type: kind, Status: status, RequestedBy: "sam@example.com", CanDecide: reader == "root@example.com" && status == "pending", DecidedBy: r.DecidedBy, Request: r, Facts: now}
	return say(speech{p: p, asker: "Sam Ortiz", by: "Dana Park", reader: approval.Actor{Email: reader}})
}

func TestACallSaysHowManyAreAllowedAndUsed(t *testing.T) {
	call := func(asked, approved, used int) *approval.Request {
		return &approval.Request{CallsAsked: asked, CallsApproved: approved, CallsUsed: used, Handlers: []approval.HandlerAsk{{Script: "guard"}}}
	}
	one := saying(TypeCall, "pending", "root@example.com", call(1, 0, 0), Facts{})
	assert.Equal(t, []string{"Sam Ortiz can make this call once, until the time you choose.", "After that the script “guard” stops such calls again."}, one.Approve)
	many := saying(TypeCall, "pending", "sam@example.com", call(20, 0, 0), Facts{})
	assert.Equal(t, "You can make up to 20 calls like this one, until the time the person who approves it chooses.", many.Approve[0])
	for used, want := range map[int]string{
		0: "20 calls allowed. None is used so far.", 1: "20 calls allowed. 1 is used.", 3: "20 calls allowed. 3 are used.",
		20: "20 calls allowed. All are used, so the next one is stopped again.",
	} {
		assert.Equal(t, want, saying(TypeCall, "approved", "root@example.com", call(20, 20, used), Facts{}).Outcome)
	}
	assert.Equal(t, "The call was not made.", saying(TypeCall, "denied", "sam@example.com", call(1, 0, 0), Facts{}).Outcome)
}

func TestARunSaysWhatWasSent(t *testing.T) {
	plan := func(p approval.Plan) *approval.Request {
		return &approval.Request{ScriptName: "mailer", Plan: &p}
	}
	exact := saying(TypePlan, "pending", "root@example.com", plan(approval.Plan{Mode: approval.PlanExact, Calls: 240}), Facts{})
	assert.Equal(t, "The automation makes exactly these 240 calls, in this order, for Sam Ortiz. It starts at once.", exact.Approve[0])
	assert.Equal(t, "Calls that were sent cannot be undone.", exact.Warning)
	again := saying(TypePlan, "pending", "root@example.com", plan(approval.Plan{Mode: approval.PlanRerun, MaxCalls: 264, MaxItems: 2640}), Facts{})
	assert.Equal(t, "The automation runs again, and may make up to 264 calls with 2,640 items.", again.Approve[0])
	for want, res := range map[string]*approval.PlanResult{
		"It is being sent now.":    nil,
		"All 240 calls were made.": {Sent: 240, Of: 240},
		"The call was made.":       {Sent: 1, Of: 1},
		"3 of 5 calls were made. Then the run stopped. The rest is not sent on its own.":        {Sent: 3, Of: 5, Error: "422"},
		"It stopped after 240 calls, which is what was approved, and asked again for the rest.": {Sent: 240, Of: 300, NextRequestID: "apr_2", Error: "over"},
	} {
		assert.Equal(t, want, saying(TypePlan, "approved", "sam@example.com", plan(approval.Plan{Result: res}), Facts{}).Outcome)
	}
	assert.Equal(t, "Nothing was sent.", saying(TypePlan, "expired", "sam@example.com", plan(approval.Plan{}), Facts{}).Outcome)
}

func TestAFileVersionSaysWhoWaits(t *testing.T) {
	file := func(f approval.File) *approval.Request {
		return &approval.Request{Version: 4, File: &f}
	}
	two := file(approval.File{Kept: true, ApprovedBefore: &approval.FileApproved{Version: 3}, NeededBy: []approval.FileNeed{{Script: "a", Waiting: 1}, {Script: "b", Waiting: 1}}})
	got := saying(TypeFile, "pending", "root@example.com", two, Facts{})
	assert.Equal(t, "2 automations can read version 4. 2 runs that wait for it go on at once.", got.Approve[0])
	assert.Equal(t, "Version 4 is not used. 2 runs that wait for it stop. Later runs go on with version 3.", got.Decline)
	assert.Empty(t, got.Blocked)
	first := file(approval.File{NeededBy: []approval.FileNeed{{Script: "a"}}})
	got = saying(TypeFile, "pending", "root@example.com", first, Facts{})
	assert.Equal(t, "“a” can read version 4.", got.Approve[0])
	assert.Equal(t, "Version 4 is not used. No version is approved, so the automation cannot read the file.", got.Decline)
	assert.NotEmpty(t, got.Blocked)
	assert.Equal(t, "Version 4 is not used.", saying(TypeFile, "withdrawn", "sam@example.com", first, Facts{}).Outcome)
}

func TestVersionsNameTheOneBeforeThem(t *testing.T) {
	r := &approval.Request{Version: 3, Changes: approval.Changes{ApprovedVersion: 2}, DecidedBy: "dana@example.com"}
	assert.Equal(t, "Version 2 goes on checking calls.", saying(TypeHandler, "pending", "root@example.com", r, Facts{}).Decline)
	assert.Equal(t, "The script runs with your permissions. Review the changes before you approve it.", saying(TypeHandler, "pending", "root@example.com", r, Facts{}).Approve[1])
	assert.Equal(t, "Version 3 checks calls now, with the rights of Dana Park.", saying(TypeHandler, "approved", "sam@example.com", r, Facts{Now: Now{Version: 3}}).Outcome)
	assert.Equal(t, "It was approved. Version 5 is in use now.", saying(TypeForm, "approved", "sam@example.com", r, Facts{Now: Now{Version: 5}}).Outcome)
	assert.Equal(t, "The form is not open to everyone.", saying(TypeForm, "denied", "sam@example.com", &approval.Request{Version: 1}, Facts{}).Outcome)
}

func TestTheFirstReleaseReplacesNothing(t *testing.T) {
	r := &approval.Request{Version: 1, Target: "staging"}
	got := saying(TypeRelease, "pending", "sam@example.com", r, Facts{})
	assert.Equal(t, "Then visitors see release 1. Nothing is on staging now.", got.Approve[1])
	assert.Equal(t, "This allows you to put it there, now or later, without another approval. This does not start automatically.", got.Approve[0])
	assert.Equal(t, "Nothing is put on staging.", got.Decline)
	move := saying(TypeMove, "pending", "root@example.com", r, Facts{})
	assert.Equal(t, "Then people see the previous version. If something else is released first, it has to ask again.", move.Approve[1])
	assert.Equal(t, "Nothing is released to staging.", move.Decline)
	kept := saying(TypeRedirect, "pending", "root@example.com", r, Facts{KeepsPath: true})
	assert.Contains(t, kept.Approve[1], "Page paths are kept")
}

// TestEveryPurposeIsAType holds that a request filed for any purpose is listed
// under a type the page's filter offers, and says what it asks (#3556).
func TestEveryPurposeIsAType(t *testing.T) {
	source := os.DirFS("..")
	files, err := fs.Glob(source, "*.go")
	require.NoError(t, err)
	purpose := regexp.MustCompile(`(?m)^\s*Purpose\w+\s*= "(\w+)"`)
	listed := map[string]string{}
	for _, m := range regexp.MustCompile(`WHEN '(\w+)' THEN '(\w+)'`).FindAllStringSubmatch(kind, -1) {
		listed[m[1]] = m[2]
	}
	found := 0
	for _, file := range files {
		src, err := fs.ReadFile(source, file)
		require.NoError(t, err)
		for _, m := range purpose.FindAllStringSubmatch(string(src), -1) {
			found++
			assert.NotEmpty(t, labelOf(cmp.Or(listed[m[1]], m[1])), "%s has no type", m[1])
			assert.Contains(t, asks, "WHEN '"+m[1]+"' THEN", "%s does not say what it asks", m[1])
		}
	}
	assert.GreaterOrEqual(t, found, len(Types), "the purposes are not read from the source")
}

// TestEveryTypeHasItsWords holds that no type is listed without a label or
// sentences for each state.
func TestEveryTypeHasItsWords(t *testing.T) {
	r := &approval.Request{Version: 3, Target: "prod", Purpose: approval.PurposeScriptRename}
	for _, kind := range Types {
		assert.True(t, strings.Contains(typeOrder, "'"+kind.Key+"'"), kind.Key)
		for _, status := range []string{"pending", "approved", "denied"} {
			got := saying(kind.Key, status, "root@example.com", r, Facts{Done: true, To: "https://id.example.com/a"})
			assert.NotEmpty(t, got.Approve, kind.Key)
			assert.NotEmpty(t, got.Decline, kind.Key)
			assert.Equal(t, status == "pending", got.Outcome == "", kind.Key)
		}
	}
	assert.Len(t, says, len(Types))
	assert.Equal(t, Words{Approve: []string{}}, saying("another", "pending", "sam@example.com", r, Facts{}))
	assert.Empty(t, labelOf("another"))
	mine := saying(TypeRename, "approved", "sam@example.com", r, Facts{})
	assert.Equal(t, "It is not done yet. You can do it now, on the page of the automation.", mine.Outcome)
}
