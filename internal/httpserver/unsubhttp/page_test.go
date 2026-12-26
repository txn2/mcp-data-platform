package unsubhttp

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// memChoices keeps one address's choices as the database does.
type memChoices struct {
	c   notifyprefs.Choice
	err error
}

func newMem(over map[string]string) *memChoices {
	m := &memChoices{c: notifyprefs.Choice{Modes: notification.DefaultPrefs("").Categories, Before: map[string]string{}}}
	maps.Copy(m.c.Modes, over)
	return m
}

func (m *memChoices) Choice(context.Context, string) (notifyprefs.Choice, error) { return m.c, m.err }

func (m *memChoices) Choose(_ context.Context, _ string, change func(*notifyprefs.Choice)) error {
	if m.err != nil {
		return m.err
	}
	change(&m.c)
	return nil
}

type reader struct {
	t       *testing.T
	h       *UnsubscribeHandler
	target  string
	account bool
}

func newReader(t *testing.T, m *memChoices, category string, account bool) *reader {
	t.Helper()
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	r := &reader{t: t, account: account, target: "/portal/notifications/unsubscribe?tok=" + UnsubToken(unsubKey, "bob@example.com")}
	if category != "" {
		r.target += "&c=" + category
	}
	r.h = &UnsubscribeHandler{
		Choices: m, Key: unsubKey, Site: pageframe.Deployment{Brand: pageframe.Brand{Name: "Northwind Data", Help: "help@example.com"}, Portal: "/portal/"},
		Daily: notification.DailyAt{Hour: 7, Zone: zone}, HasAccount: func(context.Context, string) bool { return account },
	}
	return r
}

var tags = regexp.MustCompile(`<[^>]*>`)

func (r *reader) send(req *http.Request) (w *httptest.ResponseRecorder, text string) {
	r.t.Helper()
	w = httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	body := w.Body.String()
	if i := strings.Index(body, "<body"); i >= 0 {
		body = body[i:]
	}
	return w, strings.Join(strings.Fields(strings.ReplaceAll(tags.ReplaceAllString(body, ""), "&#39;", "'")), " ")
}

func (r *reader) open() string {
	r.t.Helper()
	w, text := r.send(httptest.NewRequestWithContext(r.t.Context(), http.MethodGet, r.target, http.NoBody))
	require.Equal(r.t, http.StatusOK, w.Code)
	return text
}

func (r *reader) press(pairs ...string) string {
	r.t.Helper()
	w, text := r.send(r.post(pairs...))
	require.Equal(r.t, http.StatusOK, w.Code)
	return text
}

func (r *reader) post(pairs ...string) *http.Request {
	form := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		form.Set(pairs[i], pairs[i+1])
	}
	req := httptest.NewRequestWithContext(r.t.Context(), http.MethodPost, r.target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestPage_OpeningChangesNothing(t *testing.T) {
	m := newMem(nil)
	r := newReader(t, m, notification.CategoryShare, true)
	text := r.open()
	assert.Contains(t, text, "Stop emails about items shared with you?")
	assert.Contains(t, text, "For bob@example.com. You will still receive these notifications in your Inbox in Northwind Data.")
	assert.Contains(t, text, "Send one daily email instead")
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryShare])

	text = newReader(t, m, notification.CategoryApproval, true).open()
	assert.Contains(t, text, "Someone may be waiting for your decision.")
}

func TestPage_StopOneAndBack(t *testing.T) {
	m := newMem(map[string]string{notification.CategoryShare: notification.ModeDaily})
	r := newReader(t, m, notification.CategoryShare, true)
	assert.Contains(t, r.open(), "bob@example.com receives these notifications in one daily email.")
	text := r.press("act", "one")
	assert.Contains(t, text, "bob@example.com will no longer receive emails about items shared with you.")
	assert.Contains(t, text, "Sign in to change each type of email in Settings, Notifications.")
	assert.Equal(t, notification.ModeOff, m.c.Modes[notification.CategoryShare])
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryComment], "another kind is left alone")
	r.press("act", "one") // pressed twice
	assert.Contains(t, r.open(), "These emails are already turned off")
	assert.Contains(t, r.press("act", "back"), "Emails are turned on")
	assert.Equal(t, notification.ModeDaily, m.c.Modes[notification.CategoryShare], "the earlier choice, not the default")
}

// TestPage_StopAllAfterOne: bringing everything back brings back the kind the
// page had just stopped, and leaves off what was off long before.
func TestPage_StopAllAfterOne(t *testing.T) {
	m := newMem(map[string]string{notification.CategoryAlert: notification.ModeOff, notification.CategoryComment: notification.ModeDaily})
	r := newReader(t, m, notification.CategoryShare, true)
	r.press("act", "one")
	text := r.press("act", "all")
	assert.Contains(t, text, "bob@example.com will no longer receive emails from Northwind Data, except account security emails, links you request yourself and reports sent to a distribution list that includes you.")
	assert.Equal(t, notification.ModeOff, state(m.c, notification.EmailCategories))
	text = r.press("act", "back", "from", "all")
	assert.Contains(t, text, "receives the same emails as before, including emails about items shared with you.")
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryShare])
	assert.Equal(t, notification.ModeDaily, m.c.Modes[notification.CategoryComment])
	assert.Equal(t, notification.ModeOff, m.c.Modes[notification.CategoryAlert])
}

