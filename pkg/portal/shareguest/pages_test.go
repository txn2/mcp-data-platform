package shareguest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// browse is a browser opening the shared link in a window.
func browse(query string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/portal/view/tok1"+query, http.NoBody)
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	r.Header.Set("Sec-Fetch-Dest", "document")
	return r
}

var tags = regexp.MustCompile(`<[^>]*>`)

// words is a page's text as it is read.
func words(w *httptest.ResponseRecorder) string {
	_, body, _ := strings.Cut(w.Body.String(), "<main")
	return strings.Join(strings.Fields(strings.ReplaceAll(tags.ReplaceAllString(body, " "), "&#39;", "'")), " ")
}

func deny(s *Service, query string, d Denial) (page *httptest.ResponseRecorder, text string) {
	w := httptest.NewRecorder()
	s.Deny(w, browse(query), d)
	return w, words(w)
}

func refused(share ShareInfo, who *Person) Denial {
	return Denial{Status: http.StatusForbidden, Message: "sign in required", Share: share, Viewer: who}
}

func TestDeny_AnonymousIsOfferedBothWays(t *testing.T) {
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	w, text := deny(s, "", refused(fixtureShare(), nil))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, text, "Lena Fischer shared an item with you")
	assert.Contains(t, text, "If you have an account at ACME Data")
	assert.Contains(t, text, "Email me a link")
	body := w.Body.String()
	assert.Contains(t, body, `href="/portal/auth/login?return_to=%2Fportal%2Fview%2Ftok1"`)
	assert.Contains(t, body, `action="/portal/view/tok1/request-link"`)
	assert.NotContains(t, body, "<script")
	for _, secret := range []string{"bob@example.com", "lena@example.com"} {
		assert.NotContains(t, body, secret, "a page never shows an address")
	}
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "form-action 'self'")
}

// TestDeny_NamesNobodyWithoutAName: an address never stands in for a name.
func TestDeny_NamesNobodyWithoutAName(t *testing.T) {
	share := fixtureShare()
	share.SharedBy = "unnamed@example.com"
	s := newTestService(t, share, newMemLinkStore(), &mailRecorder{})
	w, text := deny(s, "", refused(share, nil))
	assert.Contains(t, text, "Someone shared an item with you")
	_, sent := deny(s, "?link=sent", refused(share, nil))
	assert.Contains(t, sent, "You can also contact the person who sent you the link.")
	assert.NotContains(t, w.Body.String(), "unnamed@example.com")
}

func TestDeny_WhatIsOffered(t *testing.T) {
	live := fixtureShare()
	noAddress := ShareInfo{ID: "sh1", Token: "tok1", AssetID: "a1", SharedBy: "lena@example.com"}
	s := newTestService(t, live, newMemLinkStore(), &mailRecorder{})

	w, text := deny(s, "", refused(noAddress, nil))
	assert.Contains(t, text, "If you do not have an account, ask Lena Fischer to share it with your email address.")
	assert.NotContains(t, w.Body.String(), "request-link", "there is no address to send a link to")

	noLinks := New(Config{Site: pageframe.Deployment{Brand: pageframe.Brand{Name: "ACME Data"}}})
	w, text = deny(noLinks, "", refused(live, nil))
	assert.Contains(t, text, "Sign in to view it.")
	assert.NotContains(t, w.Body.String(), "request-link", "a link that cannot be sent is not offered")

	_, text = deny(s, "?link=invalid", refused(live, nil))
	assert.Contains(t, text, "This link has expired or was already used.")
	assert.Contains(t, text, "Email me a new link")
}

func TestDeny_Ended(t *testing.T) {
	past := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	gone := func(change func(*ShareInfo)) Denial {
		share := fixtureShare()
		share.Expired, share.ExpiresAt = true, &past
		change(&share)
		return Denial{Status: http.StatusGone, Message: "This share link has expired.", Share: share}
	}
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	s.now = func() time.Time { return time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC) }

	w, text := deny(s, "", gone(func(*ShareInfo) {}))
	assert.Equal(t, http.StatusGone, w.Code)
	assert.Contains(t, text, "This link expired on December 19")
	assert.Contains(t, text, "Contact Lena Fischer for a new link. If you have an account, sign in to request access.")

	_, text = deny(s, "", gone(func(i *ShareInfo) { i.HideExpiration = true }))
	assert.Contains(t, text, "This link has expired")
	assert.NotContains(t, text, "December", "a hidden date is not shown")

	_, text = deny(s, "", gone(func(i *ShareInfo) { i.Revoked = true }))
	assert.Contains(t, text, "This link is no longer active")

	_, text = deny(s, "", Denial{Status: http.StatusGone, Share: gone(func(*ShareInfo) {}).Share, Viewer: &Person{Email: "carol@example.com"}})
	assert.Contains(t, text, "Contact Lena Fischer for a new link.")
	assert.NotContains(t, text, "Message Optional", "someone who may not ask is offered no form")
}

// requests stands in for the portal's access requests.
type requests struct {
	pending bool
	err     error
	asked   []string
}

