// Package unsubhttp serves the no-login unsubscribe endpoint linked from every
// notification email footer and named by the RFC 8058 List-Unsubscribe header.
//
// It also mints and verifies the HMAC token that link carries, so the one place
// that decides a token is valid is the one place that acts on it. The opt-out
// it records is an ordinary preference write for the address the token names:
// email off for the email's category, or for every category (#2906). It
// stops email only; the Inbox keeps receiving.
package unsubhttp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// unsubMACLabel domain-separates the unsubscribe MAC from any other use of
// the key material.
const unsubMACLabel = "notification-unsubscribe:"

// UnsubToken returns the opaque token an email footer's unsubscribe link
// carries for recipient. The token binds the address with an HMAC so only a
// holder of the emailed link can opt that address out; it deliberately never
// expires, since a stale footer link that stops working strands exactly the
// recipient the link exists for. It grants nothing but the opt-out: prefs are
// keyed by bare email, so it works identically for account holders and
// recipients with no account (#1001).
func UnsubToken(key []byte, email string) string {
	email = canonicalEmail(email)
	return base64.RawURLEncoding.EncodeToString([]byte(email)) + "." +
		base64.RawURLEncoding.EncodeToString(unsubMAC(key, email))
}

// VerifyUnsubToken validates tok and returns the recipient address it was
// minted for. ok is false for a malformed token or a MAC mismatch.
func VerifyUnsubToken(key []byte, tok string) (email string, ok bool) {
	emailPart, macPart, found := strings.Cut(tok, ".")
	if !found {
		return "", false
	}
	emailBytes, err := base64.RawURLEncoding.DecodeString(emailPart)
	if err != nil {
		return "", false
	}
	mac, err := base64.RawURLEncoding.DecodeString(macPart)
	if err != nil {
		return "", false
	}
	email = canonicalEmail(string(emailBytes))
	if !hmac.Equal(mac, unsubMAC(key, email)) {
		return "", false
	}
	return email, true
}

// unsubMAC computes the HMAC binding an address to the unsubscribe action.
func unsubMAC(key []byte, email string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(unsubMACLabel + email))
	return mac.Sum(nil)
}

// canonicalEmail lowercases and trims an address so minting and verification
// agree with the preference store's keying.
func canonicalEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// unsubPage is the minimal branded page the unsubscribe endpoint confirms
// (or refuses) on. It is server-rendered with no scripts: the viewer may
// have no account and no session. When Confirm is set it renders a form
// whose single button POSTs back to the same URL (the token rides the query
// string), turning the opt-out into a deliberate click.
var unsubPage = template.Must(template.New("unsub").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}} - {{.Brand}}</title>
<style>
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Helvetica, Arial, sans-serif;
       background: #f4f5f7; color: #1a1d21; margin: 0; display: flex; min-height: 100vh;
       align-items: center; justify-content: center; }
.card { background: #fff; border: 1px solid #e2e4e8; border-radius: 8px; padding: 32px;
        max-width: 420px; margin: 16px; text-align: center; }
