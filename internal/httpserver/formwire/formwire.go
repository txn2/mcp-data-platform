// Package formwire assembles forms on the platform's server (#2177-#2180):
// each accepted submission stored in the webhook source made for its form,
// platform.decrypt answered, the viewer key an embedded authenticated form's
// token is signed with, and the reader of a form's submissions. It is the
// composition root's, split out of internal/httpserver for its size budget.
package formwire

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsubmit"
	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcelimitwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/webhookwire"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	trinotoolkit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// trinoKind is the Trino toolkit's kind in the registry.
const trinoKind = "trino"

// Attach makes forms store their submissions in webhook sources and answers
// platform.decrypt (#2178, #2179), where there are endpoints and webhooks.
func Attach(p *platform.Platform, hooks *webhookwire.Webhooks) {
	if p == nil || hooks == nil {
		return
	}
	e := p.Endpoints()
	if e == nil {
		return
	}
	hooks.AttachForms(webhookwire.FormDeps{
		Runner: e.Runner, Commands: e.Commands, Tokens: e.TokenIssuer(), Audit: e.Runner.Audit,
		Sealer: p.RestEncryptor(), Connections: scratchConnections(p),
		MaxFileBytes: resourcelimitwire.Of(p).MaxUploadBytes,
	})
}

// ViewerKey is the key an embedded authenticated form's viewer token is
// signed with (#2177), the one the endpoint layer opens it with; nil where
// there are no endpoints.
func ViewerKey(p *platform.Platform) []byte {
	if p == nil {
		return nil
	}
	if e := p.Endpoints(); e != nil {
		return epform.ViewerKey(e.Runner.FormKey)
	}
	return nil
}

// Submissions reads a form's stored submissions for its owner (#2180),
// through the Trino connection its source is on; nil without a database or a
// Trino toolkit.
func Submissions(p *platform.Platform) *epsubmit.Reader {
	tt := trino(p)
	if tt == nil || p.DB() == nil {
		return nil
	}
	return &epsubmit.Reader{
		Sources: whsource.NewStore(p.DB(), p.RestEncryptor()), Tables: whtable.New(tt, p.Config().Resources.Managed.S3Bucket),
		Query: func(ctx context.Context, connection, sql string) ([]map[string]any, error) {
			res, err := tt.Query(ctx, connection, sql, trinoclient.QueryOptions{Limit: epsubmit.MaxLimit})
			if err != nil {
				return nil, err
			}
			return res.Rows, nil
		},
		Sealer: p.RestEncryptor(), Audit: p.Audit().Logger(),
		Files: people{p.DB()}.files, People: people{p.DB()}.named,
	}
}

// people reads what the Submissions page needs from the platform's own
// database (#3415).
type people struct{ db *sql.DB }

// named is the addresses of the people whose name holds word.
func (d people) named(ctx context.Context, word string) ([]string, error) {
	return d.texts(ctx, `SELECT email FROM users WHERE strpos(lower(concat_ws(' ', first_name, last_name)), lower($1)) > 0 AND email <> '' LIMIT 100`, word)
}

// files is which of the resources still exist.
func (d people) files(ctx context.Context, ids []string) (map[string]bool, error) {
	there, err := d.texts(ctx, `SELECT id FROM resources WHERE id = ANY($1) AND deleted_at IS NULL`, pq.Array(ids))
	out := make(map[string]bool, len(there))
	for _, id := range there {
		out[id] = true
	}
	return out, err
}

func (d people) texts(ctx context.Context, query string, arg any) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("reading for the submissions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			return nil, fmt.Errorf("reading for the submissions: %w", err)
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading for the submissions: %w", err)
	}
	return out, nil
}

// scratchConnections names the Trino connections a form's source can be
// created on; nil without a Trino toolkit.
func scratchConnections(p *platform.Platform) func() []string {
	if tt := trino(p); tt != nil {
		return tt.ScratchConnections
	}
	return nil
}

// trino is the platform's Trino toolkit, nil without one.
func trino(p *platform.Platform) *trinotoolkit.Toolkit {
	if p == nil || p.ToolkitRegistry() == nil {
		return nil
	}
	for _, tk := range p.ToolkitRegistry().GetByKind(trinoKind) {
		if tt, ok := tk.(*trinotoolkit.Toolkit); ok {
			return tt
		}
	}
	return nil
}
