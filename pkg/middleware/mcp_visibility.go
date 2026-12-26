package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// MCP method names used across middleware.
const (
	methodToolsList              = "tools/list"
	methodResourcesTemplatesList = "resources/templates/list"
	methodPromptsList            = "prompts/list"
	methodPromptsGet             = "prompts/get"
)

// ToolVisibilityConfig configures tool visibility filtering for tools/list responses.
type ToolVisibilityConfig struct {
	// GlobalAllow holds static glob patterns from the config file.
	GlobalAllow []string

	// ResolveGlobalDeny returns the deny globs in force for this request.
	// It is a function rather than a slice because the deny list is
	// admin-editable and database-backed: a value captured when the
	// middleware was registered would ignore every later edit. Nil means
	// nothing is denied globally.
	ResolveGlobalDeny func(ctx context.Context) []string

	// Authenticator resolves the caller's identity from the request context.
	Authenticator Authenticator

	// IsToolAllowedForPersona checks whether a tool is allowed for a persona.
	// Takes (personaName, toolName) and returns true if allowed.
	// If nil, persona-based filtering is skipped.
	IsToolAllowedForPersona func(ctx context.Context, roles []string, toolName string) bool
}

// MCPToolVisibilityMiddleware creates MCP protocol-level middleware that filters
// tools/list responses. It applies two layers of filtering:
//
//  1. Global allow/deny patterns from config (static, applies to all users)
//  2. Persona-based filtering (dynamic, based on the authenticated user's persona)
//
// The persona filter ensures agents only see tools they're authorized to use,
// reducing token waste and preventing confusion from inaccessible tools.
func MCPToolVisibilityMiddleware(cfg ToolVisibilityConfig) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if err != nil {
				return result, err
			}
			return filterToolVisibility(ctx, cfg, method, result)
		}
	}
}

// filterToolVisibility filters tools from a tools/list response based on
// global patterns and persona rules. Non-tools/list methods pass through unchanged.
func filterToolVisibility(ctx context.Context, cfg ToolVisibilityConfig, method string, result mcp.Result) (mcp.Result, error) {
	if method != methodToolsList {
		return result, nil
	}

	listResult, ok := result.(*mcp.ListToolsResult)
	if !ok || listResult == nil || mcpcontext.WholeToolList(ctx) {
		return result, nil
	}

	caller, err := resolveCallerIfNeeded(ctx, cfg)
	if refused := unchecked(err); refused != nil {
		return nil, refused
	}
	// Resolved once per tools/list rather than once per tool: the deny list
	// is one lookup, and every tool in the response must be judged against
	// the same snapshot of it.
	var deny []string
	if cfg.ResolveGlobalDeny != nil {
		deny = cfg.ResolveGlobalDeny(ctx)
	}
	listResult.Tools = filterTools(ctx, listResult.Tools, cfg, caller, deny)

	return listResult, nil
}

// filterTools applies global and persona-based filtering to a tool list.
// deny is the caller-resolved global deny list for this request. An
// authenticated caller is always judged by the persona check, with whatever
// roles they hold: no roles reaches no persona, as a tool call reads it,
// never "no filtering" (#2888).
func filterTools(ctx context.Context, tools []*mcp.Tool, cfg ToolVisibilityConfig, caller *UserInfo, deny []string) []*mcp.Tool {
	filtered := make([]*mcp.Tool, 0, len(tools))
	for _, tool := range tools {
		if !IsToolVisible(tool.Name, cfg.GlobalAllow, deny) {
			continue
		}
		if caller != nil && !cfg.IsToolAllowedForPersona(ctx, caller.Roles, tool.Name) {
			continue
		}
		filtered = append(filtered, tool)
	}
	return filtered
}

// resolveCallerIfNeeded resolves the caller when persona filtering is
// configured, nil with the reason when it is not or no caller authenticated.
func resolveCallerIfNeeded(ctx context.Context, cfg ToolVisibilityConfig) (*UserInfo, error) {
	if cfg.Authenticator == nil || cfg.IsToolAllowedForPersona == nil {
		return nil, errNoCaller
	}
	return resolveCaller(ctx, cfg.Authenticator)
}

// resolveCaller is the caller on the request context, nil with the reason when
// none authenticated.
func resolveCaller(ctx context.Context, authenticator Authenticator) (*UserInfo, error) {
	// Try pre-authenticated user first (set by HTTP-level auth middleware).
	if userInfo := GetPreAuthenticatedUser(ctx); userInfo != nil {
		return userInfo, nil
	}

	// Fall back to authenticating from the context (e.g. token in headers).
	userInfo, err := authenticator.Authenticate(ctx)
	if err == nil && userInfo == nil {
		err = errNoCaller
	}
	if err != nil {
		slog.DebugContext(ctx, "visibility: no authenticated user for tools/list filtering")
		return nil, fmt.Errorf("resolving the caller of tools/list: %w", err)
	}
	return userInfo, nil
}

// IsToolVisible determines whether a tool should appear in tools/list based on
// allow/deny glob patterns. Semantics:
//   - No patterns configured: all tools visible
//   - Allow only: only matching tools pass
//   - Deny only: all pass except denied
//   - Both: allow first, then deny removes from that set
//   - Invalid glob patterns are treated as non-matching (silent skip)
func IsToolVisible(name string, allow, deny []string) bool {
	if len(allow) == 0 && len(deny) == 0 {
		return true
	}

	visible := len(allow) == 0 // If no allow rules, default to visible

	for _, pattern := range allow {
		if matched, err := filepath.Match(pattern, name); err == nil && matched {
			visible = true
			break
		}
	}

	if !visible {
		return false
	}

	for _, pattern := range deny {
		if matched, err := filepath.Match(pattern, name); err == nil && matched {
			return false
		}
	}

	return true
}
