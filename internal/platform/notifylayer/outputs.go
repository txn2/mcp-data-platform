package notifylayer

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// maxNamedOutputs is how many of a script's outputs a refusal names.
const maxNamedOutputs = 20

// ScriptOutput is one portal output of a script: the name platform.export
// wrote it under, and the asset it is.
type ScriptOutput struct {
	Name    string
	AssetID string
}

// ScriptOutputs reads the portal outputs of one script (#3065).
type ScriptOutputs interface {
	// Outputs returns scriptID's own outputs, the one called name first when
	// there is one, at most maxNamedOutputs others after it.
	Outputs(ctx context.Context, scriptID, name string) ([]ScriptOutput, error)
}

// outputsQuery reads a script's outputs by the identity platform.export writes
// them under ($2, script.OutputIdentityKey with no name). The key alone is not
// proof: the export tools take an idempotency key from their caller. So the
// asset is also owned by the script's principal, and is not one the platform
// recorded another script or a person as having created, since two people's
// scripts of one name share a principal.
const outputsQuery = `
	SELECT a.id, a.idempotency_key
	  FROM portal_assets a JOIN scripts s ON a.owner_id = $3 || s.name
	 WHERE s.id::text = $1 AND a.idempotency_key LIKE $2 || '%' AND a.deleted_at IS NULL
	   AND NOT EXISTS (SELECT 1 FROM content_producers cp
	        WHERE cp.target_kind = 'asset' AND cp.target_id = a.id AND cp.created AND cp.producer_id <> $1)
	 ORDER BY (a.idempotency_key = $2 || $4) DESC, a.updated_at DESC
	 LIMIT $5`

type outputStore struct{ db *sql.DB }

// NewScriptOutputs reads scripts' outputs from db, nil without one.
func NewScriptOutputs(db *sql.DB) ScriptOutputs {
	if db == nil {
		return nil
	}
	return &outputStore{db: db}
}

// Outputs implements ScriptOutputs.
func (s *outputStore) Outputs(ctx context.Context, scriptID, name string) ([]ScriptOutput, error) {
	prefix := script.OutputIdentityKey(scriptID, "")
	rows, err := s.db.QueryContext(ctx, outputsQuery, scriptID, prefix, script.PrincipalPrefix, name, maxNamedOutputs+1)
	if err != nil {
		return nil, fmt.Errorf("reading the script's outputs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ScriptOutput{}
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, fmt.Errorf("reading the script's outputs: %w", err)
		}
		out = append(out, ScriptOutput{Name: strings.TrimPrefix(key, prefix), AssetID: id})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the script's outputs: %w", err)
	}
	return out, nil
}

// namedOutput is the asset a publish inside a script's run means by name: the
// script's own output of that name (#3065). When it has none, hint is what a
// refusal says about the outputs it does have, its own only. Both are empty
// for a call no script made.
func (h *Handle) namedOutput(ctx context.Context, name string) (id, hint string, err error) {
	scriptID := scriptsession.ScriptOf(ctx)
	if scriptID == "" || h.cfg.Outputs == nil {
		return "", "", nil
	}
	outputs, err := h.cfg.Outputs.Outputs(ctx, scriptID, name)
	if err != nil {
		return "", "", err //nolint:wrapcheck // says what was being read
	}
	if len(outputs) == 0 {
		return "", "; this script has written no outputs of its own", nil
	}
	if outputs[0].Name == name {
		return outputs[0].AssetID, "", nil
	}
	names := make([]string, 0, maxNamedOutputs)
	for _, o := range outputs[:min(len(outputs), maxNamedOutputs)] {
		names = append(names, fmt.Sprintf("%q", o.Name))
	}
	more := ""
	if len(outputs) > maxNamedOutputs {
		more = " and more"
	}
	return "", "; this script's outputs are " + strings.Join(names, ", ") + more, nil
}
