package oauthconsent

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

var now = time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC)

func pages() Pages {
	return Pages{Of: pageframe.Deployment{Brand: pageframe.Brand{Name: "Harbor Stores", Help: "help@example.com"}}, Now: func() time.Time { return now }}
}

func drawn(q Question) *httptest.ResponseRecorder {
	if q.Asked.IsZero() {
		q.Asked = now
	}
	q.Post, q.Other = "/oauth/consent", "/oauth/consent?consent_id=c1&account=other"
	w := httptest.NewRecorder()
	pages().Ask(w, q)
	return w
}

func says(t *testing.T, w *httptest.ResponseRecorder, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(w.Body.String(), want) {
			_, page, _ := strings.Cut(w.Body.String(), "<main")
			t.Errorf("the page does not say %q:\n%s", want, page)
		}
	}
}

func TestTheQuestionSaysWhoWhereAndWhat(t *testing.T) {
	w := drawn(Question{
		Person: "sam@example.com", Client: "Shift helper", RedirectURI: "https://shift.example.com/callback", ID: "c1",
		Reach: Reach{Known: true, Read: []string{"Sales", "Stock"}, Change: []string{"Stock"}, Own: true, Act: true},
	})
	says(t, w, "Allow this application to access your account?", "<b>sam@example.com</b>", "<b>Shift helper</b>", "The name was provided by the application and has not been verified.", "<b>shift.example.com</b>",
		"https://shift.example.com/callback", "Read data in 2 connections", "Sales, Stock", "Change data in 1 connection", "Read and change your assets, resources and projects",
		"Start automations and send messages, where you are allowed to", "30 days after its last use", "This request expires after 10 minutes.")
	if body := w.Body.String(); strings.Index(body, "Do not allow</button>") > strings.Index(body, "Allow</button>\n</div>") || strings.Contains(body, "btn primary") || strings.Contains(body, "<script") {
		t.Error("the answers are not two equal buttons, the refusal first")
	}
	if got := w.Header().Get("Refresh"); got != "481; url=/oauth/consent?consent_id=c1" {
		t.Errorf("Refresh = %q", got)
	}
}

func TestTheQuestionWarns(t *testing.T) {
	soon := drawn(Question{Person: "s", RedirectURI: "https://a.example/", ID: "c1", Asked: now.Add(-8 * time.Minute)})
	says(t, soon, "This request expires in 2 minutes, at 10:02 PM.", "No name provided")
	if strings.Contains(soon.Body.String(), "for 10 minutes") || !strings.HasPrefix(soon.Header().Get("Refresh"), "121;") {
		t.Errorf("a late question: Refresh %q", soon.Header().Get("Refresh"))
	}
	says(t, drawn(Question{Client: "HARBOR-stores support", RedirectURI: "https://a.example/"}), "This name contains “Harbor Stores”.", "Check the return address.")
	says(t, drawn(Question{Client: "Harbor Stores", RedirectURI: "http://127.0.0.1:1/"}), "Allow it only if you started this request yourself.", "A program on this computer")
	says(t, drawn(Question{RedirectURI: "https://a.example/", Reach: Reach{Known: true}}), "None at the moment, because your account has no access yet.")
	if unknown := drawn(Question{RedirectURI: "https://a.example/"}).Body.String(); strings.Contains(unknown, "For example") || strings.Contains(unknown, "None at the moment") {
		t.Error("what is not known is claimed")
	}
}

func TestAnApplicationsNameIsText(t *testing.T) {
	for in, want := range map[string]string{
		"  Shift \n helper\t": "Shift helper",
		"safe\u202egnp.exe":   "safegnp.exe",
		"a\u200bb\x00":        "ab",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cleanName(strings.Repeat("é", 300)); got != strings.Repeat("é", 200)+"…" {
		t.Errorf("a long name is %d letters", len([]rune(got)))
	}
	if body := drawn(Question{Client: `<b onclick="x">`, RedirectURI: `https://a.example/"><script>`}).Body.String(); strings.Contains(body, "<script") || strings.Contains(body, "<b onclick") {
		t.Error("an application's words are markup")
	}
}

func TestTheAnswerGoesOnByItself(t *testing.T) {
	for back, want := range map[string]struct{ where, href string }{
		"https://shift.example.com/cb?code=1&state=2": {"<b>shift.example.com</b>", `href="https://shift.example.com/cb?code=1&amp;state=2"`},
		"http://127.0.0.1:52811/callback?code=1":      {"the program on this computer", `href="http://127.0.0.1:52811/callback?code=1"`},
		"com.example.shift://callback?code=1":         {"If your device asks whether to open the app, allow it.", `href="com.example.shift://callback?code=1"`},
	} {
		w := httptest.NewRecorder()
		pages().Answered(w, true, back)
		says(t, w, "<h1>Access allowed</h1>", want.where, want.href, "To remove a connection, write to <b>help@example.com</b>.")
		if w.Header().Get("Refresh") != "3; url="+back || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("headers %v", w.Header())
		}
	}
	w := httptest.NewRecorder()
	Pages{}.Answered(w, false, "https://a.example/?error=access_denied")
	says(t, w, "<h1>Access not allowed</h1>", "The application was not connected. Returning to <b>a.example</b>.")
	w = httptest.NewRecorder()
	Pages{}.Answered(w, true, "https://a.example/")
	says(t, w, "To remove a connection, contact an administrator.")
}

func TestUntil(t *testing.T) {
	for lasts, want := range map[time.Duration]string{0: "30 days", 24 * time.Hour: "1 day", 90 * time.Minute: "1 hour", 168 * time.Hour: "7 days"} {
		if got := until(lasts); got != want+" after its last use, or when an administrator removes it." {
			t.Errorf("until(%s) = %q", lasts, got)
		}
	}
	if Destination("::") != "::" {
		t.Error("an address that cannot be read is changed")
	}
}
