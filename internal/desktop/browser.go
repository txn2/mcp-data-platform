package desktop

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
)

// The part of a sign-in that happens in the person's browser.

const (
	// signInCookie holds a sign-in while this browser is in the middle of it.
	// It is not the portal's cookie, which a sign-in of the app never touches.
	signInCookie = "mcp_desktop_sign_in"
	cookiePath   = "/portal/auth/"

	// ours begins the state that comes back from the provider for the app. The
	// portal's own never holds a dot.
	ours = "desktop."

	paramState     = "state"
	paramChallenge = "code_challenge"
	paramDevice    = "device"
	paramAccount   = "account"
	anotherAccount = "other"

	// The codes the page explains (ui/src/lib/signInWords.ts).
	faultDenied  = "access_denied"
	faultInvalid = "invalid_request"
	faultFailed  = "auth_failed"
)

var (
	stateShape = regexp.MustCompile(`^[\w.~-]{16,512}$`)
	// A challenge is a SHA-256 in base64url.
	challengeShape = regexp.MustCompile(`^[\w-]{43}$`)
)

// noScope is the error of a callback for a client that may not have
// ScopeOffline. noOffline are the errors a code is refused with when the person
// may not: Keycloak says not_allowed for one without the role.
const noScope = "invalid_scope"

var noOffline = []string{"not_allowed", noScope, "access_denied", "unauthorized_client"}

// pending is a sign-in in the browser's cookie.
type pending struct {
	State     string `json:"s,omitempty"` // the app's
	Challenge string `json:"c,omitempty"`
	Device    string `json:"d"`
	Until     int64  `json:"u"`
	// While the browser is at the provider.
	Provider string `json:"p,omitempty"`
	Verifier string `json:"v,omitempty"`
	Offline  bool   `json:"o,omitempty"`
	Another  bool   `json:"a,omitempty"`
	// Handle is the sign-in that waits for the person's answer.
	Handle string `json:"h,omitempty"`
	// Fault is why there is none.
	Fault string `json:"f,omitempty"`
}

// address begins the same sign-in again, or is empty for one the app cannot be
// waiting for.
func (p pending) address() string {
	if p.State == "" || p.Challenge == "" {
		return ""
	}
	return "/portal/auth/desktop?" + url.Values{paramState: {p.State}, paramChallenge: {p.Challenge}, paramDevice: {p.Device}}.Encode()
}

// Start begins a sign-in: the app opened this address in the browser. It
// always goes to the provider, also when the browser is signed in to the
// portal, since the app gets a sign-in of its own.
func (s *Service) Start(w http.ResponseWriter, r *http.Request) {
	private(w)
	if !s.cfg.Enabled {
		http.Redirect(w, r, SetupPage, http.StatusFound)
		return
	}
	q := r.URL.Query()
	p := pending{State: q.Get(paramState), Challenge: q.Get(paramChallenge), Device: deviceName(q.Get(paramDevice)), Another: q.Get(paramAccount) == anotherAccount}
	if !stateShape.MatchString(p.State) || !challengeShape.MatchString(p.Challenge) {
		s.failed(w, r, pending{Device: p.Device, Until: s.now().Add(signInTime).Unix()}, faultInvalid)
		return
	}
	p.Until = s.until(r, p.State)
	p.Offline = s.offline(r.Context())
	s.toProvider(w, r, p)
}

// until is when a sign-in ends. Trying again for the same sign-in of the app
// does not give it more time than the app waits.
func (s *Service) until(r *http.Request, state string) int64 {
	if before, ok := s.pending(r); ok && before.State == state {
		return before.Until
	}
	return s.now().Add(signInTime).Unix()
}

func (s *Service) toProvider(w http.ResponseWriter, r *http.Request, p pending) {
	p.Provider, p.Verifier = ours+random(secretBytes), random(secretBytes)
	s.setPending(w, p)
	http.Redirect(w, r, s.cfg.Flow.AuthorizationURL(browsersession.Authorization{
		State: p.Provider, Verifier: p.Verifier, Offline: p.Offline, ChooseAccount: p.Another,
	}), http.StatusFound)
}

