package secretstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// An application's secrets (#3116): a value or an authenticator seed its
// script stored with platform.secret_put, as a row of gateway_secrets marked
// with the application and, for one stored for one person, that person. Its
// key is never a name an administrator's secret can have, so no admin route
// reads it; only a run of the application fills it into a request, and only
// through a connection the application declares.

// AppRun is the application run a placeholder is filled for.
type AppRun struct {
	// ID and Name are the application's.
	ID, Name string
	// Person is whom the run acts for: the person an endpoint request came
	// from, "" for a run on nobody's behalf.
	Person string
	// Connections are the connections the application declares its secrets
	// may be sent through.
	Connections []string
}

// AppRuns tells the application run a call is made in, if any.
type AppRuns interface {
	RunOf(ctx context.Context) (AppRun, bool)
}

// WithAppRuns installs what tells a placeholder's call which application run
// it is in, and returns the store. Without it an application's secret is
// refused to every call.
func (s *Store) WithAppRuns(r AppRuns) *Store {
	s.apps = r
	return s
}

// AppSecret is an application's secret as its owner sees it: never its
// value.
type AppSecret struct {
	// Name is what a placeholder writes: app/<application>/<secret>.
	Name string `json:"name" example:"app/support/ticket-key"`
	// Secret is the name the application's script gave it.
	Secret string `json:"secret" example:"ticket-key"`
	// Person is whom it was stored for, "" for the application's own.
	Person string `json:"person" example:"lee@example.com"`
	Kind   string `json:"kind" enums:"value,totp"`
	// SetBy and SetAt are who stored the value now held, and when.
	SetBy string    `json:"set_by" example:"lee@example.com"`
	SetAt time.Time `json:"set_at"`
}

// AppWrite is one application secret stored.
type AppWrite struct {
	// Application and AppName are the application's id and name.
	Application, AppName string
	// Secret is the script's name for it; Person whom it is for, "" for
	// the application's own.
	Secret, Person string
	Kind, Value    string
	// Connections are the application's declared connections, recorded on
	// the row; the fill checks the declaration as it stands.
	Connections []string
	Actor       string
}

// appKey is the row an application secret is held in.
func appKey(appID, secret, person string) string {
	k := secretref.AppPrefix + appID + "/" + secret
	if person == "" {
		return k
	}
	return k + "#" + person
}

// AppName is the name a placeholder writes for an application's secret.
func AppName(app, secret string) string { return secretref.AppPrefix + app + "/" + secret }

// appColumns are what an application secret is listed by.
const appColumns = `app_secret, person, kind, updated_by, updated_at`

// PutApp stores an application's secret, replacing a value stored under the
// same name for the same person. A name the application keeps as its own is
// refused for a person, and one kept for people is refused as its own, so a
// fill never has two to choose between.
func (s *Store) PutApp(ctx context.Context, w AppWrite) (AppSecret, error) {
	value := w.Value
	if err := Validate(Write{Name: w.Secret, Kind: w.Kind, Value: &value, AllowConnections: w.Connections}, true); err != nil {
		return AppSecret{}, err
	}
	if w.Kind == "" {
		w.Kind = KindValue
	}
	if err := s.refuseOtherScope(ctx, w); err != nil {
		return AppSecret{}, err
	}
	stored, params, err := s.storedForm(Write{Kind: w.Kind, Value: &value})
	if err != nil {
		return AppSecret{}, err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO gateway_secrets (name, value, allow_connections, created_by, updated_by, kind, totp_algorithm, totp_digits, totp_period,
		 application, app_secret, person)
		 VALUES ($1, $2, $3, $4, $4, $5, $6, $7, $8, $9, $10, $11)
		 ON CONFLICT (name) DO UPDATE SET value = EXCLUDED.value, allow_connections = EXCLUDED.allow_connections,
		 updated_by = EXCLUDED.updated_by, updated_at = NOW(), kind = EXCLUDED.kind, totp_algorithm = EXCLUDED.totp_algorithm,
		 totp_digits = EXCLUDED.totp_digits, totp_period = EXCLUDED.totp_period, totp_last_period = 0`,
		appKey(w.Application, w.Secret, w.Person), stored.String, pq.Array(w.Connections), w.Actor,
		w.Kind, params.Algorithm, params.Digits, params.Period, w.Application, w.Secret, w.Person)
	if err != nil {
		return AppSecret{}, fmt.Errorf("storing application secret %q: %w", w.Secret, err)
	}
	return s.AppSecretOf(ctx, w.Application, w.AppName, w.Secret, w.Person)
}

// refuseOtherScope refuses a write for a person of a name the application
// keeps as its own, and the reverse.
func (s *Store) refuseOtherScope(ctx context.Context, w AppWrite) error {
	var other bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM gateway_secrets WHERE application = $1 AND app_secret = $2 AND (person = '') <> ($3 = ''))`,
		w.Application, w.Secret, w.Person).Scan(&other)
	if err != nil {
		return fmt.Errorf("reading application secret %q: %w", w.Secret, err)
	}
	if !other {
		return nil
	}
	if w.Person == "" {
		return fmt.Errorf("secret %q is stored for each person; store it with for_person=True or give it another name: %w", w.Secret, ErrInvalid)
	}
	return fmt.Errorf("secret %q is the application's own; store it without for_person or give it another name: %w", w.Secret, ErrInvalid)
}

