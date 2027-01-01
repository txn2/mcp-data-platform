package notifyrender

import (
	"flag"
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

var updateLetters = flag.Bool("update-letters", false, "rewrite testdata/letters.txt")

const (
	sam    = "sam.ortiz@example.com"
	lena   = "lena.fischer@example.com"
	marcus = "marcus.webb@example.com"
	jordan = "jordan.lee@example.com"
	priya  = "priya.shah@example.com"
	guest  = "guest@example.org"
	portal = "https://portal.example.com/portal"
)

// theDay is when every email of these tests is written: 10:10 in the morning
// in Chicago.
var theDay = time.Date(2026, 12, 22, 16, 10, 0, 0, time.UTC)

// letterRenderer is a deployment with every branding value, a directory that
// knows five people, and one asset that was deleted.
func letterRenderer(t *testing.T) *Renderer {
	t.Helper()
	now = func() time.Time { return theDay }
	t.Cleanup(func() { now = time.Now })
	chicago, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	r, err := NewRenderer(Branding{
		Name: "Data Platform", BaseURL: "https://portal.example.com", Zone: chicago, Daily: notification.DailyAt{Hour: 7, Zone: chicago},
		ImplementorName: "Example Corp", ImplementorURL: "https://example.com",
		TermsURL: "https://example.com/terms", PrivacyURL: "https://example.com/privacy", SupportContact: "help@example.com",
	})
	require.NoError(t, err)
	names := map[string]string{sam: "Sam Ortiz", lena: "Lena Fischer", marcus: "Marcus Webb", jordan: "Jordan Lee", priya: "Priya Shah"}
	r.SetDirectory(Directory{
		People: func(addresses []string) map[string]string {
			out := map[string]string{}
			for _, a := range addresses {
				if name, ok := names[a]; ok {
					out[a] = name
				}
			}
			return out
		},
		Gone: func(items []notification.About) []notification.About {
			var out []notification.About
			for _, i := range items {
				if i.ID == "old" {
					out = append(out, i)
				}
			}
			return out
		},
	})
	r.SetUnsubscribeURLFn(func(_, category string) string { return "https://portal.example.com/unsubscribe/token-" + category })
	return r
}

type sent struct {
	name  string
	batch []notification.Notification
}

func one(category string, p notification.Payload) []notification.Notification {
	if p.Link == "" {
		p.Link = portal + "/assets/a1#thread-t1"
	}
	return []notification.Notification{{Recipient: sam, Category: category, Payload: p, CreatedAt: theDay}}
}

func to(recipient string, ns []notification.Notification) []notification.Notification {
	ns[0].Recipient = recipient
	return ns
}

func failedRun(cause string, repeats int, trigger, message string) notification.Payload {
	return notification.Payload{
		Kind: notification.KindScriptRun, ItemTitle: "Nightly store report", Cause: cause, Repeats: repeats, Trigger: trigger, Held: true,
		Message: message, Link: portal + "/automations/s1/runs/r1",
		Run: &notification.RunFacts{StartedAt: theDay.Add(-8*time.Hour - 10*time.Minute), NextAt: theDay.Add(15*time.Hour + 50*time.Minute)},
	}
}

const trace = "Failure:\nTraceback (most recent call last):\n  Line 41, in load_receipts\n    store = row[\"store_id\"]\nKeyError: \"store_id\"\n\n" +
	"Last output:\nreading 14 files"

// letters are the emails of every kind, as they are stored in the queue.
func letters() []sent {
	about := func(kind, owner string) *notification.About {
		return &notification.About{Kind: kind, ID: "a1", Owner: owner}
	}
	const weekly, look = "Weekly sales by store", "The March numbers look low. Can you check them?"
	share := func(p notification.Payload) []notification.Notification {
		p.Actor = lena
		return one(notification.CategoryShare, p)
	}
	thread := func(p notification.Payload) []notification.Notification {
		p.ItemTitle, p.ItemID = weekly, "t1"
		return one(notification.CategoryComment, p)
	}
	status := func(s string, yours bool) []notification.Notification {
		return thread(notification.Payload{Kind: notification.KindThreadStatus, Actor: priya, Status: s, Yours: yours})
	}
	topic := func(kind string, opened bool, message string) []notification.Notification {
		return one(notification.CategoryComment, notification.Payload{
			Kind: kind, Opened: opened, Message: message, ItemTitle: "Which slate", ItemID: "th1", Actor: marcus,
			About: &notification.About{Kind: "project", ID: "p1"}, Link: portal + "/projects/p1/discussions/th1",
		})
	}
	approve := func(kind, s, message string) []notification.Notification {
		return one(notification.CategoryApproval, notification.Payload{
			Kind: kind, Status: s, Message: message, ItemTitle: "update opening hours", Actor: priya,
		})
	}
	conn := func(c notification.ConnectionAuth) []notification.Notification {
		c.Name, c.RevokedAt, c.AuthorizedBy = "Supplier orders", theDay.Add(3*time.Hour+2*time.Minute), priya
		return one(notification.CategoryConnectionAuth, notification.Payload{Kind: notification.KindConnectionAuth, Connection: &c})
	}
	report := &notification.Document{
		Title: "Store report for December 21",
		Body: "Sales were **$412,300**, 3% above last Monday. Two stores need a look.\n\n## Stores to look at\n\n" +
			"| Store | Sales |\n|---|---|\n| Harbor Street | $41,250 |\n| Old Mill | $41,113 |\n\n![Sales of the last 7 days](https://elsewhere.example.net/p.png)",
	}
	channel := one(notification.CategoryChannel, notification.Payload{Kind: notification.KindChannel, Document: report})
	channel[0].Channel = "Store operations"
	message := func(people notification.PeopleMessage, d *notification.Document) []notification.Notification {
		return one(notification.CategoryMessage, notification.Payload{Kind: notification.KindMessage, Actor: marcus, People: &people, Document: d})
	}
	return []sent{
		{"share", share(notification.Payload{Kind: notification.KindAsset, ItemTitle: weekly, Access: "viewer", Message: "Here are the numbers for Monday. Old Mill comes tomorrow."})},
		{"share edit", share(notification.Payload{Kind: notification.KindAsset, ItemTitle: weekly, Access: "editor"})},
		{"share collection", share(notification.Payload{Kind: notification.KindCollection, ItemTitle: "Monday reports", Access: "viewer", Assets: 9})},
		{"share persona", share(notification.Payload{Kind: notification.KindResource, ItemTitle: "Price list 2026.csv", Persona: "Store managers", Access: "viewer"})},
		{"share site", share(notification.Payload{Kind: notification.KindSite, ItemTitle: "handbook"})},
		{"share guest", to(guest, share(notification.Payload{Kind: notification.KindAsset, ItemTitle: weekly, Access: "viewer"}))},
		{"comment", thread(notification.Payload{Kind: notification.KindComment, Actor: marcus, Message: look})},
		{"feedback", thread(notification.Payload{Kind: notification.KindFeedback, Actor: marcus, Message: look, About: about("asset", sam)})},
		{"feedback on another's", thread(notification.Payload{Kind: notification.KindFeedback, Actor: marcus, Message: look, About: about("knowledge_page", lena)})},
		{"mention", thread(notification.Payload{Kind: notification.KindMention, Actor: marcus, Message: "@sam.ortiz(example.com) " + look})},
		{"topic", topic(notification.KindComment, true, "The dark one, or the light?")},
		{"topic, reply", topic(notification.KindComment, false, "The dark one.")},
		{"topic, named", topic(notification.KindMention, false, "@sam.ortiz(example.com) can you ask?")},
		{"topic, files only", topic(notification.KindComment, false, "")},
		{"received", thread(notification.Payload{Kind: notification.KindFeedbackReceived})},
		{"resolved", status("resolved", true)},
		{"resolved, others", status("resolved", false)},
		{"will not be done", status("wont_fix", true)},
		{"open again", status("open", true)},
		{"answered", status("answered", true)},
		{"acknowledged", status("acknowledged", true)},
		{"a status not known here", status("parked", true)},
		{"check", thread(notification.Payload{Kind: notification.KindValidationRequest, Actor: priya})},
		{"checked, solved", thread(notification.Payload{Kind: notification.KindValidationAnswer, Actor: marcus, Status: "validated"})},
		{"checked, not solved", thread(notification.Payload{Kind: notification.KindValidationAnswer, Actor: marcus, Status: "disputed", Message: "April is still low."})},
		{"approval asked", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindApprovalRequest, ItemTitle: "update opening hours", Actor: jordan,
			Message: "The new hours start on January 2.", Until: theDay.AddDate(0, 0, 7),
		})},
		{"approval asked, no end", approve(notification.KindApprovalRequest, "", "")},
		{"approval asked by the reader's own assistant", to(priya, approve(notification.KindApprovalRequest, "", ""))},
		{"handed over", approve(notification.KindRequestHanded, "", "You know these stores better.")},
		{"handed over, no message", approve(notification.KindRequestHanded, "", "")},
		{"reminded", approve(notification.KindRequestReminder, "", "")},
		{"reminded by the platform", one(notification.CategoryApproval, notification.Payload{Kind: notification.KindRequestReminder, ItemTitle: "update opening hours"})},
		{"approved", approve(notification.KindApprovalDecision, "approved", "")},
		{"not approved", approve(notification.KindApprovalDecision, "denied", "Two stores are missing. Add them and ask again.")},
		{"nobody answered", approve(notification.KindApprovalDecision, "expired", "")},
		{"answered before the answer was kept", approve(notification.KindApprovalDecision, "", "priya.shah@example.com approved it.")},
		{"requests wait", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindApprovalQueue, Review: &notification.ReviewQueue{Pending: 4, OldestAgeDays: 3, StaleCount: 2, StaleAfterDays: 2},
		})},
		{"access asked", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindAccessRequest, ItemTitle: weekly, Actor: jordan, About: about("asset", sam), Message: "I need it for the store visit on Monday.",
		})},
		{"access asked, to change it", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindAccessRequest, ItemTitle: weekly, Actor: jordan, Access: "editor", About: about("asset", lena),
		})},
		{"access given", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindAccessDecision, ItemTitle: weekly, Actor: jordan, Status: "approved", Access: "viewer",
		})},
		{"access refused", []notification.Notification{{Recipient: sam, Category: notification.CategoryApproval, Payload: notification.Payload{
			Kind: notification.KindAccessDecision, ItemTitle: weekly, Actor: jordan, Status: "declined",
		}}}},
		{"access, answer taken back", []notification.Notification{{Recipient: sam, Category: notification.CategoryApproval, Payload: notification.Payload{
			Kind: notification.KindAccessDecision, ItemTitle: weekly, Actor: jordan, Status: "pending",
		}}}},
		{"insight approved", one(notification.CategoryApproval, notification.Payload{Kind: notification.KindInsightDecision, ItemTitle: "Returns count twice.", Actor: priya, Status: "approved"})},
		{"insight declined", one(notification.CategoryApproval, notification.Payload{
			Kind: notification.KindInsightDecision, ItemTitle: "Returns count twice.", Actor: priya, Status: "declined", Message: "Only in the north.",
		})},
		{"alert", one(notification.CategoryAlert, notification.Payload{Kind: notification.KindAlert, Link: portal + "/admin/storage", Document: &notification.Document{
			Title: "Warning: the file storage is 92% full", Body: "The limit is 500 GB, and 460 GB are used. When it is full, new files are refused.", Suppressed: 3,
		}})},
		{"failed", one(notification.CategoryScriptRun, failedRun("script", 1, "schedule", trace))},
		{"failed 14 times", one(notification.CategoryScriptRun, failedRun("script", 14, "schedule", trace))},
		{"failed, a file", one(notification.CategoryScriptRun, func() notification.Payload {
			p := failedRun("script", 1, "data", trace)
			p.Run.NextAt, p.Run.File = time.Time{}, "prices.csv"
			return p
		}())},
		{"failed, a service", one(notification.CategoryScriptRun, failedRun("upstream", 1, "schedule", trace))},
		{"failed, a service, often", one(notification.CategoryScriptRun, failedRun("upstream", 4, "schedule", trace))},
		{"failed, memory", one(notification.CategoryScriptRun, failedRun("memory", 1, "schedule", trace))},
		{"did not run", one(notification.CategoryScriptRun, failedRun("refused", 1, "schedule", "Failure:\nthe script is disabled"))},
		{"failed, stored before this", one(notification.CategoryScriptRun, notification.Payload{Kind: notification.KindScriptRun, ItemTitle: "Nightly store report", Message: trace})},
		{"works again", one(notification.CategoryScriptRun, notification.Payload{
			Kind: notification.KindScriptRun, ItemTitle: "Nightly store report", Recovery: &notification.ScriptRecovery{
				FailedRuns: 3, FailingSince: theDay.AddDate(0, 0, -3).Add(-8*time.Hour - 10*time.Minute),
				RecoveredAt: theDay.Add(-8*time.Hour - 10*time.Minute), OpeningError: `KeyError: "store_id"`,
			},
		})},
		{"library", one(notification.CategoryScriptRun, notification.Payload{
			Kind: notification.KindVendorLibraryUntrusted, ItemTitle: "Payments kit", Message: "Nightly store report, Supplier orders",
		})},
		{"sign in", conn(notification.ConnectionAuth{IDPHost: "login.supplier.example.com", Reason: "invalid_grant"})},
		{"sign in, too late", conn(notification.ConnectionAuth{Reason: "refresh_expired"})},
		{"sign in, still", conn(notification.ConnectionAuth{Escalated: true, EscalatedAfterHours: 48})},
		{"sign in, soon", conn(notification.ConnectionAuth{IDPHost: "login.supplier.example.com", EndsAt: theDay.AddDate(0, 0, 5)})},
		{"no access", conn(notification.ConnectionAuth{
			IDPHost: "login.ledger.example.com", SignedAssertion: true, Reason: "invalid_grant", Description: "user has not approved this consumer",
		})},
		{"insights wait", one(notification.CategoryReviewQueue, notification.Payload{
			Kind: notification.KindReviewQueue, Review: &notification.ReviewQueue{Pending: 1, OldestAgeDays: 9, StaleCount: 1, StaleAfterDays: 7},
		})},
		{"verify", one(notification.CategoryVerification, notification.Payload{Kind: notification.KindVerificationExpiring, ItemTitle: weekly, Until: theDay.AddDate(0, 0, 7)})},
		{"asset gone", one(notification.CategoryMessage, notification.Payload{
			Kind: notification.KindAssetGone, ItemTitle: weekly, Message: "“Returns by region”, which it uses, was moved to Trash.",
		})},
		{"assigned, a work item", one(notification.CategoryAssigned, notification.Payload{
			Kind: notification.KindAssigned, Actor: marcus, ItemTitle: "Send the survey text after the sale", About: about("work_item", ""), Link: portal + "/projects/p1/work/WEB-12",
			Assigned: &notification.AssignedWork{Items: []string{"kp1"}, Reference: "WEB-12", Projects: []string{"p1"}, Project: "Customer survey"},
		})},
		{"assigned, several", one(notification.CategoryAssigned, notification.Payload{
			Kind: notification.KindAssigned, Actor: marcus, Link: portal + "/projects/p1/work",
			Assigned: &notification.AssignedWork{Items: make([]string, 20), Projects: []string{"p1"}, Project: "Customer survey"},
		})},
		{"assigned, several projects", one(notification.CategoryAssigned, notification.Payload{
			Kind: notification.KindAssigned, Actor: marcus, Link: portal + "/work",
			Assigned: &notification.AssignedWork{Items: make([]string, 3), Projects: []string{"p1", "p2"}},
		})},
		{"budget, a work item", one(notification.CategoryBudget, notification.Payload{
			Kind: notification.KindBudget, ItemTitle: "Send the survey text after the sale", About: about("work_item", ""), Link: portal + "/projects/p1/work/WEB-12",
			Budget: &notification.BudgetMark{Percent: 80, Of: "hours", Used: "32h", Budget: "40h", Left: "8h", Reference: "WEB-12"},
		})},
		{"budget, an epic", one(notification.CategoryBudget, notification.Payload{
			Kind: notification.KindBudget, ItemTitle: "Booking launch", About: about("epic", ""),
			Budget: &notification.BudgetMark{Percent: 100, Of: "hours", Used: "41h 30m", Budget: "40h"},
		})},
		{"goal, a project", one(notification.CategoryBudget, notification.Payload{
			Kind: notification.KindBudget, ItemTitle: "Customer survey", About: about("project", ""),
			Budget: &notification.BudgetMark{Percent: 100, Goal: true, Of: "answers", Used: "500", Budget: "500"},
		})},
		{"channel", channel},
		{"report", message(notification.PeopleMessage{SenderName: "Marcus Webb", Automation: "Nightly store report"}, report)},
		{"note", message(notification.PeopleMessage{SenderName: "Marcus Webb"}, &notification.Document{Title: "Please look at this before Monday", Body: look})},
		{"list", func() []notification.Notification {
			ns := message(notification.PeopleMessage{Automation: "Nightly store report"}, report)
			ns[0].Payload.DeliveryList = true
			return ns
		}()},
		{"asks for the portal", one(notification.CategoryApproval, notification.Payload{Kind: notification.KindAccessRequest, ItemTitle: "the portal", Actor: jordan})},
		{"gets the portal", one(notification.CategoryApproval, notification.Payload{Kind: notification.KindAccessDecision, ItemTitle: "the portal", Actor: priya, Status: "approved"})},
		{"address added", one(notification.CategoryAccount, notification.Payload{Kind: notification.KindAddressAdded, ItemTitle: "s.ortiz@example.org", Actor: priya})},
	}
}

