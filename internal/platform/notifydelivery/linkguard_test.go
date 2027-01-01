package notifydelivery

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/connalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptincident"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Every notification's link opens a page its recipient can open (#2907).

const guardBase = "https://p.example.com"

// kindLinks is the link the platform writes for each notification kind, by
// the builders that write it. A kind added to pkg/notification without a
// row fails TestEveryKindsLinkOpensForItsRecipient until it is given one.
var kindLinks = map[string]string{
	notification.KindAsset:                  notification.PortalLink(guardBase, "/assets/a1"),
	notification.KindCollection:             notification.PortalLink(guardBase, "/collections/c1"),
	notification.KindPrompt:                 notification.PortalLink(guardBase, "/prompts/p1"),
	notification.KindResource:               notification.PortalLink(guardBase, "/resources/r1"),
	notification.KindSite:                   "https://marketing.pages.example.net/",
	notification.KindComment:                threadLink(threadTargetInfo{link: notification.PortalLink(guardBase, "/assets/a1")}, "th1"),
	notification.KindFeedback:               notification.PortalLink(guardBase, "/knowledge/pages/k1"),
	notification.KindMention:                threadLink(threadTargetInfo{link: notification.PortalLink(guardBase, "/collections/c1")}, "th1"),
	notification.KindChat:                   notification.PortalLink(guardBase, "/chat/c1#message-m1"),
	notification.KindReviewQueue:            notification.PortalLink(guardBase, "/knowledge#review"),
	notification.KindApprovalQueue:          notification.PortalLink(guardBase, "/approvals"),
	notification.KindScriptRun:              scriptincident.RunPage(guardBase, "s1", "r1"),
	notification.KindConnectionAuth:         notification.PortalLink(guardBase, connalert.Route+"/api/billing"),
	notification.KindChannel:                notification.PortalLink(guardBase, "/admin/storage"),
	notification.KindMessage:                notification.PortalLink(guardBase, "/assets/a1"),
	notification.KindAlert:                  notification.PortalLink(guardBase, "/admin/webhooks"),
	notification.KindBudget:                 notification.PortalLink(guardBase, "/projects/p1/work/WEB-12"),
	notification.KindAssigned:               notification.PortalLink(guardBase, "/projects/p1/work/WEB-12"),
	notification.KindAccessRequest:          notification.PortalLink(guardBase, InboxWaitingRoute),
	notification.KindAccessDecision:         notification.PortalLink(guardBase, "/collections/c1"),
	notification.KindApprovalRequest:        approval.PortalLink(guardBase, "apr_1"),
	notification.KindApprovalDecision:       approval.PortalLink(guardBase, "apr_1"),
	notification.KindRequestHanded:          notification.PortalLink(guardBase, "/feedback?open=access_request-ar1#waiting"),
	notification.KindRequestReminder:        approval.PortalLink(guardBase, "apr_1"),
	notification.KindInsightDecision:        notification.PortalLink(guardBase, "/knowledge/insights/i1"),
	notification.KindFeedbackReceived:       notification.PortalLink(guardBase, "/feedback#thread-th1"),
	notification.KindVerificationExpiring:   guardBase + "/portal/assets/a1",
	notification.KindAssetGone:              guardBase + "/portal/assets/a1",
	notification.KindAddressAdded:           "",
	notification.KindVendorLibraryUntrusted: guardBase + "/portal/automations/s1",
	notification.KindThreadStatus:           threadLink(threadTargetInfo{link: notification.PortalLink(guardBase, "/prompts/p1")}, "th1"),
	notification.KindValidationAnswer:       threadLink(threadTargetInfo{link: notification.PortalLink(guardBase, "/assets/a1")}, "th1"),
	notification.KindValidationRequest:      threadLink(threadTargetInfo{link: notification.PortalLink(guardBase, "/feedback#thread-th1")}, "th1"),
}

// guardPeople are the recipients by the roles the directory records: one
// whose persona has no area at all, one with every area, an administrator.
var guardPeople = map[string][]string{
	"nobody@example.com": {"nobody"},
	"staff@example.com":  {"staff"},
	"root@example.com":   {"admin"},
}

func guardChecker() *access.Checker {
	off := false
	none := persona.PortalAccess{
		Assets: persona.PortalShared, Resources: persona.PortalNone, Knowledge: persona.PortalNone, Catalog: persona.PortalNone,
		APIs: persona.PortalNone, ScratchTables: persona.PortalNone,
		Feedback: &off, Prompts: &off, Automations: &off, Sites: &off, Search: &off, Memory: &off,
	}
	return access.New(access.Config{
		AdminRule: func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" },
		PortalPermissions: func(roles []string) persona.PortalAccess {
			if len(roles) == 1 && roles[0] == "staff" {
				return persona.FullPortalAccess()
			}
			return none
		},
	})
}

func guardLookup(_ context.Context, _, email string) (user *access.User, personaName string) {
	return &access.User{Email: email, Roles: guardPeople[email]}, ""
}

// declaredKinds are the Kind* constants pkg/notification declares.
func declaredKinds(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "../../../pkg/notification/notification.go", nil, 0)
	require.NoError(t, err)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok {
			for i, name := range vs.Names {
				if i >= len(vs.Values) || !strings.HasPrefix(name.Name, "Kind") {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
		}
		return true
	})
	require.NotEmpty(t, out)
	return out
}

