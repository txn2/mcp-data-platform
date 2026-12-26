package shareguest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
)

// pathKeyToken is the mux path parameter carrying the share's viewer token,
// matching the portal's public route patterns.
const pathKeyToken = "token"

// uniformResponse is the body POST request-link answers a program with. It is
// identical for a valid email share, a link share with no recipient, a
// revoked or expired share, and an unknown token, so the endpoint confirms
// nothing about any share to a caller who merely holds a URL.
const uniformResponse = "If this share names an email address, a one-time view link has been sent to it."

// logKeyError and logKeyShareID are the structured-logging keys used by the
// silent failure paths.
const (
	logKeyError   = "error"
	logKeyShareID = "share_id"
)

// maxFormBytes bounds the forms these pages post: a message of 1,000
// characters, encoded.
const maxFormBytes = 16 << 10

// formTokenField carries Person.FormToken in a form.
const formTokenField = "form_token"

// HandleRequestLink serves POST /portal/view/{token}/request-link: it issues
// a one-time view link to the share's stored recipient address when the share
// qualifies, and answers uniformly either way: a program with JSON, a browser
// with the page that says where to look. The portal registers it on the
// public mux inside the rate limiter and outside the access gate, since its
// whole audience is callers the gate refuses.
func (s *Service) HandleRequestLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	token := r.PathValue(pathKeyToken)
	allowed := s.tryIssueLink(r.Context(), token)
	if !pageframe.WantsPage(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = wirejson.Encode(w, map[string]string{"message": uniformResponse})
		return
	}
	step := stepSent
	switch {
	case !allowed:
		step = stepMany
	case r.PostFormValue("again") != "":
		step = stepAgain
	}
	back(w, r, token, step)
}

// back leads to the share's own page, which says what happened in step, one of
// the constants or "": loading that page again asks for nothing. The token of
// the request is escaped here, so it stays one segment of a path of this host.
func back(w http.ResponseWriter, r *http.Request, token, step string) {
	query := ""
	if step != "" {
		query = "?" + stepParam + "=" + step
	}
	http.Redirect(w, r, viewRoot+url.PathEscape(token)+query, http.StatusSeeOther)
}

// addressed resolves the share behind token when it is one a link could be
// asked for: live, not public, and naming an address.
func (s *Service) addressed(ctx context.Context, token string) (ShareInfo, bool) {
	if token == "" || !s.linksEnabled() {
		return ShareInfo{}, false
	}
	share, ok := s.resolve(ctx, token)
	if !ok || !share.Live() || share.Public || share.RecipientEmail == "" {
		return ShareInfo{}, false
	}
	return share, true
}

// nextAsk reports whether the hour's links are used up, and when the next can
// be asked for.
func (s *Service) nextAsk(ctx context.Context, shareID string) (free time.Time, full bool) {
	_, since := s.claimWindow()
	asked, err := s.links.AskedSince(ctx, shareID, since)
	if err != nil || len(asked) < maxLinksPerWindow {
		return time.Time{}, false
	}
	return asked[len(asked)-maxLinksPerWindow].Add(linkCapWindow), true
}

// tryIssueLink records that a link was asked for and emails one when the
// share's address may have it. It reports false only when the hour's links
// are used up. A link is counted whether it is sent or not, so the most asks
// reads the same for an address with an account, which is never sent one.
// Failures are logged, never surfaced.
func (s *Service) tryIssueLink(ctx context.Context, token string) bool {
	share, ok := s.addressed(ctx, token)
	if !ok {
		return true
	}
	warn := func(what string, err error) {
		slog.WarnContext(ctx, "share guest link: "+what, logKeyError, logsan.SanitizeForLog(err.Error()), logKeyShareID, share.ID)
	}
	otk, hash, err := mintOTK()
	if err != nil {
		warn("token generation failed", err)
		return true
	}
	now, since := s.claimWindow()
	until := now.Add(LinkTTL)
	before, ok, err := s.links.Issue(ctx, Link{ID: uuid.New().String(), ShareID: share.ID, TokenHash: hash, CreatedAt: now, ExpiresAt: until}, since, maxLinksPerWindow)
	if err != nil {
		warn("recording it failed", err)
		return true
	}
	if !ok {
		return false
	}
	if s.accountOf != nil && s.accountOf(ctx, share.RecipientEmail) {
		return true // signs in, and is sent nothing (#2092); the token goes nowhere
	}
	if err := s.send(ctx, GuestLink{Share: share, URL: s.baseURL + viewPath(share.Token) + "/guest?otk=" + otk, Until: until, Again: before > 0}); err != nil {
		warn("send failed", err)
	}
	return true
}

