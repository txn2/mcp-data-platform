package unsubhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

var unsubKey = []byte("unsubscribe-test-key-32-bytes-ok")

func TestUnsubTokenRoundTrip(t *testing.T) {
	tok := UnsubToken(unsubKey, "Bob@Example.com ")
	email, ok := VerifyUnsubToken(unsubKey, tok)
	require.True(t, ok)
	assert.Equal(t, "bob@example.com", email, "the token canonicalizes to the prefs store's keying")
}

func TestVerifyUnsubTokenRejectsForgery(t *testing.T) {
	tok := UnsubToken(unsubKey, "bob@example.com")

	_, ok := VerifyUnsubToken([]byte("a-different-key-32-bytes-long!!!"), tok)
	assert.False(t, ok, "a token minted under another key must not verify")

	_, ok = VerifyUnsubToken(unsubKey, tok+"x")
	assert.False(t, ok)

	_, ok = VerifyUnsubToken(unsubKey, "no-separator")
	assert.False(t, ok)

	_, ok = VerifyUnsubToken(unsubKey, "!!!.###")
	assert.False(t, ok, "undecodable segments must not verify")

	// Swapping in a different address under the same MAC must fail.
	other := UnsubToken(unsubKey, "carol@example.com")
	_, macPart, _ := strings.Cut(tok, ".")
	otherEmailPart, _, _ := strings.Cut(other, ".")
	_, ok = VerifyUnsubToken(unsubKey, otherEmailPart+"."+macPart)
	assert.False(t, ok)
}

// memPrefsStore records Set calls for handler tests.
type memPrefsStore struct {
	mu     sync.Mutex
	set    map[string]notification.Prefs
	setErr error
}

func newMemPrefsStore() *memPrefsStore { return &memPrefsStore{set: map[string]notification.Prefs{}} }

func (m *memPrefsStore) Get(_ context.Context, email string) (notification.Prefs, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.set[email]; ok {
		return p, nil
	}
	return notification.DefaultPrefs(email), nil
}

func (m *memPrefsStore) Set(ctx context.Context, email string, u notification.PrefsUpdate) (notification.Prefs, error) {
	if m.setErr != nil {
		return notification.Prefs{}, m.setErr
	}
	current, _ := m.Get(ctx, email)
	u.Apply(&current)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.set[email] = current
	return current, nil
}

func unsubRequest(tok string) *http.Request {
	return unsubRequestFor(tok, "")
}

// unsubRequestFor is the GET of the link an email of category carries; ""
// is a link from before links named a category.
func unsubRequestFor(tok, category string) *http.Request {
	url := "/portal/notifications/unsubscribe"
	if tok != "" {
		url += "?tok=" + tok
	}
	if category != "" {
		url += "&c=" + category
	}
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, url, http.NoBody)
}

// confirmRequest builds the POST the confirmation page's form submits: same
// URL as the GET, no one-click body.
func confirmRequest(tok string) *http.Request {
	return confirmRequestFor(tok, "", "")
}

// confirmRequestFor is the confirmation form's POST from a link of category,
// with the scope the button pressed carries.
func confirmRequestFor(tok, category, scope string) *http.Request {
	url := "/portal/notifications/unsubscribe?tok=" + tok
	if category != "" {
		url += "&c=" + category
	}
	body := ""
	if scope != "" {
		body = "scope=" + scope
	}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, url, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// TestUnsubscribeHandlerGetDoesNotMutate pins the scanner-prefetch guard
// (#1022): mail security layers GET every URL in a message body, so the GET
// must render the confirmation form and write nothing.
func TestUnsubscribeHandlerGetDoesNotMutate(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey, BrandName: "ACME Data"}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, unsubRequest(UnsubToken(unsubKey, "bob@example.com")))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `<form method="post"`)
	assert.Contains(t, w.Body.String(), "bob@example.com", "the page names the address it would opt out")
	assert.Contains(t, w.Body.String(), "ACME Data")
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "form-action 'self'")
	assert.Empty(t, prefs.set, "a bare GET must never record the opt-out")
}

// TestUnsubscribeHandler_LinkOfACategoryOffersIt (#2906): the link in a
// Feedback email offers to stop Feedback emails first and all email second,
// and writes nothing.
func TestUnsubscribeHandler_LinkOfACategoryOffersIt(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, unsubRequestFor(UnsubToken(unsubKey, "bob@example.com"), notification.CategoryComment))

	body := w.Body.String()
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, body, "Stop Feedback emails?")
	assert.Contains(t, body, `value="category"`)
	assert.Contains(t, body, "Stop all email instead")
	assert.Contains(t, body, "keep reaching your Inbox")
	assert.Empty(t, prefs.set)

	// A category no one chooses email for reads as a link that names none.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, unsubRequestFor(UnsubToken(unsubKey, "bob@example.com"), notification.CategoryAccount))
	assert.Contains(t, w.Body.String(), "Stop notification emails?")
	assert.NotContains(t, w.Body.String(), `value="category"`)
}

// TestUnsubscribeHandlerConfirmPostOptsOut proves the deliberate click works
// on a link from before links named a category: the form POST turns off all
// email and renders the confirmation page.
func TestUnsubscribeHandlerConfirmPostOptsOut(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey, BrandName: "ACME Data"}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, confirmRequest(UnsubToken(unsubKey, "bob@example.com")))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "All email is off")
	assert.Contains(t, w.Body.String(), "still reaches your Inbox")
	assert.Contains(t, w.Body.String(), "ACME Data")
	assert.NotContains(t, w.Body.String(), "<form", "the confirmation page offers no second form")

	stored, err := prefs.Get(context.Background(), "bob@example.com")
	require.NoError(t, err)
	assert.True(t, stored.AllOff(), "a confirmed form POST turns off every category")
	assert.Equal(t, notification.ModeImmediate, stored.ModeFor(notification.CategoryAccount), "account email is still sent")
}

