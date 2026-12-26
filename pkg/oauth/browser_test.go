package oauth

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/oauthconsent"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// browse opens an address as a browser does, with cookies.
func browse(server *Server, method, address string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, address, strings.NewReader(form.Encode()))
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	return w
}

func holdsAll(t *testing.T, what string, w *httptest.ResponseRecorder, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s does not say %q:\n%.1500s", what, want, w.Body.String())
		}
	}
}

func consentIDOf(t *testing.T, page *httptest.ResponseRecorder) string {
	t.Helper()
	m := consentIDPattern.FindStringSubmatch(page.Body.String())
	if m == nil {
		t.Fatalf("no question: %.600s", page.Body.String())
	}
	return m[1]
}

func TestConsentInABrowser_AnAnswerIsShownOnTheWay(t *testing.T) {
	server, storage := consentServer(t, "Claude", ConsentBranding{})
	page := signIn(t, server)
	id, cookies := consentIDOf(t, page), page.Result().Cookies()

	allowed := browse(server, http.MethodPost, ConsentPath, url.Values{"consent_id": {id}, "decision": {"allow"}}, cookies)
	if allowed.Code != http.StatusOK || allowed.Header().Get("Location") != "" {
		t.Fatalf("allow = %d %q", allowed.Code, allowed.Header().Get("Location"))
	}
	holdsAll(t, "the answer", allowed, "<h1>Access allowed</h1>", "claude.ai", "You are redirected automatically.")
	_, to, ok := strings.Cut(allowed.Header().Get("Refresh"), "; url=")
	back, err := url.Parse(to)
	if !ok || err != nil || !strings.HasPrefix(to, consentRedirect+"?") || back.Query().Get("code") == "" || back.Query().Get("state") != "client-state" {
		t.Fatalf("the page goes on to %q", allowed.Header().Get("Refresh"))
	}
	if len(storage.codes) != 1 {
		t.Fatalf("%d codes", len(storage.codes))
	}

	page = signIn(t, server)
	denied := browse(server, http.MethodPost, ConsentPath, url.Values{"consent_id": {consentIDOf(t, page)}, "decision": {"deny"}}, page.Result().Cookies())
	holdsAll(t, "the refusal", denied, "<h1>Access not allowed</h1>", "The application was not connected.")
	if !strings.Contains(denied.Header().Get("Refresh"), "error=access_denied") || len(storage.codes) != 1 {
		t.Fatalf("deny goes on to %q with %d codes", denied.Header().Get("Refresh"), len(storage.codes))
	}
}

func TestConsentInABrowser_TheQuestionLoadsAgainBeforeItEnds(t *testing.T) {
	server, _ := consentServer(t, "Claude", ConsentBranding{})
	page := signIn(t, server)
	id, cookies := consentIDOf(t, page), page.Result().Cookies()
	address := ConsentPath + "?consent_id=" + url.QueryEscape(id)
	if !strings.HasSuffix(page.Header().Get("Refresh"), "; url="+address) {
		t.Fatalf("the page loads %q again", page.Header().Get("Refresh"))
	}
	if other := browse(server, http.MethodGet, address, nil, nil); other.Code != http.StatusBadRequest || strings.Contains(other.Body.String(), "test@example.com") {
		t.Fatalf("a browser without the binding reads the question: %d", other.Code)
	}

	pending, _ := server.stateStore.GetState(context.Background(), consentKeyPrefix+id)
	pending.CreatedAt = time.Now().Add(-consentMaxAge + 2*time.Minute - time.Second)
	_ = server.stateStore.SaveState(context.Background(), consentKeyPrefix+id, pending)
	soon := browse(server, http.MethodGet, address, nil, cookies)
	holdsAll(t, "the late question", soon, "This request expires in 2 minutes, at ", "test@example.com", "Do not allow")
	if got := browse(server, http.MethodPost, ConsentPath, url.Values{"consent_id": {id}, "decision": {"allow"}}, cookies); got.Code != http.StatusOK {
		t.Fatalf("a question loaded again cannot be answered: %d", got.Code)
	}
	holdsAll(t, "the answered question", browse(server, http.MethodGet, address, nil, cookies), "This request was already answered")
}

