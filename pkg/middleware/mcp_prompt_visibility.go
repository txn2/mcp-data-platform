package middleware

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/txn2/mcp-data-platform/internal/personaname"
)

// PromptVisibilityConfig configures the database-prompt serving middleware.
// There is no admin bypass: an admin sees their own personal prompts (not every
// user's) on the native surface and manages others via the admin API.
type PromptVisibilityConfig struct {
	Authenticator    Authenticator
	PersonasForRoles PersonasForRoles

	// ListVisible returns the caller's visible database prompts as MCP
	// descriptors, each under its scope-prefixed name (global-, <persona>-,
	// personal-) computed per-viewer. Optional; nil disables injection.
	ListVisible func(ctx context.Context, email string, personas []string) []*mcp.Prompt

	// GetByName resolves a prefixed prompt name to the caller's visible database
	// prompt and renders it with the request arguments. Returns ok=false when no
	// such visible prompt exists. Optional; nil disables database serving.
	GetByName func(ctx context.Context, email string, personas []string, name string, args map[string]string) (*mcp.GetPromptResult, bool)
}

// MCPPromptVisibilityMiddleware serves database prompts on the native MCP
// prompts surface scoped to the caller. Database prompts (global, persona,
// personal) are not in the shared static registry — the registry is keyed by
// name and cannot represent the per-viewer scope prefix or two users'
// same-named personal prompts. This middleware injects the caller's visible
// database prompts into prompts/list under their scope-prefixed names, and
// resolves a prefixed name on prompts/get. The caller only ever sees globals,
// their personas' prompts, and their own personal prompts, which is what scopes
// the surface. Built-in prompts remain in the static registry and pass through.
func MCPPromptVisibilityMiddleware(cfg PromptVisibilityConfig) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case methodPromptsList:
				result, err := next(ctx, method, req)
				if err != nil {
					return result, err
				}
				return injectDatabasePrompts(ctx, cfg, req, result)
			case methodPromptsGet:
				if res, ok, err := serveDatabaseGet(ctx, cfg, req); ok || err != nil {
					return res, err
				}
				return next(ctx, method, req)
			default:
				return next(ctx, method, req)
			}
		}
	}
}

// promptCaller is who asks for prompts, empty for nobody in particular.
type promptCaller struct {
	email    string
	personas []string
}

// resolvePromptCaller resolves the caller's email and persona memberships, and
// returns a context carrying the resolved PlatformContext. A nil
// PlatformContext (auth failed or absent) yields an empty identity and the
// original context, so only global database prompts (and the always-visible
// built-ins) are served. The error is unchecked's: the caller could not be
// checked, so nothing is served.
//
// The returned context matters beyond the returned identity: prompts/get is not
// a tools/call, so MCPToolCallMiddleware never ran and nothing downstream has a
// PlatformContext to read. Threading the one resolved here is what lets the
// serving path apply per-caller checks that need more than an email, notably
// the read check on a prompt's attached resources (#1013), which is keyed on
// the caller's subject and persona memberships. The PlatformContext synthesized
// on this path carries identity only; request and session ids belong to the
// tools/call path and stay empty here.
func resolvePromptCaller(ctx context.Context, cfg PromptVisibilityConfig, req mcp.Request) (context.Context, promptCaller, error) {
	pc, why := getOrAuthenticatePC(ctx, req, cfg.Authenticator, cfg.PersonasForRoles, nil)
	if pc == nil {
		return ctx, promptCaller{}, unchecked(why)
	}
	caller := promptCaller{email: pc.UserEmail}
	if cfg.PersonasForRoles != nil {
		caller.personas = cfg.PersonasForRoles(pc.Roles)
	} else if pc.PersonaName != "" {
		caller.personas = personaname.Names(pc.PersonaName)
	}
	return WithPlatformContext(ctx, pc), caller, nil
}

// injectDatabasePrompts appends the caller's visible database prompts (under
// their per-viewer scope prefix) to a prompts/list result. The static result
// holds only built-in prompts, which are global/system and pass through.
func injectDatabasePrompts(ctx context.Context, cfg PromptVisibilityConfig, req mcp.Request, result mcp.Result) (mcp.Result, error) {
	listResult, ok := result.(*mcp.ListPromptsResult)
	if !ok || listResult == nil || cfg.ListVisible == nil {
		return result, nil
	}
	ctx, caller, err := resolvePromptCaller(ctx, cfg, req)
	if err != nil {
		return nil, err
	}
	listResult.Prompts = append(listResult.Prompts, cfg.ListVisible(ctx, caller.email, caller.personas)...)
	return listResult, nil
}

// getPromptParams returns the typed params of a prompts/get request, or nil.
func getPromptParams(req mcp.Request) *mcp.GetPromptParams {
	if req == nil {
		return nil
	}
	params, ok := req.GetParams().(*mcp.GetPromptParams)
	if !ok {
		return nil
	}
	return params
}

// serveDatabaseGet resolves a prefixed prompt name to the caller's visible
// database prompt and serves it, returning (result, true) when it exists.
func serveDatabaseGet(ctx context.Context, cfg PromptVisibilityConfig, req mcp.Request) (mcp.Result, bool, error) {
	if cfg.GetByName == nil {
		return nil, false, nil
	}
	params := getPromptParams(req)
	if params == nil || params.Name == "" {
		return nil, false, nil
	}
	ctx, caller, err := resolvePromptCaller(ctx, cfg, req)
	if err != nil {
		return nil, false, err
	}
	res, ok := cfg.GetByName(ctx, caller.email, caller.personas, params.Name, params.Arguments)
	if !ok {
		return nil, false, nil
	}
	return res, true, nil
}
