package desktop

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
)

// The part of a sign-in that happens in the app: the code for a session, and
// the renewals of it.

const (
	// besideTime is how long a renewal is answered again without asking the
	// provider: two renewals at the same moment, or an answer lost on the way.
	besideTime = time.Minute
	// mostBeside is how many credentials one renewal may give.
	mostBeside = 8
	// providerTime is how long the provider may take. claimTime is how long
	// another renewal leaves the provider to this one, and waitTime how long it
	// waits for that. The app waits 15 seconds.
	providerTime = 8 * time.Second
	claimTime    = 20 * time.Second
	waitTime     = 12 * time.Second
	waitStep     = 100 * time.Millisecond
	// credentialDot stands between the two parts of a credential: what finds
	// the session, and its secret.
	credentialDot = "."
)

var (
	// errRefused ends a session, or says that there is none.
	errRefused = errors.New("desktop: refused")
	// errTaken is a renewal that another one was faster than.
	errTaken = errors.New("desktop: another renewal is under way")
)

// Credentials is what the app keeps of a session.
type Credentials struct {
	// Credential renews the session, once.
	Credential string `json:"credential"`
}

// Exchange gives the app a session for the one-time code it was opened with.
func (s *Service) Exchange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}
	if !s.fromApp(w, r) || !read(w, r, &body) {
		return
	}
	if !s.cfg.Enabled {
		refused(w)
		return
	}
	x, credential, err := s.begin(r.Context(), body.Code, body.Verifier, systemOf(r.UserAgent()))
	if err == nil {
		slog.InfoContext(r.Context(), "desktop app: a computer was signed in", "device_id", x.ID, "device", logsan.SanitizeForLog(x.Device), "asks_provider", x.Refresh != "")
	}
	s.answer(w, r, x, credential, err)
}

// Renew gives the app a new cookie and a new credential.
func (s *Service) Renew(w http.ResponseWriter, r *http.Request) {
	credential, ok := s.credential(w, r)
	if !ok {
		return
	}
	if !s.cfg.Enabled {
		refused(w)
		return
	}
	x, next, err := s.renewed(r.Context(), credential)
	s.answer(w, r, x, next, err)
}

// End signs the app out with its credential, for an app whose cookie has
// ended.
func (s *Service) End(w http.ResponseWriter, r *http.Request) {
	credential, ok := s.credential(w, r)
	if !ok {
		return
	}
	family, _, _ := strings.Cut(credential, credentialDot)
	x, err := s.store.byFamily(r.Context(), hashed(family))
	switch {
	case errors.Is(err, errNone):
		refused(w)
		return
	case err == nil:
		err = s.signOut(r.Context(), x.ID, "the person signed out")
	}
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	s.cfg.Flow.ClearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) credential(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body Credentials
	ok := s.fromApp(w, r) && read(w, r, &body)
	return body.Credential, ok
}