func (f *requests) Pending(context.Context, ShareInfo, *Person) (Asked, bool) {
	return Asked{At: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), Owner: "lena@example.com"}, f.pending
}

func (f *requests) Ask(_ context.Context, share ShareInfo, who *Person, message string) error {
	if f.err != nil {
		return f.err
	}
	f.asked = append(f.asked, share.AssetID+" "+who.Email+" "+message)
	f.pending = true
	return nil
}

func ask(s *Service, who *Person, message string, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/portal/view/tok1/ask", strings.NewReader(url.Values{"message": {message}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.SetPathValue("token", "tok1")
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	s.HandleAsk(w, r, func(*http.Request) *Person { return who })
	return w
}

func TestAsk_FromTheRefusal(t *testing.T) {
	carol := &Person{UserID: "u3", Email: "carol@example.com", MayAsk: true}
	f := &requests{}
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	s.requests = f
	s.now = func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

	w, text := deny(s, "", refused(fixtureShare(), carol))
	assert.Contains(t, text, "This item was shared with another account You are signed in as carol@example.com .")
	assert.Contains(t, w.Body.String(), `action="/portal/view/tok1/ask"`)
	assert.Contains(t, w.Body.String(), "prompt=select_account")
	assert.NotContains(t, w.Body.String(), "bob@example.com")
	assert.NotContains(t, w.Body.String(), "request-link", "someone signed in is not the one-time link's reader")

	w = ask(s, carol, "  I need it for Monday.  ", nil)
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/portal/view/tok1?link=asked", w.Header().Get("Location"))
	assert.Equal(t, []string{"a1 carol@example.com I need it for Monday."}, f.asked)
	_, text = deny(s, "?link=asked", refused(fixtureShare(), carol))
	assert.Contains(t, text, "Lena Fischer has been notified. The decision will be sent to carol@example.com and to your Inbox in ACME Data.")
	_, text = deny(s, "", refused(fixtureShare(), carol))
	assert.Contains(t, text, "You requested access on December 21 as carol@example.com . Lena Fischer has not responded yet.")

	f.pending = false
	_, text = deny(s, "?link=often", refused(fixtureShare(), carol))
	assert.Contains(t, text, "Too many requests today")
	_, text = deny(s, "", refused(ShareInfo{Token: "tok1", AssetID: "a1"}, carol))
	assert.Contains(t, text, "You do not have access to this item")
	_, text = deny(s, "", refused(fixtureShare(), &Person{Email: "carol@example.com"}))
	assert.Contains(t, text, "Otherwise ask Lena Fischer to share it with carol@example.com .")
	w, text = deny(s, "", refused(fixtureShare(), &Person{UserID: "u4", Email: "made-up@users.example.com", Stated: "bob@example.com"}))
	assert.Contains(t, text, "Your email address is not verified You signed in with bob@example.com , but your organization has not verified this address.")
	assert.NotContains(t, w.Body.String(), "made-up")
	assert.NotContains(t, w.Body.String(), "/ask")
}

func TestAsk_Refusals(t *testing.T) {
	carol := &Person{UserID: "u3", Email: "carol@example.com", MayAsk: true}
	f := &requests{}
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	s.requests = f

	w := ask(s, carol, "", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	assert.Equal(t, http.StatusForbidden, w.Code, "another site cannot ask for them")
	w = ask(s, carol, "", func(r *http.Request) { r.SetPathValue("token", "none") })
	assert.Equal(t, http.StatusNotFound, w.Code)
	for _, who := range []*Person{nil, {Email: "guest@example.com"}} {
		w = ask(s, who, "", nil)
		assert.Equal(t, "/portal/view/tok1", w.Header().Get("Location"))
	}
	assert.Empty(t, f.asked)

	for err, to := range map[error]string{ErrAskedOften: "/portal/view/tok1?link=often", ErrHasAccess: "/portal/assets/a1"} {
		f.err = err
		assert.Equal(t, to, ask(s, carol, "", nil).Header().Get("Location"))
	}
	f.err = ErrGone
	w = ask(s, carol, "", func(r *http.Request) { r.Header.Set("Accept", "text/html") })
	assert.Equal(t, http.StatusGone, w.Code)
	assert.Contains(t, w.Body.String(), "This item was deleted")
	f.err = errors.New("db down at 10.0.0.1")
	w = ask(s, carol, "", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "10.0.0.1")
}

// TestRequestLink_InABrowser: a press leads to a page that says where to look,
// which reads the same whether or not the address was sent a link.
func TestRequestLink_InABrowser(t *testing.T) {
	press := func(s *Service, form string) string {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/view/tok1/request-link", strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "text/html")
		r.SetPathValue("token", "tok1")
		w := httptest.NewRecorder()
		s.HandleRequestLink(w, r)
		require.Equal(t, http.StatusSeeOther, w.Code)
		return w.Header().Get("Location")
	}
	var pages [2][]string
	for i, account := range []bool{false, true} {
		mail := &mailRecorder{}
		s := newTestService(t, fixtureShare(), newMemLinkStore(), mail)
		s.accountOf = func(context.Context, string) bool { return account }
		at := time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC)
		s.now = func() time.Time { return at }
		for n := range maxLinksPerWindow + 1 {
			form := ""
			if n > 0 {
				form = "again=1"
			}
			to := press(s, form)
			_, query, _ := strings.Cut(to, "?")
			_, text := deny(s, "?"+query, refused(fixtureShare(), nil))
			pages[i] = append(pages[i], to+text)
			at = at.Add(time.Minute)
		}
		assert.Equal(t, map[bool]int{false: maxLinksPerWindow, true: 0}[account], mail.sent())
	}
	assert.Equal(t, pages[0], pages[1], "an address with an account reads the same")
	assert.Contains(t, pages[0][0], "Check your email")
	assert.Contains(t, pages[0][1], "The link was sent again. Use the latest email.")
	assert.Contains(t, pages[0][5], "Use the link in the latest email, or try again after 11:00 PM UTC.")
}