// days are daily emails.
func days() []sent {
	at := func(id string) *notification.About {
		return &notification.About{Kind: "asset", ID: id, Owner: sam}
	}
	comment := func(who, id, title, said string) notification.Notification {
		return one(notification.CategoryComment, notification.Payload{Kind: notification.KindComment, Actor: who, ItemTitle: title, Message: said, About: at(id)})[0]
	}
	ask := one(notification.CategoryApproval, notification.Payload{Kind: notification.KindAccessRequest, ItemTitle: "Returns by region", Actor: jordan, Message: "I need it for the store visit on Monday."})[0]
	failed := one(notification.CategoryScriptRun, failedRun("script", 1, "schedule", trace))[0]
	gone := one(notification.CategoryShare, notification.Payload{Kind: notification.KindAsset, ItemTitle: "Old price list.csv", Actor: lena, About: at("old")})[0]
	many := func(n int) (out []notification.Notification) {
		for range n {
			out = append(out, comment(marcus, "a1", "Weekly sales by store", "The March numbers look low."))
		}
		return out
	}
	busy := slices.Concat([]notification.Notification{ask, failed, gone, comment(lena, "a2", "Opening checklist.pdf", "Is this the new version?")}, many(3))
	full := make([]notification.Notification, 12)
	for i := range full {
		full[i] = comment(marcus, "x"+strings.Repeat("i", i), "Report "+strings.Repeat("i", i+1), "Look.")
	}
	topic := func(id, title string) notification.Notification {
		return one(notification.CategoryComment, notification.Payload{
			Kind: notification.KindComment, Actor: marcus, ItemTitle: title, ItemID: id, Message: "What I found.",
			About: &notification.About{Kind: "project", ID: "p1"}, Link: portal + "/projects/p1/discussions/" + id,
		})[0]
	}
	strangers := []notification.Notification{gone, comment(marcus, "a1", "Weekly sales by store", "The March numbers look low.")}
	strangers[0].Recipient, strangers[0].Payload.About = guest, nil
	return []sent{
		{"day", busy},
		{"day, one item", many(10)},
		{"day, more than ten", full},
		{"day, one update", func() []notification.Notification {
			ns := many(1)
			ns[0].Digest = true
			return ns
		}()},
		{"day, no account", strangers},
		{"day, topics of one project", []notification.Notification{topic("th1", "Which slate"), topic("th2", "Rent"), topic("th1", "Which slate"), topic("old", "Deleted since")}},
		{"day, a channel", func() []notification.Notification {
			report := one(notification.CategoryChannel, notification.Payload{Kind: notification.KindChannel, Document: &notification.Document{Title: "Stock count", Body: "All **counted**."}})[0]
			report.Channel, report.Digest = "Store operations", true
			return []notification.Notification{report, report}
		}()},
		{"day, budgets", func() (ns []notification.Notification) {
			for _, of := range []string{"hours", "travel"} {
				ns = append(ns, one(notification.CategoryBudget, notification.Payload{
					Kind: notification.KindBudget, ItemTitle: "Booking launch", About: &notification.About{Kind: "epic", ID: "e1"},
					Budget: &notification.BudgetMark{Percent: 80, Of: of, Used: "8", Budget: "10", Left: "2"},
				})...)
			}
			return ns
		}()},
	}
}