// scanApp reads appColumns.
func scanApp(row scanner, appName string, extra ...any) (AppSecret, error) {
	var a AppSecret
	if err := row.Scan(append([]any{&a.Secret, &a.Person, &a.Kind, &a.SetBy, &a.SetAt}, extra...)...); err != nil {
		return AppSecret{}, err //nolint:wrapcheck // callers wrap, and test for sql.ErrNoRows
	}
	a.Name = AppName(appName, a.Secret)
	return a, nil
}

// AppSecretOf is one application secret, or ErrNotFound.
func (s *Store) AppSecretOf(ctx context.Context, appID, appName, secret, person string) (AppSecret, error) {
	a, err := scanApp(s.db.QueryRowContext(ctx, `SELECT `+appColumns+` FROM gateway_secrets WHERE name = $1 AND application = $2`,
		appKey(appID, secret, person), appID), appName)
	if errors.Is(err, sql.ErrNoRows) {
		return AppSecret{}, ErrNotFound
	}
	if err != nil {
		return AppSecret{}, fmt.Errorf("reading application secret %q: %w", secret, err)
	}
	return a, nil
}

// ListApp is every secret an application stored, by name and person.
func (s *Store) ListApp(ctx context.Context, appID, appName string) ([]AppSecret, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appColumns+` FROM gateway_secrets WHERE application = $1 ORDER BY app_secret, person`, appID)
	if err != nil {
		return nil, fmt.Errorf("listing application secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]AppSecret, 0)
	for rows.Next() {
		a, err := scanApp(rows, appName)
		if err != nil {
			return nil, fmt.Errorf("reading an application secret: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing application secrets: %w", err)
	}
	return out, nil
}

// DeleteApp removes one application secret, or returns ErrNotFound.
func (s *Store) DeleteApp(ctx context.Context, appID, secret, person string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM gateway_secrets WHERE name = $1 AND application = $2`, appKey(appID, secret, person), appID)
	if err != nil {
		return fmt.Errorf("deleting application secret %q: %w", secret, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// appFill answers a placeholder naming an application's secret: only in a
// run of that application, only through a connection it declares, and the
// value stored for the run's person, else the application's own. A run for
// one person never reaches another person's.
func (s *Store) appFill(ctx context.Context, app, secret, connection string, wantCode bool) (string, error) {
	full := AppName(app, secret)
	var run AppRun
	ok := false
	if s.apps != nil {
		run, ok = s.apps.RunOf(ctx)
	}
	if !ok || run.Name != app {
		return "", fmt.Errorf("secret %q is application %s's own, and only that application's runs use it", full, app)
	}
	if !slices.Contains(run.Connections, connection) {
		return "", fmt.Errorf("secret %q may not be sent through connection %q; application %s declares %s for its secrets",
			full, connection, app, declared(run.Connections))
	}
	sec, value, err := s.appWithValue(ctx, run, secret)
	if errors.Is(err, ErrNotFound) {
		return "", fmt.Errorf("secret %q is not stored for this run; the application stores it with platform.secret_put", full)
	}
	if err != nil {
		return "", err
	}
	named := sec
	named.Name = full
	if err := kindMatches(named, wantCode); err != nil {
		return "", err
	}
	if !wantCode {
		return value, nil
	}
	secretref.FromContext(ctx).Add(full, value)
	return s.issueCode(ctx, sec, value)
}

// declared lists connections for a refusal.
func declared(conns []string) string {
	if len(conns) == 0 {
		return "no connection"
	}
	return strings.Join(conns, listSep)
}

// appWithValue reads the run's secret and its decrypted value: the one
// stored for the run's person first, then the application's own.
func (s *Store) appWithValue(ctx context.Context, run AppRun, secret string) (Secret, string, error) {
	var stored string
	sec, err := scanMeta(s.db.QueryRowContext(ctx,
		`SELECT `+metaColumns+`, value FROM gateway_secrets WHERE application = $1 AND app_secret = $2 AND person IN ($3, '')
		 ORDER BY person DESC LIMIT 1`, run.ID, secret, run.Person), &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return Secret{}, "", ErrNotFound
	}
	if err != nil {
		return Secret{}, "", fmt.Errorf("reading application secret %q: %w", secret, err)
	}
	if s.enc == nil {
		return sec, stored, nil
	}
	value, err := s.enc.Decrypt(stored)
	if err != nil {
		return Secret{}, "", fmt.Errorf("decrypting application secret %q: %w", secret, err)
	}
	return sec, value, nil
}