func TestPage_OneEmailADayAndUndo(t *testing.T) {
	m := newMem(map[string]string{notification.CategoryAlert: notification.ModeOff})
	r := newReader(t, m, "", true)
	assert.Contains(t, r.open(), "Stop all emails?")
	text := r.press("act", "day")
	assert.Contains(t, text, "bob@example.com will receive everything in one daily email at about 7:00 AM, Chicago time.")
	assert.Equal(t, notification.ModeDaily, m.c.Modes[notification.CategoryShare])
	assert.Equal(t, notification.ModeOff, m.c.Modes[notification.CategoryAlert], "off stays off")
	assert.Contains(t, r.open(), "bob@example.com receives one daily email.")
	assert.Contains(t, r.press("act", "undo"), "Previous settings restored")
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryShare])
	assert.Equal(t, notification.ModeOff, m.c.Modes[notification.CategoryAlert])
}

// TestPage_NothingRemembered: emails that were turned off in the settings come
// at once when the page turns them on.
func TestPage_NothingRemembered(t *testing.T) {
	m := newMem(notification.AllCategories(notification.ModeOff).Categories)
	r := newReader(t, m, "", true)
	assert.Contains(t, r.open(), "All emails are already turned off")
	r.press("act", "back")
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryShare])
}

// TestPage_WithoutAnAccount names no Inbox and no settings.
func TestPage_WithoutAnAccount(t *testing.T) {
	r := newReader(t, newMem(nil), notification.CategoryShare, false)
	for _, text := range []string{r.open(), r.press("act", "one"), r.press("act", "all"), r.press("act", "back"), r.press("act", "day"), r.press("act", "undo")} {
		assert.NotContains(t, text, "Inbox")
		assert.NotContains(t, text, "Settings")
		assert.NotContains(t, text, "Go to Northwind")
	}
}

func TestPage_NotSaved(t *testing.T) {
	m := newMem(nil)
	m.err = errors.New("database is down at 10.0.0.1")
	r := newReader(t, m, notification.CategoryShare, true)
	assert.Contains(t, r.open(), "Stop emails about", "reading what is so already is not needed to ask")
	w, text := r.send(r.post("act", "one"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, text, "The emails have not been turned off.")
	assert.Regexp(t, `contact us with this reference number: [0-9A-F]{4}-[0-9A-F]{4}`, text)
	assert.NotContains(t, text, "10.0.0.1")
	_, text = r.send(r.post("act", "back"))
	assert.Contains(t, text, "The emails could not be turned on")
	w, _ = r.send(r.post("List-Unsubscribe", "One-Click"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestPage_BadLink(t *testing.T) {
	m := newMem(nil)
	r := newReader(t, m, notification.CategoryShare, true)
	r.target = "/portal/notifications/unsubscribe?tok=cut"
	for _, req := range []*http.Request{httptest.NewRequestWithContext(t.Context(), http.MethodGet, r.target, http.NoBody), r.post("act", "all"), r.post("List-Unsubscribe", "One-Click")} {
		w, _ := r.send(req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	}
	assert.Equal(t, notification.ModeImmediate, state(m.c, notification.EmailCategories))
}

// TestOneClick stops the email's own kind, and every kind for an email of
// several, with no page.
func TestOneClick(t *testing.T) {
	m := newMem(nil)
	w, body := newReader(t, m, notification.CategoryShare, true).send(newReader(t, m, notification.CategoryShare, true).post("List-Unsubscribe", "One-Click"))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, body)
	assert.Equal(t, notification.ModeOff, m.c.Modes[notification.CategoryShare])
	assert.Equal(t, notification.ModeImmediate, m.c.Modes[notification.CategoryComment])
	all := newReader(t, m, "", true)
	all.send(all.post("List-Unsubscribe", "One-Click"))
	assert.Equal(t, notification.ModeOff, state(m.c, notification.EmailCategories))
}

// TestPage_UnknownPressAsksAgain: a press this build does not know, and a
// category that is none, change nothing.
func TestPage_UnknownPressAsksAgain(t *testing.T) {
	m := newMem(nil)
	r := newReader(t, m, "<script>", true)
	assert.Contains(t, r.press("act", "everything"), "Stop all emails?")
	assert.Equal(t, notification.ModeImmediate, state(m.c, notification.EmailCategories))
}

func TestEveryCategoryHasWords(t *testing.T) {
	for _, c := range notification.EmailCategories {
		assert.NotEmpty(t, words[c], c)
	}
}