// TestLettersReadAsWritten holds the words of every email: the sender, the
// subject, the line after it and the plain text. The HTML part must say each
// paragraph too. Run it with -update-letters after changing one, and read the
// difference.
func TestLettersReadAsWritten(t *testing.T) {
	r := letterRenderer(t)
	var out strings.Builder
	for _, s := range append(letters(), days()...) {
		email, err := r.Render(s.batch)
		require.NoError(t, err, s.name)
		_, _ = out.WriteString("==== " + s.name + "\nFrom: " + email.SenderName("") + "\nSubject: " + email.Subject + "\n\n" + email.Text + "\n")
		says := htmlWords(email.HTML)
		for line := range strings.SplitSeq(strings.Split(email.Text, "\n--\n")[0], "\n") {
			line = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(line), "> "), "- "), ":")
			if line == "" || strings.ContainsAny(line, "|*#[") || strings.Contains(line, "https://") {
				continue
			}
			assert.Contains(t, says, oneLine(line), "%s: the HTML part leaves out a line of the text part", s.name)
		}
	}
	if *updateLetters {
		require.NoError(t, os.WriteFile("testdata/letters.txt", []byte(out.String()), 0o600))
	}
	want, err := os.ReadFile("testdata/letters.txt")
	require.NoError(t, err)
	assert.Equal(t, string(want), out.String())
}

var (
	hidden = regexp.MustCompile(`(?s)<style>.*?</style>|<title>.*?</title>`)
	blocks = regexp.MustCompile(`</?(p|div|h1|h2|li|td|th|tr|pre|table)[^>]*>`)
	inline = regexp.MustCompile(`<[^>]+>`)
)

// htmlWords is what an email's HTML says, on one line.
func htmlWords(source string) string {
	source = blocks.ReplaceAllString(hidden.ReplaceAllString(source, ""), " ")
	return oneLine(html.UnescapeString(inline.ReplaceAllString(source, "")))
}