// TestEveryKindsLinkOpensForItsRecipient goes through every notification
// kind: written through the enqueuer with the platform's guard, the link a
// recipient without the areas its page belongs to is given opens a page they
// open, a recipient who opens the page keeps the link as written, and a
// recipient who reads no feedback thread is told about none.
func TestEveryKindsLinkOpensForItsRecipient(t *testing.T) {
	queue := &recordQueue{}
	InstallRecipientGuard(guardBase, guardLookup, guardChecker())
	t.Cleanup(func() { notification.SetGuard(nil) })
	checker := guardChecker()

	for _, kind := range declaredKinds(t) {
		// One for each kind: a person is told of at most 30 things at once.
		enq := notification.NewEnqueuer(defaultPrefs{}, queue, notification.DailyAt{Hour: 13})
		t.Cleanup(enq.Close)
		link, ok := kindLinks[kind]
		require.True(t, ok, "notification kind %q has no link in kindLinks: add the link the platform writes for it", kind)
		for email, roles := range guardPeople {
			before := len(queue.snapshot())
			_, err := enq.Notify(context.Background(), email, notification.CategoryAlert, notification.Payload{Kind: kind, Link: link})
			require.NoError(t, err)
			rows := queue.snapshot()
			u := &access.User{Email: email, Roles: roles}
			if notification.IsThreadKind(kind) && !portalperm.ReadsThreads(checker.Portal(u), checker.IsAdmin(u)) {
				require.Len(t, rows, before, "%s: %s reads no thread and is not told about one", kind, email)
				continue
			}
			require.Len(t, rows, before+1, "%s to %s", kind, email)
			got := rows[len(rows)-1].Payload.Link
			assert.True(t, portalperm.PageOpens(checker.Portal(u), checker.IsAdmin(u), got),
				"%s: %s is linked to %q, a page they cannot open", kind, email, got)
			if link == "" || portalperm.PageOpens(checker.Portal(u), checker.IsAdmin(u), link) {
				assert.Equal(t, link, got, "%s: %s opens %q and keeps it", kind, email, link)
			} else {
				assert.Equal(t, guardBase+"/portal"+InboxNotificationsRoute, got, "%s: %s is sent to their Inbox", kind, email)
			}
		}
	}
}

// TestEveryKindsLinkOpens_TheRequestsAPersonIsNamedOn holds the two links
// #2907 moved for the people a request names: an approval request opens on
// its own page and an access request on Waiting on you, both for a
// recipient with no area at all.
func TestEveryKindsLinkOpens_TheRequestsAPersonIsNamedOn(t *testing.T) {
	g := RecipientGuard(guardBase, guardLookup, guardChecker())
	for _, kind := range []string{notification.KindApprovalRequest, notification.KindAccessRequest, notification.KindRequestHanded, notification.KindRequestReminder} {
		link, tell := g(context.Background(), "nobody@example.com", notification.Payload{Kind: kind, Link: kindLinks[kind]})
		assert.True(t, tell, kind)
		assert.Equal(t, kindLinks[kind], link, kind)
	}
}

// TestRecipientGuard_WithoutAResolverLeavesTheLink covers a guard built with
// nothing to judge by, and a recipient the directory does not know.
func TestRecipientGuard_WithoutAResolverLeavesTheLink(t *testing.T) {
	admin := notification.Payload{Kind: notification.KindChannel, Link: notification.PortalLink(guardBase, "/admin/storage")}
	ctx := context.Background()
	for _, g := range []notification.Guard{RecipientGuard(guardBase, nil, guardChecker()), RecipientGuard(guardBase, guardLookup, nil)} {
		link, tell := g(ctx, "x@example.com", admin)
		assert.True(t, tell)
		assert.Equal(t, admin.Link, link)
	}

	unknown := func(context.Context, string, string) (*access.User, string) { return nil, "" }
	link, tell := RecipientGuard(guardBase, unknown, guardChecker())(ctx, "x@example.com", admin)
	assert.True(t, tell)
	assert.Equal(t, admin.Link, link, "an unknown recipient (an API key's identity) keeps the link; the portal decides on open")
	_, tell = RecipientGuard(guardBase, unknown, guardChecker())(ctx, "x@example.com", notification.Payload{Kind: notification.KindMention})
	assert.False(t, tell, "an unknown person reads no thread")
}

// TestSetGuard_Nil removes the guard.
func TestSetGuard_Nil(t *testing.T) {
	queue := &recordQueue{}
	enq := notification.NewEnqueuer(defaultPrefs{}, queue, notification.DailyAt{Hour: 13})
	t.Cleanup(enq.Close)
	notification.SetGuard(func(context.Context, string, notification.Payload) (string, bool) { return "replaced", false })
	notification.SetGuard(nil)
	_, err := enq.Notify(context.Background(), "a@example.com", notification.CategoryAlert, notification.Payload{Kind: notification.KindAlert, Link: "kept"})
	require.NoError(t, err)
	assert.Equal(t, "kept", queue.snapshot()[0].Payload.Link)
}
