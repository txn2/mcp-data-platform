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
	assert.Equal(t, []string{"Sam Ortiz can make this call once until the time you set.", "After that, the script “guard” will block these calls again."}, one.Approve)
	many := saying(TypeCall, "pending", "sam@example.com", call(20, 0, 0), Facts{})
	assert.Equal(t, "You can make up to 20 calls of this kind until the time set by the approver.", many.Approve[0])
	assert.Equal(t, "After that, or once all are used, the script “guard” will block these calls again.", many.Approve[1])
	for used, want := range map[int]string{
		0: "20 calls allowed. None used yet.", 1: "20 calls allowed. 1 used.", 3: "20 calls allowed. 3 used.",
		20: "20 calls allowed. All used. Further calls need a new approval.",
	} {
		assert.Equal(t, want, saying(TypeCall, "approved", "root@example.com", call(20, 20, used), Facts{}).Outcome)
	}
	assert.Equal(t, "The call was not made.", saying(TypeCall, "denied", "sam@example.com", call(1, 0, 0), Facts{}).Outcome)
}

// The approver of a site release reads what its application lacks there
// (#3707), and nothing where it lacks nothing.
func TestASiteReleaseSaysWhatItsApplicationLacks(t *testing.T) {
	behind := "Application shop has no release in prod, so its endpoints answer 404 there."
	r := &approval.Request{SiteName: "web", Target: "prod", Version: 3, Rendering: behind}
	assert.Equal(t, behind, saying(TypeRelease, "pending", "root@example.com", r, Facts{}).Warning)
	r.Rendering = ""
	assert.Empty(t, saying(TypeRelease, "pending", "root@example.com", r, Facts{}).Warning)
}

func TestARunSaysWhatWasSent(t *testing.T) {
	plan := func(p approval.Plan) *approval.Request {
		return &approval.Request{ScriptName: "mailer", Plan: &p}
	}
	exact := saying(TypePlan, "pending", "root@example.com", plan(approval.Plan{Mode: approval.PlanExact, Calls: 240}), Facts{})
	assert.Equal(t, "The automation will make these 240 calls in this order for Sam Ortiz. It starts immediately.", exact.Approve[0])
	assert.Equal(t, "Calls cannot be undone after they are made.", exact.Warning)
	again := saying(TypePlan, "pending", "root@example.com", plan(approval.Plan{Mode: approval.PlanRerun, MaxCalls: 264, MaxItems: 2640}), Facts{})
	assert.Equal(t, "The automation will run again and can make up to 264 calls with 2,640 items.", again.Approve[0])
	for want, res := range map[string]*approval.PlanResult{
		"The calls are in progress.": nil,
		"All 240 calls were made.":   {Sent: 240, Of: 240},
		"The call was made.":         {Sent: 1, Of: 1},
		"3 of 5 calls were made before the run stopped. The remaining calls will not be made automatically.": {Sent: 3, Of: 5, Error: "422"},
		"It stopped after the approved 240 calls and requested approval for the rest.":                       {Sent: 240, Of: 300, NextRequestID: "apr_2", Error: "over"},
	} {
		assert.Equal(t, want, saying(TypePlan, "approved", "sam@example.com", plan(approval.Plan{Result: res}), Facts{}).Outcome)
	}
	assert.Equal(t, "No calls were made.", saying(TypePlan, "expired", "sam@example.com", plan(approval.Plan{}), Facts{}).Outcome)
}

func TestAFileVersionSaysWhoWaits(t *testing.T) {
	file := func(f approval.File) *approval.Request {
		return &approval.Request{Version: 4, File: &f}
	}
	two := file(approval.File{Kept: true, ApprovedBefore: &approval.FileApproved{Version: 3}, NeededBy: []approval.FileNeed{{Script: "a", Waiting: 1}, {Script: "b", Waiting: 1}}})
	got := saying(TypeFile, "pending", "root@example.com", two, Facts{})
	assert.Equal(t, "2 automations can read version 4. 2 waiting runs will continue immediately.", got.Approve[0])
	assert.Equal(t, "Version 4 will not be used. 2 waiting runs will stop. Later runs continue to use version 3.", got.Decline)
	assert.Empty(t, got.Blocked)
	first := file(approval.File{NeededBy: []approval.FileNeed{{Script: "a"}}})
	got = saying(TypeFile, "pending", "root@example.com", first, Facts{})
	assert.Equal(t, "“a” can read version 4.", got.Approve[0])
	assert.Equal(t, "Version 4 will not be used. The automation cannot read the file until a version is approved.", got.Decline)
	assert.NotEmpty(t, got.Blocked)
	assert.Equal(t, "Version 4 is not used.", saying(TypeFile, "withdrawn", "sam@example.com", first, Facts{}).Outcome)
}

func TestVersionsNameTheOneBeforeThem(t *testing.T) {
	r := &approval.Request{Version: 3, Changes: approval.Changes{ApprovedVersion: 2}, DecidedBy: "dana@example.com"}
	assert.Equal(t, "Version 2 continues to check calls.", saying(TypeHandler, "pending", "root@example.com", r, Facts{}).Decline)
	assert.Equal(t, "The script will run with your permissions. Review the changes before you approve it.", saying(TypeHandler, "pending", "root@example.com", r, Facts{}).Approve[1])
	assert.Equal(t, "Version 3 now checks calls with the permissions of Dana Park.", saying(TypeHandler, "approved", "sam@example.com", r, Facts{Now: Now{Version: 3}}).Outcome)
	assert.Equal(t, "Approved. Version 5 is now in use.", saying(TypeForm, "approved", "sam@example.com", r, Facts{Now: Now{Version: 5}}).Outcome)
	assert.Equal(t, "The form requires sign-in.", saying(TypeForm, "denied", "sam@example.com", &approval.Request{Version: 1}, Facts{}).Outcome)
}

func TestTheFirstReleaseReplacesNothing(t *testing.T) {
	r := &approval.Request{Version: 1, Target: "staging"}
	got := saying(TypeRelease, "pending", "sam@example.com", r, Facts{})
	assert.Equal(t, "Release 1 will be shown to visitors. staging currently has no release.", got.Approve[1])
	assert.Equal(t, "This allows you to publish this release without another approval. It is not done automatically.", got.Approve[0])
	assert.Equal(t, "No release will be published to staging.", got.Decline)
	move := saying(TypeMove, "pending", "root@example.com", r, Facts{})
	assert.Equal(t, "This releases the previous version. If another version is released first, a new request is needed.", move.Approve[1])
	assert.Equal(t, "No release will be made to staging.", move.Decline)
	kept := saying(TypeRedirect, "pending", "root@example.com", r, Facts{KeepsPath: true})
	assert.Contains(t, kept.Approve[1], "The page path is kept")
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
	assert.Equal(t, "Not completed yet. You can do this now on the page of the automation.", mine.Outcome)
}