func TestDeny_ProgramsGetPlainText(t *testing.T) {
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	for name, r := range map[string]*http.Request{
		"a program":                httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/portal/view/tok1/content", http.NoBody),
		"a picture the page loads": func() *http.Request { r := browse(""); r.Header.Set("Sec-Fetch-Dest", "image"); return r }(),
	} {
		w := httptest.NewRecorder()
		s.Deny(w, r, refused(fixtureShare(), nil))
		assert.Equal(t, http.StatusForbidden, w.Code, name)
		assert.Equal(t, "sign in required\n", w.Body.String(), name)
	}
}

// TestOtherAnswers are the lines of plain text that became pages (#3537), and
// a nil service, which answers as before it had any.
func TestOtherAnswers(t *testing.T) {
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	cases := map[string]struct {
		status        int
		text, program string
		answer        func(*Service, http.ResponseWriter, *http.Request)
	}{
		"unknown": {http.StatusNotFound, "This link does not open anything", "404 page not found\n", func(s *Service, w http.ResponseWriter, r *http.Request) { s.Unknown(w, r) }},
		"deleted": {http.StatusGone, "Lena Fischer shared an item with you that has since been deleted.", "This asset has been deleted.\n", func(s *Service, w http.ResponseWriter, r *http.Request) {
			s.Deleted(w, r, http.StatusGone, "This asset has been deleted.", "lena@example.com")
		}},
		"taken out": {http.StatusForbidden, "Item not found in this collection", "This asset is not in the collection.\n", func(s *Service, w http.ResponseWriter, r *http.Request) {
			s.NotInCollection(w, r, "tok1", "This asset is not in the collection.")
		}},
		"our fault": {http.StatusInternalServerError, "Something went wrong on our side. Your link is still valid.", "The content could not be loaded.\n", func(s *Service, w http.ResponseWriter, r *http.Request) {
			s.Failed(w, r, http.StatusInternalServerError, "The content could not be loaded.", errors.New("bucket sales-prod is gone"))
		}},
	}
	for name, c := range cases {
		w := httptest.NewRecorder()
		c.answer(s, w, browse(""))
		assert.Equal(t, c.status, w.Code, name)
		assert.Contains(t, words(w), c.text, name)
		assert.NotContains(t, w.Body.String(), "sales-prod", name)
		for _, svc := range []*Service{s, nil} {
			w = httptest.NewRecorder()
			c.answer(svc, w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/portal/view/tok1", http.NoBody))
			assert.Equal(t, c.status, w.Code, name)
			assert.Equal(t, c.program, w.Body.String(), name)
		}
	}
}

// TestDeny_EscapesWhatItIsGiven: names, addresses and tokens are text.
func TestDeny_EscapesWhatItIsGiven(t *testing.T) {
	const bad = `"><script>alert(1)</script>`
	s := newTestService(t, fixtureShare(), newMemLinkStore(), &mailRecorder{})
	s.nameOf = func(context.Context, string) string { return bad }
	w, _ := deny(s, "?link=invalid", refused(ShareInfo{Token: bad, RecipientEmail: bad, AssetID: bad}, nil))
	assert.NotContains(t, w.Body.String(), "<script")
	w, _ = deny(s, "", refused(ShareInfo{Token: bad, RecipientEmail: bad, AssetID: bad}, &Person{Email: bad}))
	assert.NotContains(t, w.Body.String(), "<script")
	assert.Contains(t, w.Body.String(), "&lt;script&gt;")
}

func TestInfoOf(t *testing.T) {
	now := time.Now()
	past, next := now.Add(-time.Hour), now.Add(time.Hour)
	assert.True(t, InfoOf(&portaldomain.Share{ExpiresAt: &past}, now).Expired)
	assert.False(t, InfoOf(&portaldomain.Share{ExpiresAt: &next}, now).Expired)
	assert.Equal(t, "/portal/collections/c%2F1", ShareInfo{CollectionID: "c/1"}.portalPath())
}