// Logout signs the app out when the session in the cookie is the app's, and
// leaves the browser's to next. It tells the provider nothing: the person's
// session there belongs to their browser too.
func (s *Service) Logout(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := s.cfg.Auth.Session(r)
		if claims == nil || claims.Device == "" {
			next(w, r)
			return
		}
		private(w)
		s.cfg.Flow.ClearSession(w)
		if err := s.signOut(r.Context(), claims.Device, "the person signed out"); err != nil {
			s.unavailable(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func refused(w http.ResponseWriter) {
	httpjson.WriteError(w, http.StatusUnauthorized, "Sign in again.")
}

// answer writes the cookie and the credential of a session, or why there is
// none.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, x session, credential string, err error) {
	if errors.Is(err, errRefused) {
		refused(w)
		return
	}
	if err == nil {
		claims := browsersession.SessionClaims{UserID: x.Person.Subject, Email: x.Person.Email, Roles: x.Person.Roles, EmailVerified: x.Person.EmailVerified, Device: x.ID, DeviceName: x.Device}
		err = s.cfg.Flow.SetSession(w, claims, min(cookieTime, earliest(s.ends(x), s.unasked(x)).Sub(s.now())))
	}
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Credentials{Credential: credential})
}

// begin makes a session of a sign-in the person said yes to. Any use of the
// code uses it up.
func (s *Service) begin(ctx context.Context, code, verifier, system string) (session, string, error) {
	in, err := s.store.take(ctx, hashed(code))
	if errors.Is(err, errNone) {
		return session{}, "", errRefused
	}
	if err != nil {
		return session{}, "", err
	}
	now := s.now()
	if !now.Before(in.Expires) || !same(hashed(verifier), in.Challenge) {
		slog.WarnContext(ctx, "desktop app: a code was refused", "device", logsan.SanitizeForLog(in.Device), "late", !now.Before(in.Expires))
		return session{}, "", errRefused
	}
	family, secret := random(nameBytes), random(secretBytes)
	x := session{
		ID: random(nameBytes), Family: hashed(family), Secrets: []string{hashed(secret)}, Renewed: now,
		Email: s.address(ctx, in.Person), Person: in.Person, Answered: now,
		Device: in.Device, System: system, SignedIn: now, LastUsed: now,
	}
	if x.Refresh, err = s.sealed(bindSession(x.ID), s.opened(ctx, bindSignIn(in.ID), in.Refresh)); err != nil {
		return session{}, "", err
	}
	if err := s.store.addSession(ctx, x); err != nil {
		return session{}, "", err
	}
	s.cfg.Flow.SignedIn(ctx, in.Person.claims())
	return x, family + credentialDot + secret, nil
}

// ends is when a session is over if nothing happens: too long without use, too
// old, or too long without an answer of the provider when nothing can ask it.
func (s *Service) ends(x session) time.Time {
	end := earliest(x.SignedIn.Add(s.cfg.Max), x.LastUsed.Add(s.cfg.Idle))
	if x.Refresh == "" {
		end = earliest(end, s.unasked(x))
	}
	return end
}

// unasked is how long a session goes on without the provider: as long as a
// browser's does.
func (s *Service) unasked(x session) time.Time { return x.Answered.Add(s.cfg.Flow.SessionTTL()) }

// renewed renews the session a credential belongs to.
func (s *Service) renewed(ctx context.Context, credential string) (session, string, error) {
	family, secret, _ := strings.Cut(credential, credentialDot)
	wait, stop := context.WithTimeout(ctx, waitTime)
	defer stop()
	for {
		x, err := s.store.byFamily(ctx, hashed(family))
		if errors.Is(err, errNone) {
			return session{}, "", errRefused
		}
		if err != nil {
			return session{}, "", err
		}
		x, fresh, err := s.attempt(ctx, x, hashed(secret))
		switch {
		case err == nil:
			return x, family + credentialDot + fresh, nil
		case !errors.Is(err, errTaken):
			return session{}, "", err
		}
		if !bgloop.Sleep(wait, waitStep) {
			return session{}, "", errTaken
		}
	}
}

// attempt renews x with the credential whose hash is used, and answers the
// secret of the next one.
//
// A good credential renews the session and makes every other one worthless. So
// does the one before, whose answer may have been lost, for as long as none of
// its successors was used; within besideTime it is given one beside them, which
// is what two renewals at the same moment need. Any other credential was used
// by somebody else, and ends the session.
func (s *Service) attempt(ctx context.Context, x session, used string) (session, string, error) {
	now := s.now()
	if !now.Before(s.ends(x)) {
		return session{}, "", s.finish(ctx, x, "it reached its limit")
	}
	isCurrent := slices.Contains(x.Secrets, used)
	switch {
	case !isCurrent && used != x.Previous:
		return session{}, "", s.finish(ctx, x, "an old renewal credential was used")
	case !isCurrent && now.Before(x.Renewed.Add(besideTime)):
		fresh := random(secretBytes)
		ok, err := s.store.beside(ctx, x, hashed(fresh), mostBeside)
		return x, fresh, taken(ok, err)
	}
	return s.replace(ctx, x, used)
}

// replace asks the provider about the person and gives the session its next
// credential. One renewal does this at a time, on every replica: with rotation
// on at the provider, a refresh token that is used twice ends the sign-in.
func (s *Service) replace(ctx context.Context, x session, used string) (session, string, error) {
	// What the provider answers has to be kept, also when the app has gone.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), claimTime)
	defer stop()
	renewal, fresh := random(nameBytes), random(secretBytes)
	now := s.now()
	if ok, err := s.store.claim(ctx, x, renewal, now, now.Add(claimTime)); !ok || err != nil {
		return session{}, "", taken(ok, err)
	}
	if why := s.askProvider(ctx, &x); why != "" {
		return session{}, "", s.finish(ctx, x, why)
	}
	x.LastUsed = s.now()
	ok, err := s.store.renew(ctx, x, used, hashed(fresh), renewal)
	return x, fresh, taken(ok, err)
}

func taken(ok bool, err error) error {
	if err == nil && !ok {
		return errTaken
	}
	return err
}

// askProvider reads the person again, and answers why the session is over. A
// provider that cannot be reached is no reason until the time a browser session
// goes without asking it has passed.
func (s *Service) askProvider(ctx context.Context, x *session) (why string) {
	token := s.opened(ctx, bindSession(x.ID), x.Refresh)
	if token == "" {
		x.Refresh = ""
		return ""
	}
	why, err := s.askAgain(ctx, x, token)
	if err == nil {
		return why
	}
	slog.WarnContext(ctx, "desktop app: the identity provider could not be asked about a sign-in", "device_id", x.ID, "error", logsan.SanitizeForLog(err.Error()))
	if !s.now().Before(s.unasked(*x)) {
		return "the identity provider has not answered for as long as a browser session lasts"
	}
	return ""
}

// askAgain exchanges the provider's refresh token, and takes on what the
// provider says about the person now.
func (s *Service) askAgain(ctx context.Context, x *session, token string) (why string, err error) {
	ctx, stop := context.WithTimeout(ctx, providerTime)
	defer stop()
	grant, err := s.cfg.Flow.Renew(ctx, token)
	switch {
	case browsersession.Refused(err):
		return "the identity provider refused it with " + browsersession.ProviderCode(err), nil
	case err != nil:
		return "", err
	case grant.Claims != nil && grant.Claims.UserID != x.Person.Subject:
		return "the identity provider answered for somebody else", nil
	}
	x.Answered = s.now()
	if grant.Claims != nil {
		x.Person = personOf(grant.Claims)
		s.cfg.Flow.Seen(grant.Claims)
	}
	x.Email = s.address(ctx, x.Person)
	if grant.RefreshToken != "" {
		x.Refresh, err = s.sealed(bindSession(x.ID), grant.RefreshToken)
	}
	return "", err
}

// finish ends a session that may not go on.
func (s *Service) finish(ctx context.Context, x session, why string) error {
	if err := s.signOut(ctx, x.ID, why); err != nil {
		return err
	}
	return errRefused
}

// ---- the provider's refresh token ----

func bindSignIn(id string) string  { return "desktop_sign_ins.refresh_token:" + id }
func bindSession(id string) string { return "desktop_sessions.refresh_token:" + id }

// sealed encrypts a refresh token for one row. Without a key there is none.
func (s *Service) sealed(binding, token string) (string, error) {
	if token == "" || !s.cfg.Seal.Enabled() {
		return "", nil
	}
	return s.cfg.Seal.SealBound(binding, token)
}

// opened decrypts a row's refresh token. One that the key does not open any
// more counts as none.
func (s *Service) opened(ctx context.Context, binding, sealed string) string {
	if sealed == "" {
		return ""
	}
	token, err := s.cfg.Seal.OpenBound(binding, sealed)
	if err != nil {
		slog.WarnContext(ctx, "desktop app: a refresh token could not be decrypted, so its sign-in lasts no longer than a browser session", "error", logsan.SanitizeForLog(err.Error()))
		return ""
	}
	return token
}
