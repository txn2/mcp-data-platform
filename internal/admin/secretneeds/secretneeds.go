// Package secretneeds finds what uses each stored secret and why some of it
// cannot (#3488, #3489): connections, automations, applications and bot
// checks. It reads the names of secrets and never a value.
package secretneeds

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/graphcache"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// What uses a secret.
const (
	KindConnection  = "connection"
	KindAutomation  = "automation"
	KindApplication = "application"
	KindBotCheck    = "bot_check"
)

// PortalUses are the uses of the platform itself, which a secret is allowed
// for among its connections, with what a person reads for each.
var PortalUses = map[string]string{
	botcheck.SecretUse: "Bot protection of endpoints", scripttoken.SecretUse: "Tokens signed by automations",
	appidentity.SecretUse: "Sign-in to applications",
}

// Use is one thing that uses a secret.
type Use struct {
	Kind string `json:"kind" enums:"connection,automation,application,bot_check" example:"connection"`
	ID   string `json:"id" example:"api/shop"`
	Name string `json:"name" example:"shop"`
	// Href is its page.
	Href string `json:"href" example:"/portal/admin/connections/api/shop"`
	// Refused is a connection whose service refused the value there is.
	Refused bool `json:"refused,omitempty"`
	// Cannot says why it cannot use the secret, empty when it can.
	Cannot []Reason `json:"cannot"`

	// through are what the secret has to be allowed for, as far as that is
	// known: one of them is enough.
	through []string
	// value and code are how it asks for the secret.
	value, code bool
	// signs is an automation that signs tokens with it.
	signs bool
	// actsAs are the personas an automation runs with.
	actsAs    *persona.Persona
	refusedAt time.Time
	// holds is a connection that reads the secret once, as it is put into
	// service, and answeredAt when its service last answered: its calls use
	// the secret and do not name it.
	holds      bool
	answeredAt time.Time
}

// Holds reports a connection whose calls use the secret without naming it.
func (u Use) Holds() bool { return u.holds && len(u.Cannot) == 0 }

// AnsweredAt is when the service of such a connection last answered.
func (u Use) AnsweredAt() time.Time { return u.answeredAt }

// AsksForCode reports a use that names the secret only as a one-time code.
func (u Use) AsksForCode() bool { return u.code && !u.value }

// Through is the one connection it is known to send the secret through.
func (u Use) Through() string {
	if len(u.through) == 1 && u.Kind != KindBotCheck {
		return u.through[0]
	}
	return ""
}

// Held are the kinds of connection that read their secrets once, as they are
// put into service; the others read them for every request.
var Held = map[string]bool{"trino": true, "s3": true, "appdb": true}

// Connection is a connection and the secrets its settings name.
type Connection struct {
	Kind, Name string
	// FilledFor is the name a secret's allowed connections list it by.
	FilledFor string
	Names     []string
}

// Finder reads what uses secrets.
type Finder struct {
	DB          *sql.DB
	Connections func(ctx context.Context) ([]Connection, error)
	Personas    *persona.Registry
}

// Uses are what uses each secret, by its name. A name nothing is stored under
// is among them.
type Uses map[string][]Use

// All reads every use of every secret.
func (f Finder) All(ctx context.Context) (Uses, error) {
	var conns, scripts, apps, checks Uses
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { conns, err = f.connections(gctx); return err })
	g.Go(func() (err error) { scripts, err = f.automations(gctx); return err })
	g.Go(func() (err error) { apps, err = f.applications(gctx); return err })
	g.Go(func() (err error) { checks, err = f.botChecks(gctx); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("finding what uses the secrets: %w", err)
	}
	out := Uses{}
	for _, part := range []Uses{conns, scripts, apps, checks} {
		for name, uses := range part {
			out[name] = append(out[name], uses...)
		}
	}
	for _, uses := range out {
		slices.SortStableFunc(uses, func(a, b Use) int {
			return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), namesort.Compare(a.Name, b.Name))
		})
	}
	return out, nil
}

func rank(kind string) int {
	return slices.Index([]string{KindConnection, KindAutomation, KindApplication, KindBotCheck}, kind)
}

// add puts a use under the secret a placeholder looks up, together with what
// the same thing already uses it for.
func (u Uses) add(lookup string, use Use) {
	name, code := secretref.IsTOTPName(lookup)
	if !code {
		name = lookup
	}
	if name == "" {
		return
	}
	use.Cannot, use.code, use.value = []Reason{}, code, !code
	if i := slices.IndexFunc(u[name], func(have Use) bool { return have.Kind == use.Kind && have.ID == use.ID }); i >= 0 {
		have := &u[name][i]
		have.code, have.value, have.signs = have.code || use.code, have.value || use.value, have.signs || use.signs
		if len(use.through) == 0 || len(have.through) == 0 {
			have.through = nil
		}
		return
	}
	u[name] = append(u[name], use)
}

func (f Finder) connections(ctx context.Context) (Uses, error) {
	var conns []Connection
	var states map[connhealth.ID]connhealth.Record
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { conns, err = f.Connections(gctx); return err })
	g.Go(func() (err error) { states, err = connhealth.Store{DB: f.DB}.All(gctx); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the connections: %w", err)
	}
	out := Uses{}
	for _, c := range conns {
		id := connhealth.ID{Kind: c.Kind, Name: c.Name}
		use := Use{Kind: KindConnection, ID: id.String(), Name: c.Name, Href: page("admin", "connections", c.Kind, c.Name), through: []string{c.FilledFor}}
		state := states[id]
		if use.holds, use.answeredAt = Held[c.Kind], state.AnsweredAt; state.State == connstate.AuthFailed {
			use.refusedAt = state.FoundAt
		}
		for _, name := range c.Names {
			out.add(name, use)
		}
	}
	return out, nil
}

