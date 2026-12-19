package scriptsession

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// Applications is what a session asks about the applications holding an
// application database's schemas (#2539): the one whose run role a script's
// statements log in as, and the one holding a schema a statement was refused
// on.
type Applications struct {
	// RunAs is the id of the application whose run role the statements of
	// the script scriptID runs on connection log in as: the application it
	// is a part of, when that application holds a schema on connection. ""
	// for none. An error is a lookup that failed, which is not the same
	// answer: the run's role cannot be told.
	RunAs func(ctx context.Context, scriptID, connection string) (string, error)
	// Schema is the schema the application's environment ("" for the last)
	// runs in on connection, "" when it holds none there (#3164).
	Schema func(ctx context.Context, application, environment, connection string) (string, error)
	// Holder is the id and name of the application holding schema on
	// connection, empty for none.
	Holder func(ctx context.Context, connection, schema string) (id, name string)
}

type scriptKey struct{}

// WithScript marks ctx as a session of the script with id scriptID: a draft,
// which carries no producer, names its script this way. "" leaves ctx as it
// is.
func WithScript(ctx context.Context, scriptID string) context.Context {
	if scriptID == "" {
		return ctx
	}
	return context.WithValue(ctx, scriptKey{}, scriptID)
}

// ScriptOf is the script a session runs: the one WithScript named, else the
// script a run or an endpoint request is produced by. "" for none.
func ScriptOf(ctx context.Context) string {
	if id, ok := ctx.Value(scriptKey{}).(string); ok && id != "" {
		return id
	}
	if p, ok := producedby.From(ctx); ok && p.Kind == producedby.KindScript {
		return p.ID
	}
	return ""
}

type runAsKey struct{}

type environmentKey struct{}

type noWritesKey struct{}

// WithNoWrites marks ctx as a session's that persists nothing: a draft run
// without allow_writes, and an endpoint run while its page is captured (#2949).
// The run's write barrier refuses the calls that write; a transaction's commit
// is rolled back here, because a statement that writes can be read with
// tx.query (INSERT ... RETURNING), which the barrier admits.
func WithNoWrites(ctx context.Context) context.Context {
	return context.WithValue(ctx, noWritesKey{}, true)
}

// NoWrites reports whether WithNoWrites marked ctx.
func NoWrites(ctx context.Context) bool {
	marked, _ := ctx.Value(noWritesKey{}).(bool)
	return marked
}

// WithEnvironment records on ctx the application environment the session's
// script runs in, "" for the last (#2709): its statements log in as the run
// role of the schema that environment runs in.
func WithEnvironment(ctx context.Context, env string) context.Context {
	return context.WithValue(ctx, environmentKey{}, env)
}

// environmentOf is the environment WithEnvironment recorded, "" for none.
func environmentOf(ctx context.Context) string {
	env, _ := ctx.Value(environmentKey{}).(string)
	return env
}

// knownRunAs is the application a caller already read for the session's
// script, and the connection its schema is on.
type knownRunAs struct{ app, connection string }

// WithRunAs records on ctx the application the session's script is a part of
// and the connection its schema is on ("" for none), for a caller that read
// them already: an endpoint request reads them with its stamp, so none of its
// statements queries for them.
func WithRunAs(ctx context.Context, app, connection string) context.Context {
	return context.WithValue(ctx, runAsKey{}, knownRunAs{app: app, connection: connection})
}

// RunAsApplication is the id of the application WithRunAs recorded on ctx,
// "" for none: the application a run belongs to, whose secrets it fills
// (#3116).
func RunAsApplication(ctx context.Context) string {
	known, _ := ctx.Value(runAsKey{}).(knownRunAs)
	return known.app
}

// runAs is the application whose run role the session's statements on
// connection log in as: the one WithRunAs recorded, else asked once per
// connection. A lookup that fails is asked again by the next statement.
func (c *appdbCaller) runAs(connection string) (string, error) {
	c.mu.Lock()
	if app, ok := c.apps[connection]; ok {
		c.mu.Unlock()
		return app, nil
	}
	c.mu.Unlock()
	app := ""
	if known, ok := c.ctx.Value(runAsKey{}).(knownRunAs); ok {
		if known.app != "" && known.connection == connection {
			app = known.app
		}
	} else if c.db.Applications.RunAs != nil {
		if id := ScriptOf(c.ctx); id != "" {
			var err error
			if app, err = c.db.Applications.RunAs(c.ctx, id, connection); err != nil {
				return "", err
			}
		}
	}
	c.mu.Lock()
	if c.apps == nil {
		c.apps = map[string]string{}
	}
	c.apps[connection] = app
	c.mu.Unlock()
	return app, nil
}

// errSchemaUnknown refuses maintenance whose schema could not be read: it
// runs as the connection's own login, so it never runs unqualified for want
// of an answer.
var errSchemaUnknown = errors.New("the schema this run's application environment runs in could not be read, so nothing was maintained; run it again")

// maintainedSchema is the schema platform.maintain is kept to on connection
// (#3164): the one the run's application environment runs in, or "" for a
// script whose application holds no schema there.
func (c *appdbCaller) maintainedSchema(ctx context.Context, connection string) (string, error) {
	app, err := c.runAs(connection)
	if err != nil {
		return "", errSchemaUnknown
	}
	if app == "" {
		return "", nil
	}
	if c.db.Applications.Schema == nil {
		return "", errSchemaUnknown
	}
	env := environmentOf(c.ctx)
	schema, err := c.db.Applications.Schema(ctx, app, env, connection)
	if err != nil {
		return "", errSchemaUnknown
	}
	if schema == "" {
		return "", fmt.Errorf("the application environment this run is in holds no schema on connection %q, so platform.maintain has nothing to act on", connection)
	}
	return schema, nil
}

// deniedSchemaPrefix opens PostgreSQL's refusal of a schema the role has no
// USAGE on.
const deniedSchemaPrefix = "permission denied for schema "

// insufficientPrivilege is the SQLSTATE of a privilege refusal.
const insufficientPrivilege = "42501"

// CodeSchemaOfAnotherApplication is a statement refused on a schema another
// application holds (#2539).
const CodeSchemaOfAnotherApplication = "schema_of_another_application"

// reword names the application holding the schema a statement was refused
// on, when it is not the script's own: only an application's own scripts
// read and write its schema, and everything else reaches its data through
// what it exposes. The database refused the statement; this only says why.
func (c *appdbCaller) reword(connection string, err error) error {
	refusal, ok := errors.AsType[*RefusalError](err)
	if !ok || c.db.Applications.Holder == nil || connection == "" {
		return err
	}
	pg, _ := refusal.Envelope["postgres"].(map[string]any)
	state, _ := pg["sqlstate"].(string)
	message, _ := pg[keyMessage].(string)
	schema, found := strings.CutPrefix(message, deniedSchemaPrefix)
	if state != insufficientPrivilege || !found {
		return err
	}
	schema = strings.Trim(schema, `"`)
	id, name := c.db.Applications.Holder(c.ctx, connection, schema)
	if own, _ := c.runAs(connection); id == "" || id == own {
		return err
	}
	text := fmt.Sprintf("schema %s on connection %s belongs to application %q, and only its own scripts read and write it; "+
		"reach its data through what application %q exposes: its endpoints and its exports", schema, connection, name, name)
	env := make(map[string]any, len(refusal.Envelope))
	maps.Copy(env, refusal.Envelope)
	env["code"], env[keyMessage], env["application"] = CodeSchemaOfAnotherApplication, text, name
	return NewRefusal(text, env)
}