h1 { font-size: 17px; margin: 0 0 10px; }
p { font-size: 14px; color: #4a4f57; line-height: 1.5; margin: 0; }
.brand { font-size: 13px; font-weight: 700; margin-bottom: 18px; }
form { margin: 18px 0 0; }
button { padding: 10px 18px; border: 0; border-radius: 6px; background: #2563eb; color: #fff;
         font-size: 14px; font-weight: 600; font-family: inherit; cursor: pointer; }
button.secondary { background: #fff; color: #1a1d21; border: 1px solid #c9ccd2; }
form + form { margin-top: 10px; }
.note { margin-top: 18px; font-size: 13px; }
</style>
</head>
<body>
<div class="card">
<div class="brand">{{.Brand}}</div>
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{range .Actions}}<form method="post"><input type="hidden" name="scope" value="{{.Scope}}"><button type="submit"{{if .Secondary}} class="secondary"{{end}}>{{.Label}}</button></form>{{end}}
{{if .Settings}}<p class="note">Change any kind in Settings &gt; Notifications after signing in.</p>{{end}}
</div>
</body>
</html>
`))

// unsubPageData is the template context for unsubPage.
type unsubPageData struct {
	Brand, Title, Message string
	// Actions are the buttons the page offers, each a POST to the same URL.
	Actions []unsubAction
	// Settings adds the line naming where every kind is changed.
	Settings bool
}

// unsubAction is one button: what it turns off and what it says.
type unsubAction struct {
	Scope, Label string
	Secondary    bool
}

// Scopes a confirmation form posts.
const (
	// scopeCategory turns off email for the link's category.
	scopeCategory = "category"
	// scopeAll turns off email for every category.
	scopeAll = "all"
)

// UnsubscribeHandler serves GET and POST on
// /portal/notifications/unsubscribe?tok=...&c=<category>, the no-login
// opt-out linked from every notification email footer and named by the
// List-Unsubscribe header. A valid token turns off email for the email's
// category, or every category when the person asks or the link names none (a
// digest of several kinds, or a link minted before #2906). Every notification
// still reaches the Inbox, and one-time view links are unaffected: those are
// transactional sends the recipient asks for, not notifications.
//
// The category is not signed: the token alone proves the address's mailbox
// received the email, and its holder may turn off any of that address's
// email, so a changed category grants nothing the token does not.
type UnsubscribeHandler struct {
	Prefs notification.PrefsStore
	// Key signs and verifies the footer tokens; see UnsubToken.
	Key []byte
	// BrandName heads the confirmation page.
	BrandName string
}

// ServeHTTP routes the endpoint's three cases. GET renders a confirmation
// page and performs no mutation: corporate mail security layers (Safe Links,
// Proofpoint, and similar) prefetch URLs in message bodies, and the token is
// a bearer credential, so a mutating GET would let a recipient's own mail
// infrastructure silently opt them out (#1022). The opt-out records only on
// POST: either the RFC 8058 one-click body a mail provider sends on a real
// user action in its own UI, which turns off the email's category alone, or
// the confirmation page's form submit.
func (h *UnsubscribeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	email, ok := VerifyUnsubToken(h.Key, r.URL.Query().Get("tok"))
	category := linkCategory(r)
	switch {
	case r.Method == http.MethodPost && isOneClick(r):
		h.serveOneClick(w, r, email, ok, category)
	case !ok:
		h.renderInvalid(w)
	case r.Method == http.MethodPost:
		h.serveConfirm(w, r, email, category)
	default:
		h.renderConfirmPrompt(w, email, category)
	}
}

// linkCategory is the category the link names, or "" when it names none a
// person chooses email for.
func linkCategory(r *http.Request) string {
	c := r.URL.Query().Get("c")
	if notification.EmailCategory(c) {
		return c
	}
	return ""
}

// isOneClick reports an RFC 8058 one-click POST: a form body carrying exactly
// List-Unsubscribe=One-Click.
func isOneClick(r *http.Request) bool {
	return r.PostFormValue("List-Unsubscribe") == "One-Click"
}

// serveConfirm records the confirmation form's choice and renders the result.
func (h *UnsubscribeHandler) serveConfirm(w http.ResponseWriter, r *http.Request, email, category string) {
	if r.PostFormValue("scope") == scopeAll {
		category = ""
	}
	if !h.optOut(r, email, category) {
		h.renderPage(w, http.StatusInternalServerError, "Something went wrong",
			"The opt-out could not be recorded. Try the link again in a moment.")
		return
	}
	if category == "" {
		h.render(w, http.StatusOK, unsubPageData{
			Title: "All email is off",
			Message: email + " will no longer get notification emails, except a notice that an administrator changed how you sign in. " +
				"Everything still reaches your Inbox, and one-time view links you request from a share page still work. " +
				"Turn email back on in Settings > Notifications.",
		})
		return
	}
	label := notification.CategoryLabel(category)
	h.render(w, http.StatusOK, unsubPageData{
		Title:    label + " emails are off",
		Message:  email + " will no longer get emails about " + strings.ToLower(label) + ". " + label + " still reaches your Inbox.",
		Actions:  []unsubAction{{Scope: scopeAll, Label: "Also stop all other email", Secondary: true}},
		Settings: true,
	})
}

// serveOneClick records an RFC 8058 one-click opt-out. The response body is
// not shown to anyone, so it carries no page.
func (h *UnsubscribeHandler) serveOneClick(w http.ResponseWriter, r *http.Request, email string, ok bool, category string) {
	if !ok {
		http.Error(w, "invalid unsubscribe token", http.StatusBadRequest)
		return
	}
	if !h.optOut(r, email, category) {
		http.Error(w, "opt-out could not be recorded", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// renderConfirmPrompt renders the GET confirmation page, which offers the
// email's category first and every category second.
func (h *UnsubscribeHandler) renderConfirmPrompt(w http.ResponseWriter, email, category string) {
	if category == "" {
		h.render(w, http.StatusOK, unsubPageData{
			Title: "Stop notification emails?",
			Message: "Confirm to stop notification emails to " + email +
				". They keep reaching your Inbox, and one-time view links requested from a share page still work.",
			Actions: []unsubAction{{Scope: scopeAll, Label: "Stop all email"}},
		})
		return
	}
	label := notification.CategoryLabel(category)
	h.render(w, http.StatusOK, unsubPageData{
		Title: "Stop " + label + " emails?",
		Message: "Confirm to stop emails about " + strings.ToLower(label) + " to " + email +
			". They keep reaching your Inbox, and other kinds are emailed as before.",
		Actions: []unsubAction{
			{Scope: scopeCategory, Label: "Stop " + label + " emails"},
			{Scope: scopeAll, Label: "Stop all email instead", Secondary: true},
		},
	})
}

// renderInvalid renders the bad-token page.
func (h *UnsubscribeHandler) renderInvalid(w http.ResponseWriter) {
	h.renderPage(w, http.StatusBadRequest, "This unsubscribe link is not valid",
		"The link may be incomplete. Use the unsubscribe link from a notification email, or ask the sender to stop sharing with this address.")
}

// optOut turns off email for category, or for every category when category
// is "", reporting success.
func (h *UnsubscribeHandler) optOut(r *http.Request, email, category string) bool {
	update := notification.AllCategories(notification.ModeOff)
	if category != "" {
		update = notification.PrefsUpdate{Categories: map[string]string{category: notification.ModeOff}}
	}
	_, err := h.Prefs.Set(r.Context(), email, update)
	return err == nil
}

// renderPage writes one formless confirmation/refusal page.
func (h *UnsubscribeHandler) renderPage(w http.ResponseWriter, status int, title, message string) {
	h.render(w, status, unsubPageData{Title: title, Message: message})
}

// render writes one page. form-action 'self' admits exactly the confirmation
// form's same-URL POST under the otherwise deny-all policy.
func (h *UnsubscribeHandler) render(w http.ResponseWriter, status int, data unsubPageData) {
	data.Brand = h.BrandName
	if data.Brand == "" {
		data.Brand = "Data Platform"
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = unsubPage.Execute(w, data)
}
