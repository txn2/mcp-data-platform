package scriptrename

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/persondecide"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Fields are manage_script update's rename fields.
type Fields struct {
	// RenameTo is the script's new name.
	RenameTo string `json:"rename_to,omitempty"`
	// Reason is why, for the person who approves an agent's rename that
	// waits on one.
	Reason string `json:"reason,omitempty"`
}

// Properties are the fields' schema.
func Properties() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	return map[string]any{
		"rename_to": str("update: the script's new name, which no other script holds whoever owns it (owner and administrators). " +
			"Send it with name, owner_email and reason only; other changes go in another update. It keeps the id, versions, handlers, " +
			"runs, state and output files; the result's changes say what moved. A library a version that can still run loads is not " +
			"renamed, and the refusal names those versions. Renaming a part of a released application waits on a person: your client " +
			"asks them, or a request is filed in the portal's Approvals (APPROVAL_REQUIRED) and you call again once it is approved."),
		"reason": str("update with rename_to: why, for the person who approves it when it waits on one."),
	}
}

// Tool renames sc for manage_script update rename_to, asking the person
// through their client, or filing a request, when the rename waits on them.
func (r *Renamer) Tool(ctx context.Context, req *mcp.CallToolRequest, actor Actor, sc *script.Script, in Fields) *mcp.CallToolResult {
	flow := persondecide.Flow{
		Prefix: KeyPrefix,
		File: func(ctx context.Context, m persondecide.Move) (string, error) {
			move, _ := m.(Move)
			filed, err := r.RequestRename(ctx, actor, move, in.Reason)
			if err != nil {
				return "", err
			}
			return filed.ID, nil
		},
		Message: Message, PortalURL: r.PortalURL,
		Result: func(v any) *mcp.CallToolResult {
			data, err := wirejson.Marshal(v)
			if err != nil {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "failed to encode the result: " + err.Error()}}}
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
		},
	}
	return flow.Run(ctx, req, func(decided string) (any, error) {
		return r.Rename(ctx, actor, sc, in.RenameTo, decided)
	})
}

// Message is the text a rename's error is answered with: a refusal for a
// library's loaders names each of them.
func Message(err error) string {
	var refused *RefusedError
	if !errors.As(err, &refused) {
		return err.Error()
	}
	if len(refused.Loaders) == 0 {
		return refused.Msg
	}
	lines := make([]string, 0, len(refused.Loaders))
	for _, l := range refused.Loaders {
		lines = append(lines, fmt.Sprintf("%s (owner %s): v%d, %s", l.Script, l.Owner, l.Version, l.describe()))
	}
	return refused.Msg + " " + strings.Join(lines, "; ") + "."
}

// describe says why a loader's version can run, as a person reads it.
func (l Loader) describe() string {
	switch l.Why {
	case WhyRelease:
		if l.Application != "" {
			return "pinned by a release of " + l.Application
		}
		return "pinned by a release"
	case WhyApproved:
		return "the approved version"
	case WhyRun:
		return "a queued or running run"
	}
	return "the latest saved version"
}