// scriptsSQL is the version each automation runs, of those that may name a
// secret.
const scriptsSQL = `SELECT s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), v.source_code, v.author_roles
	FROM scripts s JOIN LATERAL (SELECT source_code, author_roles FROM script_versions
		WHERE script_id = s.id AND status = 'applied' ORDER BY version DESC LIMIT 1) v ON TRUE
	WHERE v.source_code ~ '\{\{\s*(secret|totp):|_token'`

// readsAtOnce is how many sources a request reads beside each other.
const readsAtOnce = 4

func (f Finder) automations(ctx context.Context) (Uses, error) {
	return f.automationsAt(ctx, readsAtOnce)
}

// ReadAhead reads the sources of the automations that may name a secret, one
// after the other, so that the first request finds them read (#3633).
func (f Finder) ReadAhead(ctx context.Context) error {
	_, err := f.automationsAt(ctx, 1)
	return err
}

// automationsAt reads at most atOnce sources at a time.
func (f Finder) automationsAt(ctx context.Context, atOnce int) (Uses, error) {
	var uses []Use
	var sources []string
	err := f.read(ctx, scriptsSQL, func(scan func(...any) error) error {
		var source string
		var roles []string
		use := Use{Kind: KindAutomation}
		if err := scan(&use.ID, &use.Name, &source, pq.Array(&roles)); err != nil {
			return err
		}
		use.Href = page("automations", use.ID)
		if held, ok := f.Personas.GetForRoles(roles); ok {
			use.actsAs = held
		}
		uses, sources = append(uses, use), append(sources, source)
		return nil
	})
	if err != nil {
		return nil, err
	}
	read := make([]asks, len(sources))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	for i, source := range sources {
		g.Go(func() error {
			if gctx.Err() == nil {
				read[i] = asksOf(source)
			}
			return gctx.Err()
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the automations that name a secret: %w", err)
	}
	out := Uses{}
	for i, use := range uses {
		out.source(read[i], use)
	}
	return out, nil
}

// source adds the secrets an automation's source asks for.
func (u Uses) source(asks asks, use Use) {
	for _, name := range asks.signs {
		signing := use
		signing.signs, signing.through = true, []string{scripttoken.SecretUse}
		u.add(name, signing)
	}
	use.through = asks.through
	for _, name := range asks.names {
		u.add(name, use)
	}
}

// asks is what a source does with secrets: the ones it names, the ones it signs
// tokens with, and the connections it sends through.
type asks struct{ names, signs, through []string }

// inSources is the asks of each source that was read, by its digest: they
// depend on the source alone, so nothing kept is ever out of date.
var inSources = graphcache.New[asks](maxSources)

// maxSources is how many sources' asks are kept, a few names each.
const maxSources = 4096

func asksOf(source string) asks {
	key := graphcache.KeyOf(source, nil)
	if kept, ok := inSources.Get(key); ok {
		return kept
	}
	nodes := scriptflow.Derive(source).Nodes
	out := asks{names: secretref.Names(source), through: sends(nodes)}
	for _, n := range nodes {
		if name, ok := strings.CutPrefix(n.Subtitle, "key "); ok && n.Kind == scriptflow.KindToken && !n.Computed {
			out.signs = append(out.signs, name)
		}
	}
	inSources.Put(key, out)
	return out
}

// sends are the connections the API steps name, nil when a step works its
// connection out as it runs.
func sends(nodes []scriptflow.Node) []string {
	var out []string
	for _, n := range nodes {
		switch {
		case n.API == nil:
		case n.API.Connection == "":
			return nil
		case !slices.Contains(out, n.API.Connection):
			out = append(out, n.API.Connection)
		}
	}
	return out
}

const applicationsSQL = `SELECT a.id, a.name, v.value, FALSE FROM application_variables v JOIN applications a ON a.id = v.application_id
		WHERE position('{{' in v.value) > 0
	UNION ALL SELECT a.id, a.name, p.client_secret_ref, TRUE FROM application_identity_providers p JOIN applications a ON a.id = p.application_id`

func (f Finder) applications(ctx context.Context) (Uses, error) {
	out := Uses{}
	err := f.read(ctx, applicationsSQL, func(scan func(...any) error) error {
		use := Use{Kind: KindApplication}
		var text string
		var signIn bool
		if err := scan(&use.ID, &use.Name, &text, &signIn); err != nil {
			return err
		}
		use.Href = page("applications", use.Name)
		if signIn {
			use.through = []string{appidentity.SecretUse}
			out.add(appidentity.SecretName(text), use)
			return nil
		}
		for _, name := range secretref.Names(text) {
			out.add(name, use)
		}
		return nil
	})
	return out, err
}

func (f Finder) botChecks(ctx context.Context) (Uses, error) {
	out := Uses{}
	err := f.read(ctx, `SELECT name, secret_name FROM bot_checks WHERE secret_name <> ''`, func(scan func(...any) error) error {
		use := Use{Kind: KindBotCheck, Href: page("admin", "settings", "bot-checks"), through: []string{botcheck.SecretUse}}
		var secret string
		if err := scan(&use.Name, &secret); err != nil {
			return err
		}
		use.ID = use.Name
		out.add(secret, use)
		return nil
	})
	return out, err
}

func (f Finder) read(ctx context.Context, query string, each func(scan func(...any) error) error) error {
	rows, err := f.DB.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("reading what names a secret: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := each(rows.Scan); err != nil {
			return fmt.Errorf("reading what names a secret: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading what names a secret: %w", err)
	}
	return nil
}

func page(parts ...string) string {
	escaped := make([]string, len(parts))
	for i, p := range parts {
		escaped[i] = url.PathEscape(p)
	}
	return "/portal/" + strings.Join(escaped, "/")
}
