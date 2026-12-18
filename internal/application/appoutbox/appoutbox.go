// Package appoutbox is an application's webhook sources that wait for their
// outbox table (#3152). A postgres outbox source that is a part of an
// application can be saved, disabled, before the environment it reads has
// its table: an environment's tables appear with its first release. The
// release that creates the table enables the source, and until then the
// application's page says what it waits for.
package appoutbox

import (
	"context"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Store reads an application's webhook sources that read an outbox and
// enables one (the webhook source store and the application database
// toolkit).
type Store interface {
	// Waiting is the outbox table of source name when it is a disabled
	// postgres outbox source on connection whose outbox cannot be read yet;
	// ok is false for any other source.
	Waiting(ctx context.Context, name, connection string) (table string, ok bool, err error)
	// Enable turns source name on.
	Enable(ctx context.Context, name string) error
}

// Wait is what a webhook source part waits for: its outbox table, and the
// environment whose schema holds it.
type Wait struct {
	Table       string `json:"table" example:"orders_prod.signups_outbox"`
	Environment string `json:"environment" example:"prod"`
	// Released is whether that environment has run a release yet.
	Released bool `json:"released"`
}

// Waiting is a's webhook source parts waiting for their outbox table, by
// name. A source that cannot be read is logged and left out.
func Waiting(ctx context.Context, st Store, a *application.Application) map[string]string {
	out := map[string]string{}
	if st == nil || a.Connection == "" {
		return out
	}
	for _, p := range a.Parts {
		if p.Kind != application.KindSource {
			continue
		}
		table, ok, err := st.Waiting(ctx, p.ID, a.Connection)
		if err != nil {
			slog.WarnContext(ctx, "application: reading a webhook source's outbox failed",
				"source", logsan.SanitizeForLog(p.ID), "error", logsan.SanitizeForLog(err.Error()))
			continue
		}
		if ok {
			out[p.ID] = table
		}
	}
	return out
}

// Waits is what each of a's waiting source parts waits for, by name;
// schemaOf is the schema an environment runs in. Only a table in one of a's
// environments' schemas is told: the page names no table of a schema the
// application does not hold.
func Waits(ctx context.Context, st Store, a *application.Application, schemaOf func(*application.Environment) string) map[string]*Wait {
	out := map[string]*Wait{}
	for name, table := range Waiting(ctx, st, a) {
		schema, _, _ := strings.Cut(table, ".")
		for i := range a.Environments {
			if e := &a.Environments[i]; schemaOf(e) == schema {
				out[name] = &Wait{Table: table, Environment: e.Name, Released: e.Release > 0}
				break
			}
		}
	}
	return out
}

// EnableCreated enables each source in before whose outbox the migrations
// just applied made readable. A source enabled by hand meanwhile is left
// alone; a failure is logged, and the source stays off for an administrator
// to enable.
func EnableCreated(ctx context.Context, st Store, a *application.Application, before map[string]string) {
	if len(before) == 0 {
		return
	}
	after := Waiting(ctx, st, a)
	for name := range before {
		if _, still := after[name]; still {
			continue
		}
		if err := st.Enable(ctx, name); err != nil {
			slog.WarnContext(ctx, "application: enabling a webhook source whose outbox a release created failed",
				"application", logsan.SanitizeForLog(a.Name), "source", logsan.SanitizeForLog(name),
				"error", logsan.SanitizeForLog(err.Error()))
		}
	}
}