func TestConsentInABrowser_AnotherAccountStartsTheSameRequestAgain(t *testing.T) {
	server, storage := consentServer(t, "Claude", ConsentBranding{})
	page := signIn(t, server)
	id, cookies := consentIDOf(t, page), page.Result().Cookies()
	address := ConsentPath + "?consent_id=" + url.QueryEscape(id) + "&account=other"
	to, err := url.Parse(browse(server, http.MethodGet, address, nil, cookies).Header().Get("Location"))
	if err != nil || to.Query().Get("prompt") != "select_account" || to.Query().Get("max_age") != "0" {
		t.Fatalf("another account leads to %v", to)
	}
	again, err := server.stateStore.GetState(context.Background(), to.Query().Get("state"))
	if err != nil || again.State != "client-state" || again.RedirectURI != consentRedirect || again.UserID != "" || again.ConsentBinding != "" {
		t.Fatalf("the request that goes on is %+v, %v", again, err)
	}
	if got := browse(server, http.MethodPost, ConsentPath, url.Values{"consent_id": {id}, "decision": {"allow"}}, cookies); got.Code != http.StatusBadRequest || len(storage.codes) != 0 {
		t.Fatalf("the question that was given up is still answered: %d", got.Code)
	}
	if got := browse(server, http.MethodGet, address, nil, cookies); got.Code != http.StatusBadRequest {
		t.Fatalf("and given up twice: %d", got.Code)
	}
}

// endedStore knows one client an administrator ended.
type endedStore struct{ *MemoryStorage }

func (endedStore) ClientEnded(_ context.Context, id string) (bool, error) { return id == "ended", nil }

func TestABrowserIsShownWhatAProgramReads(t *testing.T) {
	server, storage := consentServer(t, "Claude", ConsentBranding{})
	server.storage = endedStore{storage}
	server.SetConsentPages(pageframe.Deployment{Brand: pageframe.Brand{Name: "ACME Data", Help: "help@example.com"}}, func(context.Context, map[string]any) oauthconsent.Reach {
		return oauthconsent.Reach{Known: true, Read: []string{"sales"}}
	})
	good := url.Values{"response_type": {"code"}, "client_id": {consentClientID}, "redirect_uri": {consentRedirect}}
	with := func(key, value string) string {
		q := maps.Clone(good)
		q.Set(key, value)
		return "/oauth/authorize?" + q.Encode()
	}
	for name, tc := range map[string]struct{ address, page, program string }{
		"redirect":  {with("redirect_uri", "https://evil.example/<b>"), "invalid redirect address", "invalid redirect_uri"},
		"client":    {with("client_id", "nobody"), "unknown client", "invalid client_id"},
		"ended":     {with("client_id", "ended"), "This connection was removed", "invalid client_id"},
		"response":  {with("response_type", "token"), "unsupported response type", "unsupported response_type"},
		"challenge": {with("code_challenge", "abc"), "unsupported code challenge method", "code_challenge_method"},
		"state":     {"/oauth/callback?code=a&state=gone", "This request was already answered", "invalid_state"},
		"provider":  {"/oauth/callback?error=access_denied&error_description=Call+this+number", "The sign-in was not completed.", "Call this number"},
	} {
		t.Run(name, func(t *testing.T) {
			page := browse(server, http.MethodGet, tc.address, nil, nil)
			if page.Code != http.StatusBadRequest {
				t.Errorf("a browser is answered %d", page.Code)
			}
			holdsAll(t, "the page", page, tc.page, "ACME Data")
			for _, never := range []string{"evil.example", "Call this number"} {
				if strings.Contains(page.Body.String(), never) {
					t.Errorf("the page repeats %q", never)
				}
			}
			w := httptest.NewRecorder()
			server.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, tc.address, http.NoBody))
			if w.Header().Get("Content-Type") != "application/json" || !strings.Contains(w.Body.String(), tc.program) {
				t.Errorf("a program is answered %s %s", w.Header().Get("Content-Type"), w.Body.String())
			}
		})
	}

	holdsAll(t, "the question", signIn(t, server), "ACME Data", "Read data in 1 connection", "30 days after its last use")
	server.stateStore = refusingConsentStore{StateStore: server.stateStore}
	if err := server.stateStore.SaveState(context.Background(), "s", &AuthorizationState{ClientID: consentClientID, RedirectURI: consentRedirect, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	failed := browse(server, http.MethodGet, "/oauth/callback?code=a&state=s", nil, nil)
	holdsAll(t, "a failure", failed, "Sign-in could not be started", "contact us with this reference number")
	if failed.Code != http.StatusInternalServerError || strings.Contains(failed.Body.String(), ErrStorageFailure.Error()) {
		t.Errorf("a failure is %d and shows its cause", failed.Code)
	}
}