// Callback answers the provider's callback for a sign-in of the app, as limited
// has it, and leaves every other one to next.
func (s *Service) Callback(next http.HandlerFunc, limited func(http.HandlerFunc) http.HandlerFunc) http.HandlerFunc {
	back := limited(s.back)
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Query().Get(paramState), ours) {
			back(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Service) back(w http.ResponseWriter, r *http.Request) {
	private(w)
	q := r.URL.Query()
	p, ok := s.pending(r)
	if !ok || p.Provider == "" || !same(p.Provider, q.Get(paramState)) || !s.cfg.Enabled {
		// Not a sign-in this browser is in the middle of. The page says what
		// the browser is in the middle of, if anything.
		countSignIn(r.Context(), opsobs.AuthReasonMalformed)
		http.Redirect(w, r, SignInPage, http.StatusFound)
		return
	}
	grant, scope, err := s.redeem(r.Context(), q, p.Verifier)
	p.Provider, p.Verifier = "", ""
	switch {
	case err == nil:
		s.ask(w, r, p, grant)
	case p.Offline && scope != "":
		s.shortened(r.Context(), "the identity provider refused the offline_access scope with "+scope)
		p.Offline, p.Another = false, false // whom they chose is who is signed in there
		s.toProvider(w, r, p)
	default:
		slog.WarnContext(r.Context(), "desktop app: a sign-in was not completed", "error", logsan.SanitizeForLog(err.Error()))
		countSignIn(r.Context(), opsobs.AuthReasonCodeRejected)
		s.failed(w, r, p, faultOf(q))
	}
}

// redeem is what the callback brought. scope is the error when it may be about
// ScopeOffline, so that the sign-in is worth another try without it.
func (s *Service) redeem(ctx context.Context, q url.Values, verifier string) (grant *browsersession.Grant, scope string, err error) {
	if said := q.Get("error"); said != "" {
		if said == noScope {
			scope = said
		}
		return nil, scope, fmt.Errorf("the identity provider sent an error: %s", said)
	}
	grant, err = s.cfg.Flow.Redeem(ctx, q.Get("code"), verifier)
	if code := browsersession.ProviderCode(err); slices.Contains(noOffline, code) {
		scope = code
	}
	return grant, scope, err
}

// faultOf is what the page says about a sign-in that failed: what the provider
// sent back, or what came of the code.
func faultOf(q url.Values) string {
	if q.Get("error") != "" {
		return faultDenied
	}
	return faultFailed
}

// ask keeps the person who signed in, and sends the browser to the page that
// asks them.
func (s *Service) ask(w http.ResponseWriter, r *http.Request, p pending, grant *browsersession.Grant) {
	countSignIn(r.Context(), opsobs.AuthReasonNone)
	p.Handle = random(secretBytes)
	in := signIn{
		ID: hashed(p.Handle), Person: personOf(grant.Claims), Device: p.Device, State: p.State, Challenge: p.Challenge,
		Expires: time.Unix(p.Until, 0),
	}
	var err error
	if p.Offline { // a refresh token nobody asked for ends with the browser's session at the provider
		if grant.RefreshToken == "" {
			s.shortened(r.Context(), "the identity provider gave no refresh token")
		}
		in.Refresh, err = s.sealed(bindSignIn(in.ID), grant.RefreshToken)
	}
	if err == nil {
		err = s.store.addSignIn(r.Context(), in, s.now())
	}
	if err != nil {
		reqlog.Failed(r, "desktop app: a sign-in could not be kept", err)
		p.Handle = ""
		s.failed(w, r, p, faultFailed)
		return
	}
	s.setPending(w, p)
	http.Redirect(w, r, SignInPage, http.StatusFound)
}

func (s *Service) failed(w http.ResponseWriter, r *http.Request, p pending, fault string) {
	p.Fault = fault
	s.setPending(w, p)
	http.Redirect(w, r, SignInPage, http.StatusFound)
}

func countSignIn(ctx context.Context, reason string) {
	result := opsobs.AuthResultFailure
	if reason == opsobs.AuthReasonNone {
		result = opsobs.AuthResultSuccess
	}
	opsobs.Metrics().RecordAuthAttempt(ctx, opsobs.AuthMethodBrowser, result, reason)
}

// Question is what the page about a sign-in shows.
type Question struct {
	// State is ask, failed or over.
	State string `json:"state"`
	// Token belongs to this one sign-in, and is sent back with the answer.
	Token string `json:"token,omitempty"`
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	// Device is the computer's own name for itself.
	Device string `json:"device,omitempty"`
	// Other is where to sign in with another account instead.
	Other string `json:"other,omitempty"`
	// Error says why nobody is signed in: access_denied, auth_failed or
	// invalid_request.
	Error string `json:"error,omitempty"`
	// Again is where to try again.
	Again string `json:"again,omitempty"`
}

// The states of a Question.
const (
	stateAsk    = "ask"
	stateFailed = "failed"
	stateOver   = "over"
)

// Request answers what this browser's sign-in of the app is waiting for.
func (s *Service) Request(w http.ResponseWriter, r *http.Request) {
	private(w)
	p, ok := s.pending(r)
	switch {
	case !ok || !s.cfg.Enabled:
		httpjson.WriteJSON(w, http.StatusOK, Question{State: stateOver})
		return
	case p.Fault != "":
		httpjson.WriteJSON(w, http.StatusOK, Question{State: stateFailed, Error: p.Fault, Again: p.address()})
		return
	}
	in, err := s.store.waiting(r.Context(), hashed(p.Handle), s.now())
	switch {
	case errors.Is(err, errNone):
		httpjson.WriteJSON(w, http.StatusOK, Question{State: stateOver})
	case err != nil:
		s.unavailable(w, r, err)
	default:
		httpjson.WriteJSON(w, http.StatusOK, Question{
			State: stateAsk, Token: s.token(p.Handle), Name: in.Person.name(), Email: in.Person.Email, Device: in.Device,
			Other: p.address() + "&" + paramAccount + "=" + anotherAccount,
		})
	}
}

// token proves that an answer was given on the page that asked: another origin
// cannot read it, and it is good for one sign-in.
func (s *Service) token(handle string) string {
	return base64.RawURLEncoding.EncodeToString(s.mac("confirm:" + handle))
}

type answer struct {
	Token string `json:"token"`
}

// Opened is what leads back to the app.
type Opened struct {
	// Open is the plexara:// address the app is waiting for.
	Open string `json:"open"`
	// Seconds is how long it works.
	Seconds int `json:"seconds"`
}

// Confirm says yes: the app may be signed in as this person.
func (s *Service) Confirm(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.answered(w, r)
	if !ok {
		return
	}
	code := random(secretBytes)
	in, err := s.store.confirm(r.Context(), hashed(handle), hashed(code), s.now(), s.now().Add(codeTime))
	switch {
	case errors.Is(err, errNone):
		over(w)
	case err != nil:
		s.unavailable(w, r, err)
	default:
		s.clearPending(w)
		open := url.Values{"v": {"1"}, "url": {s.origin()}, paramState: {in.State}, "code": {code}}
		httpjson.WriteJSON(w, http.StatusOK, Opened{Open: "plexara://auth?" + open.Encode(), Seconds: int(codeTime.Seconds())})
	}
}

// Cancel says no.
func (s *Service) Cancel(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.answered(w, r)
	if !ok {
		return
	}
	if err := s.store.cancel(r.Context(), hashed(handle)); err != nil {
		s.unavailable(w, r, err)
		return
	}
	s.clearPending(w)
	w.WriteHeader(http.StatusNoContent)
}

// answered is the sign-in a page answers for, when the answer comes from the
// page that asked.
func (s *Service) answered(w http.ResponseWriter, r *http.Request) (handle string, ok bool) {
	var a answer
	if !s.fromHere(w, r) || !read(w, r, &a) {
		return "", false
	}
	p, found := s.pending(r)
	if !found || !s.cfg.Enabled || p.Handle == "" || !same(a.Token, s.token(p.Handle)) {
		over(w)
		return "", false
	}
	return p.Handle, true
}

func over(w http.ResponseWriter) {
	httpjson.WriteError(w, http.StatusGone, "This sign-in is no longer valid.")
}

// ---- the cookie of a sign-in ----

func (s *Service) mac(of string) []byte {
	mac := hmac.New(sha256.New, s.signed)
	_, _ = mac.Write([]byte(of))
	return mac.Sum(nil)
}

func (s *Service) setPending(w http.ResponseWriter, p pending) {
	raw, _ := wirejson.Marshal(p) // strings and numbers only
	body := base64.RawURLEncoding.EncodeToString(raw)
	s.cookie(w, body+"."+base64.RawURLEncoding.EncodeToString(s.mac("cookie:"+body)), int(time.Unix(p.Until, 0).Sub(s.now()).Seconds()))
}

func (s *Service) clearPending(w http.ResponseWriter) { s.cookie(w, "", -1) }

func (s *Service) cookie(w http.ResponseWriter, value string, age int) {
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows auth.browser_session.secure, on by default
		Name: signInCookie, Value: value, Path: cookiePath, MaxAge: age,
		HttpOnly: true, Secure: s.cfg.SecureCookie, SameSite: http.SameSiteLaxMode,
	})
}

// pending is the sign-in this browser is in the middle of.
func (s *Service) pending(r *http.Request) (pending, bool) {
	c, err := r.Cookie(signInCookie)
	if err != nil {
		return pending{}, false
	}
	body, sign, _ := strings.Cut(c.Value, ".")
	mac, err := base64.RawURLEncoding.DecodeString(sign)
	if err != nil || !hmac.Equal(mac, s.mac("cookie:"+body)) {
		return pending{}, false
	}
	var p pending
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || json.Unmarshal(raw, &p) != nil || s.now().Unix() >= p.Until {
		return pending{}, false
	}
	return p, true
}
