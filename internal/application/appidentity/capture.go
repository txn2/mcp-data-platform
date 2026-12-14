package appidentity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// PathCapture is where a person confirms, on the application's own address,
// which account there a capture of its pages is drawn as (#3006).
const PathCapture = pathPrefix + "capture"

// fieldAccount is the form field naming the two accounts the page showed.
const fieldAccount = "account"

// ErrNotConfirmed is a platform user who confirmed no account of an
// application environment.
var ErrNotConfirmed = errors.New("no application account is confirmed")

// CaptureAccount is the account of an application environment one platform
// user confirmed is theirs.
type CaptureAccount struct {
	UserID, ApplicationID, Environment string
	Issuer, Subject                    string
	Email, Name                        string
	ConfirmedAt                        time.Time
	// SignedIn is true while the account has a live session of the
	// environment.
	SignedIn bool
}

type captureKey struct{}

// captured is the person a page being captured is drawn as, on one
// application environment.
type captured struct {
	appID, env string
	person     *Person
}

// WithCapture has a page drawn under ctx read person as who is signed in on
// the application environment. The person is held in the process: no cookie,
// session id or token is made or handed on.
func WithCapture(ctx context.Context, appID, env string, person *Person) context.Context {
	return context.WithValue(ctx, captureKey{}, captured{appID: appID, env: env, person: person})
}

// Captured is the person a page drawn under ctx is drawn as on the
// application environment, nil for none.
func Captured(ctx context.Context, appID, env string) *Person {
	c, ok := ctx.Value(captureKey{}).(captured)
	if !ok || c.appID != appID || c.env != env {
		return nil
	}
	return c.person
}

// CapturePerson is who userID's captures of an application environment are
// drawn as: the account they confirmed, while it has a live session there.
// ErrNotConfirmed for a user who confirmed none, ErrNoSession for an account
// not signed in now. Reading it is not a visit: the session is not extended.
func (s *Service) CapturePerson(ctx context.Context, userID, appID, env string) (*Person, error) {
	a, err := s.Store.captureAccount(ctx, userID, appID, env)
	if err != nil {
		return nil, err
	}
	se, err := s.Store.sessionOf(ctx, a, s.now())
	if err != nil {
		return nil, err
	}
	return se.person(), nil
}

// CaptureAccount is the account userID confirmed, ErrNotConfirmed for none.
func (s *Service) CaptureAccount(ctx context.Context, userID, appID, env string) (*CaptureAccount, error) {
	a, err := s.Store.captureAccount(ctx, userID, appID, env)
	if err != nil {
		return nil, err
	}
	_, err = s.Store.sessionOf(ctx, a, s.now())
	if err != nil && !errors.Is(err, ErrNoSession) {
		return nil, err
	}
	a.SignedIn = err == nil
	return a, nil
}

// RemoveCaptureAccount forgets the account userID confirmed, and reports
// whether there was one.
func (s *Service) RemoveCaptureAccount(ctx context.Context, userID, appID, env string) (bool, error) {
	return s.Store.removeCaptureAccount(ctx, userID, appID, env)
}

// PlatformUser is who the browser is signed in to the platform as. Forget
// ends that sign-in on this address, called once the account is confirmed and
// before the answer is written.
type PlatformUser struct {
	ID, Email string
	Forget    func()
}

// ServeCapture answers PathCapture: the page naming the two accounts this
// browser is signed in to, and the POST that confirms they are one person's.
// user is proven by the caller on this request, and the application account is
// read from this request's own session, so neither is taken from what the
// request says.
func (s *Service) ServeCapture(w http.ResponseWriter, r *http.Request, t Target, user PlatformUser, person *Person) {
	if !navigated(r) {
		// A script on this address must not read who the platform user is.
		http.Error(w, "open this page in a browser window", http.StatusForbidden)
		return
	}
	account := digest(user.ID + "\n" + t.ApplicationID + "\n" + t.Environment + "\n" + person.Issuer + "\n" + person.Subject)
	v := captureView{Host: t.Host, Application: t.Application, Person: nameOf(person), Issuer: hostOf(person.Issuer), User: user.Email, Account: account}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if a, err := s.Store.captureAccount(r.Context(), user.ID, t.ApplicationID, t.Environment); err == nil {
			v.Confirmed = a.Issuer == person.Issuer && a.Subject == person.Subject
		}
		capturePage(w, http.StatusOK, v)
	case http.MethodPost:
		s.confirmCapture(w, r, v, user.Forget, &CaptureAccount{
			UserID: user.ID, ApplicationID: t.ApplicationID, Environment: t.Environment,
			Issuer: person.Issuer, Subject: person.Subject, Email: person.Email, Name: person.Name, ConfirmedAt: s.now(),
		})
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "an account is confirmed with POST", http.StatusMethodNotAllowed)
	}
}