// Requests asks an item's owner for access, as the portal does (#2090).
type Requests interface {
	// Pending is the person's request that has no answer yet.
	Pending(ctx context.Context, share ShareInfo, who *Person) (asked Asked, ok bool)
	// Ask records the request and tells the owner. ErrAskedOften refuses a
	// fourth in a day, ErrHasAccess someone who opens the item already, and
	// ErrGone a request for an item that was deleted.
	Ask(ctx context.Context, share ShareInfo, who *Person, message string) error
}

// Asked is a request for access: when it was made, and the address of whoever
// answers it, who may not be the person who made the link.
type Asked struct {
	At    time.Time
	Owner string
}

// Errors of Requests.Ask.
var (
	ErrAskedOften = errors.New("asked for too often today")
	ErrHasAccess  = errors.New("has access already")
	ErrGone       = errors.New("the item is gone")
)

// HandleAsk serves POST /portal/view/{token}/ask for someone signed in whom
// the share does not admit, or whose link has ended (#3531): it asks the
// item's owner for access. It tells the caller nothing about an unknown token
// that the page itself does not. person reads who is signed in from the request
// once it carries the token of the form, where a write by cookie needs one.
func (s *Service) HandleAsk(w http.ResponseWriter, r *http.Request, person func(*http.Request) *Person) {
	token := r.PathValue(pathKeyToken)
	if http.NewCrossOriginProtection().Check(r) != nil {
		http.Error(w, "a request for access is sent from its own page", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	share, ok := s.resolve(r.Context(), token)
	if !ok {
		s.Unknown(w, r)
		return
	}
	if token := r.PostFormValue(formTokenField); token != "" {
		r.Header.Set(browsersession.CSRFHeaderName, token)
	}
	who := person(r)
	if !s.mayAsk(who, share) {
		back(w, r, token, "")
		return
	}
	err := s.requests.Ask(r.Context(), share, who, message(r))
	switch {
	case err == nil:
		back(w, r, token, stepAsked)
	case errors.Is(err, ErrAskedOften):
		back(w, r, token, stepOften)
	case errors.Is(err, ErrHasAccess):
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect -- a path of this host, with the item's id escaped
		http.Redirect(w, r, share.portalPath(), http.StatusSeeOther)
	case errors.Is(err, ErrGone):
		s.Deleted(w, r, http.StatusGone, "this has been deleted", share.SharedBy)
	default:
		s.Failed(w, r, http.StatusInternalServerError, "the request could not be sent", err)
	}
}

// mayAsk reports whether who can ask the owner of what is shared for access.
func (s *Service) mayAsk(who *Person, share ShareInfo) bool {
	return who != nil && who.MayAsk && s.requests != nil && share.item()
}

// message is what the person wrote, cut at the length the page allows.
func message(r *http.Request) string {
	m := []rune(strings.TrimSpace(r.PostFormValue(pageframe.AskField)))
	return string(m[:min(len(m), pageframe.AskLimit)])
}

// HandleClaim serves GET /portal/view/{token}/guest?otk=...: it claims the
// one-time token and, on success, opens a guest session scoped to the share
// and redirects into the viewer. A used, expired, or foreign token redirects
// back to the landing page, which explains and re-offers the request button.
func (s *Service) HandleClaim(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue(pathKeyToken)
	if token == "" {
		http.NotFound(w, r)
		return
	}
	signed, ok := s.claimGuestSession(r.Context(), token, r.URL.Query().Get("otk"))
	if !ok {
		back(w, r, token, stepUsed)
		return
	}
	s.setGuestCookie(w, signed)
	back(w, r, token, "")
}

// claimGuestSession atomically consumes the one-time token for the share
// behind the viewer token and returns the signed guest session. ok is false
// when anything disqualifies the claim: unknown share, dead share, missing or
// already-used token, or a token minted for a different share.
func (s *Service) claimGuestSession(ctx context.Context, token, otk string) (string, bool) {
	if otk == "" || !s.linksEnabled() {
		return "", false
	}
	share, ok := s.resolve(ctx, token)
	if !ok || !share.Live() || share.RecipientEmail == "" {
		return "", false
	}
	now := s.now()
	claimed, err := s.links.Claim(ctx, hashOTK(otk), share.ID, now)
	if err != nil {
		slog.WarnContext(ctx, "share guest link: claim failed", logKeyError, logsan.SanitizeForLog(err.Error()), logKeyShareID, share.ID)
		return "", false
	}
	if !claimed {
		return "", false
	}
	signed, err := s.signGuestSession(share.ID, share.RecipientEmail)
	if err != nil {
		slog.WarnContext(ctx, "share guest link: session signing failed", logKeyError, logsan.SanitizeForLog(err.Error()), logKeyShareID, share.ID)
		return "", false
	}
	return signed, true
}