// TestUnsubscribeHandler_ConfirmACategory (#2906): stopping one category
// leaves the others, and the page offers to stop the rest.
func TestUnsubscribeHandler_ConfirmACategory(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}
	tok := UnsubToken(unsubKey, "bob@example.com")

	w := httptest.NewRecorder()
	h.ServeHTTP(w, confirmRequestFor(tok, notification.CategoryComment, scopeCategory))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Feedback emails are off")
	assert.Contains(t, w.Body.String(), "Also stop all other email")
	stored, err := prefs.Get(context.Background(), "bob@example.com")
	require.NoError(t, err)
	assert.Equal(t, notification.ModeOff, stored.ModeFor(notification.CategoryComment))
	assert.Equal(t, notification.ModeImmediate, stored.ModeFor(notification.CategoryShare), "other categories keep their choice")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, confirmRequestFor(tok, notification.CategoryComment, scopeAll))
	assert.Contains(t, w.Body.String(), "All email is off")
	stored, err = prefs.Get(context.Background(), "bob@example.com")
	require.NoError(t, err)
	assert.True(t, stored.AllOff())
}

func TestUnsubscribeHandlerConfirmPostRejectsBadToken(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, confirmRequest("not-a-token"))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "not valid", "a browser POST gets a page, not a bare status")
	assert.Empty(t, prefs.set, "an invalid token writes nothing")
}

func TestUnsubscribeHandlerRejectsBadToken(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, unsubRequest("not-a-token"))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "not valid")
	assert.Empty(t, prefs.set, "an invalid token writes nothing")
}

// oneClickRequest builds the RFC 8058 POST a mail provider sends: the token
// URL from the List-Unsubscribe header with the fixed form body.
func oneClickRequest(tok string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/portal/notifications/unsubscribe?tok="+tok,
		strings.NewReader("List-Unsubscribe=One-Click"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// TestUnsubscribeHandlerOneClickPost proves the RFC 8058 path records the
// opt-out with no page: the caller is a mail provider, not a browser.
func TestUnsubscribeHandlerOneClickPost(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey, BrandName: "ACME Data"}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, oneClickRequest(UnsubToken(unsubKey, "bob@example.com")))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "<html", "one-click must not return a page requiring interaction")

	stored, err := prefs.Get(context.Background(), "bob@example.com")
	require.NoError(t, err)
	assert.True(t, stored.AllOff(), "a one-click POST from a link that names no category turns off all email")
}

// TestUnsubscribeHandler_OneClickStopsTheEmailsCategory (#2906): a mail
// provider's one-click on a Shares email turns off Shares alone.
func TestUnsubscribeHandler_OneClickStopsTheEmailsCategory(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/portal/notifications/unsubscribe?tok="+UnsubToken(unsubKey, "bob@example.com")+"&c="+notification.CategoryShare,
		strings.NewReader("List-Unsubscribe=One-Click"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	stored, err := prefs.Get(context.Background(), "bob@example.com")
	require.NoError(t, err)
	assert.Equal(t, notification.ModeOff, stored.ModeFor(notification.CategoryShare))
	assert.Equal(t, notification.ModeImmediate, stored.ModeFor(notification.CategoryComment))
}

func TestUnsubscribeHandlerOneClickRejectsBadToken(t *testing.T) {
	prefs := newMemPrefsStore()
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, oneClickRequest("not-a-token"))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Empty(t, prefs.set, "an invalid token writes nothing")
}

func TestUnsubscribeHandlerOneClickReportsStoreFailure(t *testing.T) {
	prefs := newMemPrefsStore()
	prefs.setErr = errors.New("db down")
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, oneClickRequest(UnsubToken(unsubKey, "bob@example.com")))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestUnsubscribeHandlerReportsStoreFailure(t *testing.T) {
	prefs := newMemPrefsStore()
	prefs.setErr = errors.New("db down")
	h := &UnsubscribeHandler{Prefs: prefs, Key: unsubKey}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, confirmRequest(UnsubToken(unsubKey, "bob@example.com")))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "could not be recorded")
}

// TestUnsubscribeHandler_EscapesTheAddress: the address comes from a signed
// link, and is still written as text, on the question and on the answer.
func TestUnsubscribeHandler_EscapesTheAddress(t *testing.T) {
	const bad = `<script>alert(1)</script>`
	h := &UnsubscribeHandler{Prefs: newMemPrefsStore(), Key: []byte("k"), BrandName: bad}
	tok := UnsubToken(h.Key, bad+"@example.com")
	for name, req := range map[string]*http.Request{
		"question": unsubRequest(tok), "question, one kind": unsubRequestFor(tok, notification.CategoryShare),
		"answer": confirmRequest(tok), "answer, one kind": confirmRequestFor(tok, notification.CategoryShare, scopeCategory),
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, name)
		assert.NotContains(t, rec.Body.String(), "<script", name)
		assert.GreaterOrEqual(t, strings.Count(rec.Body.String(), "&lt;script&gt;"), 2, name)
	}
}