// confirmCapture stores account, the one the page v shows, once its form
// confirms it, and ends the platform sign-in on this address with forget.
func (s *Service) confirmCapture(w http.ResponseWriter, r *http.Request, v captureView, forget func(), account *CaptureAccount) {
	if !SameOrigin(r) {
		http.Error(w, "an account is confirmed from its own page", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxTokenBytes)
	if r.PostFormValue(fieldAccount) != v.Account {
		// Either sign-in changed since the page was shown: show who it is now.
		capturePage(w, http.StatusConflict, v)
		return
	}
	if err := s.Store.confirmCaptureAccount(r.Context(), account); err != nil {
		slog.WarnContext(r.Context(), "application sign-in: confirming a capture account failed", "error", logsan.SanitizeForLog(err.Error()))
		http.Error(w, "the account could not be confirmed; try again in a moment", http.StatusServiceUnavailable)
		return
	}
	if forget != nil {
		forget()
	}
	v.Confirmed = true
	capturePage(w, http.StatusOK, v)
}

// navigated reports whether a browser window asked, never a script's fetch
// where the browser says which it is.
func navigated(r *http.Request) bool {
	mode := r.Header.Get("Sec-Fetch-Mode")
	return mode == "" || mode == "navigate"
}

// nameOf is how a page names an application's person.
func nameOf(p *Person) string {
	switch {
	case p.Email != "":
		return p.Email
	case p.Name != "":
		return p.Name
	}
	return p.Subject
}

func hostOf(issuer string) string {
	if u, err := url.Parse(issuer); err == nil && u.Host != "" {
		return u.Host
	}
	return issuer
}

// captureView is what the confirm page shows.
type captureView struct {
	Host, Application, Person, Issuer, User, Account string
	Confirmed                                        bool
}

var captureTemplate = template.Must(template.New("capture").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Page captures of {{.Application}}</title>
<style>body{margin:0;font-family:system-ui,sans-serif;background:#f1f5f9;color:#0f172a}
main{max-width:32rem;margin:12vh auto;background:#fff;border:1px solid #e2e8f0;border-radius:10px;padding:1.5rem}
h1{font-size:1.25rem;margin:0 0 .75rem}p{line-height:1.5}.host,.note{font-size:.8rem;color:#475569}
dt{font-size:.8rem;color:#475569}dd{margin:0 0 .75rem;overflow-wrap:anywhere}
button{font:inherit;font-weight:500;padding:.5rem 1rem;border:0;border-radius:6px;background:#1d4ed8;color:#fff;cursor:pointer}</style>
</head><body><main><p class="host">{{.Host}}</p>
{{if .Confirmed}}<h1>Your account is confirmed</h1><p>Page captures you ask for here are drawn as this account while it is signed in. You can close this page.</p>
{{else}}<h1>Use this account for page captures?</h1><p>Page captures you ask for here, or an agent asks for as you, will show what this account sees.</p>{{end}}
<dl><dt>Account in {{.Application}}</dt><dd>{{.Person}} ({{.Issuer}})</dd><dt>Platform account</dt><dd>{{.User}}</dd></dl>
{{if .Confirmed}}<p class="note">Stop using it in the portal, where you capture a page of the site.</p>
{{else}}<form method="post" action="` + PathCapture + `"><input type="hidden" name="` + fieldAccount + `" value="{{.Account}}"><button>Confirm</button></form>{{end}}
</main></body></html>`))

// capturePolicy lets the page draw itself and post its own form.
const capturePolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func capturePage(w http.ResponseWriter, status int, v captureView) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", capturePolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	// A window the site's own page opened cannot read or press this one.
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	w.WriteHeader(status)
	_ = captureTemplate.Execute(w, v)
}

// person is who the session names.
func (s *Session) person() *Person {
	return &Person{Issuer: s.Issuer, Subject: s.Subject, Email: s.Email, EmailVerified: s.EmailVerified, Name: s.Name, Claims: s.Claims}
}

// confirmCaptureAccount stores the account a user confirmed, in place of the
// one they confirmed before.
func (s *PostgresStore) confirmCaptureAccount(ctx context.Context, a *CaptureAccount) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO application_capture_accounts
		(user_id, application_id, environment, issuer, subject, email, name, confirmed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id, application_id, environment) DO UPDATE SET issuer = EXCLUDED.issuer, subject = EXCLUDED.subject,
			email = EXCLUDED.email, name = EXCLUDED.name, confirmed_at = EXCLUDED.confirmed_at`,
		a.UserID, a.ApplicationID, a.Environment, a.Issuer, a.Subject, a.Email, a.Name, a.ConfirmedAt)
	if err != nil {
		return fmt.Errorf("storing the confirmed account: %w", err)
	}
	return nil
}

// captureAccount is the account a user confirmed, ErrNotConfirmed for none.
func (s *PostgresStore) captureAccount(ctx context.Context, userID, appID, env string) (*CaptureAccount, error) {
	a := CaptureAccount{UserID: userID, ApplicationID: appID, Environment: env}
	err := s.db.QueryRowContext(ctx, `SELECT issuer, subject, email, name, confirmed_at FROM application_capture_accounts
		WHERE user_id = $1 AND application_id = $2 AND environment = $3`, userID, appID, env).
		Scan(&a.Issuer, &a.Subject, &a.Email, &a.Name, &a.ConfirmedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotConfirmed
	}
	if err != nil {
		return nil, fmt.Errorf("reading the confirmed account: %w", err)
	}
	return &a, nil
}

func (s *PostgresStore) removeCaptureAccount(ctx context.Context, userID, appID, env string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM application_capture_accounts
		WHERE user_id = $1 AND application_id = $2 AND environment = $3`, userID, appID, env)
	if err != nil {
		return false, fmt.Errorf("removing the confirmed account: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// sessionOf is an account's live session of an environment, the one used
// last, ErrNoSession for none.
func (s *PostgresStore) sessionOf(ctx context.Context, a *CaptureAccount, now time.Time) (*Session, error) {
	se, err := scanSession(s.db.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM application_sessions
		WHERE application_id = $1 AND environment = $2 AND issuer = $3 AND subject = $4 AND ended_at IS NULL AND expires_at > $5
		  AND last_seen_at + make_interval(secs => idle_seconds) > $5
		ORDER BY last_seen_at DESC LIMIT 1`, a.ApplicationID, a.Environment, a.Issuer, a.Subject, now))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("reading the account's session: %w", err)
	}
	return se, nil
}
