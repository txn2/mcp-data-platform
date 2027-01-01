// Package platform provides the main platform orchestration.
package platform

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/knowledgelayer"
	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/platform/tilefacts"
	"github.com/txn2/mcp-data-platform/internal/platform/toolargs"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	personapkg "github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/instructions"
	"github.com/txn2/mcp-data-platform/pkg/session"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Info contains information about the platform deployment.
type Info struct {
	Name                string            `json:"name"`
	Version             string            `json:"version"`
	Description         string            `json:"description,omitempty"`
	Tags                []string          `json:"tags,omitempty"`
	SessionID           string            `json:"session_id,omitempty"`
	SessionExpiresAt    string            `json:"session_expires_at,omitempty"`
	ProtocolVersion     string            `json:"protocol_version,omitempty"`
	AgentInstructions   string            `json:"agent_instructions,omitempty"`
	Toolkits            []string          `json:"toolkits"`
	ToolkitDescriptions map[string]string `json:"toolkit_descriptions,omitempty"`
	PortalURL           string            `json:"portal_url,omitempty"`
	Persona             *PersonaInfo      `json:"persona,omitempty"`
	// Notices is what is waiting for this caller: unresolved feedback other
	// people left on assets they own, and artifacts newly shared with them
	// (#1278). Absent when there is nothing to report. Delivering it advances
	// the caller's watermark, so it is shown once.
	Notices *Notices `json:"notices,omitempty"`
	// FailingAutomations is the caller's automations whose latest run
	// failed (#1934), and FailingAutomationsTotal how many there are. They
	// sit here rather than in Notices because releases up to v1.137.1
	// advertised notices as a closed object (#1971): a key added to it is
	// refused by a client still holding one of those tool lists, and the top
	// level has been advertised open since platform_info first declared an
	// output schema (v1.102.0).
	FailingAutomations      []notices.AutomationNotice `json:"failing_automations,omitempty"`
	FailingAutomationsTotal int                        `json:"failing_automations_total,omitempty"`
	// BackgroundExports finished or failed since the caller was last briefed
	// (#2212), each with the key its tool reads it again by.
	BackgroundExports []notices.ExportNotice `json:"background_exports,omitempty"`
	// WaitingOnYou is the requests that wait on the caller by name (#3710),
	// newest first, each with its link, and WaitingOnYouTotal how many there
	// are. Both are absent when there are none.
	WaitingOnYou      []notices.WaitingNotice `json:"waiting_on_you,omitempty"`
	WaitingOnYouTotal int                     `json:"waiting_on_you_total,omitempty"`
	// ChatsWithNew is in how many chats of the caller there is something they have
	// not read (#3605). What it says is read with manage_chat.
	ChatsWithNew  int               `json:"chats_with_new_messages,omitempty"`
	Features      Features          `json:"features"`
	ConfigVersion ConfigVersionInfo `json:"config_version"`
	// Limits is the ceilings this deployment puts on what the caller's tools
	// return or write, with the key that sets each (#2057). Absent when the
	// caller reaches no bounded tool.
	Limits *Limits `json:"limits,omitempty"`
}

// SessionNotices is what platform_info tells a session at its start. Where it reads
// what waits on a caller (#3710) and what is new in their chats (#3605) is set on it
// before the first session is served.
func SessionNotices(p *Platform) *notices.Handle { return p.portalStore.Notices() }

// Notices is the caller's session-start digest, aliased so a library consumer
// can name the type the Info field carries.
type Notices = notices.Digest

// ConfigVersionInfo provides information about the config API version.
type ConfigVersionInfo struct {
	APIVersion        string   `json:"api_version"`
	SupportedVersions []string `json:"supported_versions"`
	LatestVersion     string   `json:"latest_version"`
}

// PersonaInfo provides summary information about a persona.
type PersonaInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description,omitempty"`
}

// Features describes enabled platform features. QueryEnrichment and
// StorageEnrichment are always false: releases up to v1.145.0 advertised both
// as required, and cached tool lists still hold them (#2216).
type Features struct {
	SemanticEnrichment bool                `json:"semantic_enrichment"`
	QueryEnrichment    bool                `json:"query_enrichment"`
	StorageEnrichment  bool                `json:"storage_enrichment"`
	AuditLogging       bool                `json:"audit_logging"`
	KnowledgeCapture   bool                `json:"knowledge_capture"`
	KnowledgeApply     *KnowledgeApplyInfo `json:"knowledge_apply,omitempty"`
	ManagedResources   bool                `json:"managed_resources"`
}

// KnowledgeApplyInfo provides information about the knowledge apply feature.
type KnowledgeApplyInfo struct {
	Enabled     bool             `json:"enabled"`
	ReviewQueue *ReviewQueueInfo `json:"review_queue,omitempty"`
}

// ReviewQueueInfo is the pending-review summary platform_info reports, aliased
// so a library consumer can name the type KnowledgeApplyInfo carries.
type ReviewQueueInfo = knowledgelayer.ReviewQueueInfo

// Tool names whose platform_info feature flags are gated by persona access, so a
// persona that cannot reach the tool is not told the capability exists (#686).
const (
	toolMemoryCapture  = "memory_capture"
	toolApplyKnowledge = "apply_knowledge"
)

// buildFeatures constructs the Features struct from platform config, gating the
// knowledge feature flags to the tools the caller's persona can actually reach
// (accessibleTools) so the orientation never advertises a lifecycle the caller
// cannot drive.
func (p *Platform) buildFeatures(ctx context.Context, accessibleTools []string) Features {
	canReach := func(tool string) bool { return slices.Contains(accessibleTools, tool) }
	// Enrichment is reported on only when both its flag is enabled (default-on)
	// AND the provider that performs it is configured. Reporting it on without a
	// provider would mislead an agent into expecting context the platform cannot
	// produce. Trino enrichment draws on the semantic provider.
	f := Features{
		SemanticEnrichment: p.semanticProvider != nil && p.config.Enrichment.IsTrinoSemanticEnrichmentEnabled(),
		AuditLogging:       !isExplicitlyDisabled(p.config.Audit.Enabled),
		KnowledgeCapture:   canReach(toolMemoryCapture) && !isExplicitlyDisabled(p.config.Knowledge.Enabled),
		ManagedResources:   p.resources.Store() != nil,
	}

	if p.config.Knowledge.Apply.IsEnabled() && canReach(toolApplyKnowledge) {
		f.KnowledgeApply = &KnowledgeApplyInfo{
			Enabled:     true,
			ReviewQueue: p.knowledge.PendingReviewSummary(ctx),
		}
	}

	return f
}

// resolveCallerPersona returns a PersonaInfo for the calling user.
// It reads the persona name from PlatformContext (set by auth middleware) and
// looks it up in the registry. Returns nil when the caller's roles mapped to no
// persona, which platform_info reports as no persona rather than substituting
// one the caller was never granted.
func (p *Platform) resolveCallerPersona(ctx context.Context) *PersonaInfo {
	name := ""
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		name = pc.PersonaName
	}
	if name == "" {
		return nil
	}
	pers, ok := p.personaRegistry.Get(name)
	if !ok {
		return nil
	}
	return &PersonaInfo{
		Name:        pers.Name,
		DisplayName: pers.DisplayName,
		Description: pers.Description,
	}
}

// platformInfoInput is empty since this tool has no parameters.
type platformInfoInput struct{}

// platformInfoTitle is the fallback display name when server.name is the
// default mcp-data-platform identifier.
const platformInfoTitle = "Platform Info"

// registerInfoTool registers the platform_info tool with the MCP server.
func (p *Platform) registerInfoTool() {
	toolkit.AddTool(p.mcpServer, &mcp.Tool{
		Name:         defaultInitTool,
		Title:        instructions.InfoToolTitle(p.config.Server.Name, defaultServerName, platformInfoTitle),
		Description:  instructions.InfoToolDescription(p.config.Server.Name, defaultServerName, p.config.Server.Tags),
		OutputSchema: infoOutputSchema,
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ platformInfoInput) (*mcp.CallToolResult, any, error) {
		return p.handleInfo(ctx, req)
	})
}

// collectToolkits returns the list of enabled toolkit names and any
// operator-provided descriptions extracted from the toolkit config map.
func (p *Platform) collectToolkits() (names []string, descriptions map[string]string) {
	for kind, cfg := range p.config.Toolkits {
		names = append(names, kind)
		m, ok := cfg.(map[string]any)
		if !ok {
			continue
		}
		desc, ok := m["description"].(string)
		if !ok || desc == "" {
			continue
		}
		if descriptions == nil {
			descriptions = make(map[string]string)
		}
		descriptions[kind] = desc
	}
	return names, descriptions
}

// handleInfo handles the platform_info tool call.
func (p *Platform) handleInfo(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, any, error) {
	toolkits, toolkitDescriptions := p.collectToolkits()

	// Prepend "platform" — always-present toolkit for platform_info, list_connections, etc.
	toolkits = append([]string{kindPlatform}, toolkits...)
	if toolkitDescriptions == nil {
		toolkitDescriptions = make(map[string]string)
	}
	if toolkitDescriptions[kindPlatform] == "" {
		toolkitDescriptions[kindPlatform] = "Core platform tools: deployment info, connection listing, and resource access."
	}

	// Resolve the caller's persona: prefer the one set by auth middleware,
	// fall back to the configured default.
	persona := p.resolveCallerPersona(ctx)

	// Apply the persona description override; the persona's agent-instruction
	// tuning is applied to the admin layer inside ComposeForCaller below.
	description := p.config.ServerDescription(ctx)
	var caller *personapkg.Persona
	if persona != nil {
		if full, ok := p.personaRegistry.Get(persona.Name); ok {
			caller = full
			description = full.ApplyDescription(description)
		}
	}

	// The tools this caller's persona may reach gate the instruction baseline, the
	// resources note, and the knowledge feature flags, so a persona is never told
	// about a capability it cannot drive.
	// Every registered tool, the platform's own included: gating on the toolkit
	// registry alone withholds the baseline's prompt and script guidance from
	// every caller, because those tools are registered outside it (#1586).
	registeredTools := RegisteredToolNames(p.toolkitRegistry.AllTools(), p.PlatformTools())
	accessibleTools := instructions.AccessibleTools(registeredTools, caller, p.personaRegistry)

	// Compose the full instruction stack: the platform baseline (gated to the
	// tools this caller may reach) beneath the admin business context, with the
	// resources positioning and operating rule appended as a runtime note when
	// managed resources exist.
	var notes []string
	if p.resources.Store() != nil {
		notes = append(notes, instructions.ResourcesNote(accessibleTools))
	}
	// Name the boundary this caller can actually reach (#1640): the gated tools
	// the configured set names, and the connection kinds it gates wholesale. A
	// caller that reaches neither gets no note, since there is nothing to say
	// about an argument none of its tools takes.
	if gated, kinds := toolargs.GatedPurposeTools(p.config.Purpose, p.toolkitRegistry, accessibleTools); len(gated)+len(kinds) > 0 {
		notes = append(notes, instructions.PurposeNote(p.config.Purpose.IsRequired(), gated, kinds))
	}
	if note := instructions.ConnectionKindsNote(p.connectionKinds(accessibleTools)); note != "" {
		notes = append(notes, note)
	}
	digest := p.portalStore.Notices().Build(ctx, middleware.GetPlatformContext(ctx))
	feedbackCount, shareCount, automationCount := digest.Counts()
	waiting, waitingTotal := digest.Waiting()
	notes = append(notes, instructions.NoticesNote(accessibleTools, feedbackCount, shareCount, automationCount),
		instructions.WaitingNote(waitingTotal), instructions.ChatsNote(accessibleTools, digest.Chats()), instructions.CallerNote(ctx, caller))
	agentInstructions := instructions.ComposeForCaller(
		p.config.ServerAgentInstructions(ctx),
		registeredTools,
		caller,
		p.personaRegistry,
		notes...,
	)

	// Mint an explicit session handle (#792). platform_info is the only tool
	// that mints; every other tool requires the returned session_id, which
	// makes platform_info structurally unskippable and gives every downstream
	// consumer (gates, provenance, audit) a deliberate session key.
	sessionID, sessionExpiresAt := p.mintSessionHandle(ctx, personaName(persona))
	if sessionID != "" {
		agentInstructions = sessionThreadingInstruction(sessionID) + agentInstructions
	}

	reg := defaultRegistry()
	failing, failingTotal := digest.Failing()
	info := Info{
		Name:                    p.config.Server.Name,
		Version:                 p.config.Server.Version,
		Description:             description,
		Tags:                    p.config.Server.Tags,
		SessionID:               sessionID,
		SessionExpiresAt:        sessionExpiresAt,
		ProtocolVersion:         mcpcontext.ProtocolVersion(req),
		AgentInstructions:       agentInstructions,
		Toolkits:                toolkits,
		ToolkitDescriptions:     toolkitDescriptions,
		PortalURL:               p.config.Portal.PublicBaseURL,
		Persona:                 persona,
		Notices:                 digest.Notices(),
		FailingAutomations:      failing,
		FailingAutomationsTotal: failingTotal,
		BackgroundExports:       digest.Exports(),
		WaitingOnYou:            waiting,
		WaitingOnYouTotal:       waitingTotal,
		ChatsWithNew:            digest.Chats(),
		Features:                p.buildFeatures(ctx, accessibleTools),
		Limits:                  p.buildLimits(accessibleTools),
		ConfigVersion: ConfigVersionInfo{
			APIVersion:        p.config.APIVersion,
			SupportedVersions: reg.ListSupported(),
			LatestVersion:     reg.Current(),
		},
	}

	data, err := wirejson.MarshalIndent(info, "", "  ")
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "Error: " + err.Error()},
			},
			IsError: true,
		}, nil, nil
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(data)},
		},
		StructuredContent: info,
		Meta:              infoTile(ctx, p, personaName(persona), digest.Sharers()),
	}, nil, nil
}

// infoTile is what the platform's tile shows beside the answer (#3539), nil
// where no tile is set up for it.
func infoTile(ctx context.Context, p *Platform, persona string, sharers []string) mcp.Meta {
	if p.mcpAppsRegistry == nil || p.mcpAppsRegistry.GetForTool(defaultInitTool) == nil {
		return nil
	}
	return tilefacts.Sources{
		Connections: connreach.New(connreach.Deps{Toolkits: p.toolkitRegistry, Personas: p.personaRegistry, Stored: StoredConnections(p)}),
		Prompts:     p.prompts.Store(),
		Help:        p.config.Portal.SupportContact,
		Names:       tilefacts.NamesIn(p.db),
	}.For(ctx, persona, sharers)
}

// personaName returns the persona's name, or "" when no persona applies.
func personaName(p *PersonaInfo) string {
	if p == nil {
		return ""
	}
	return p.Name
}

// sessionThreadingInstruction is the prominent header prepended to the composed
// agent instructions telling the model to thread the minted handle on every
// call. It is the model-facing complement to the machine-readable session_id
// field.
func sessionThreadingInstruction(sessionID string) string {
	return "SESSION HANDLE: This call issued you session_id \"" + sessionID + "\". " +
		"Pass it as the session_id argument on EVERY subsequent tool call. Tool calls " +
		"without it are refused (SESSION_REQUIRED). Do not call platform_info again unless " +
		"a call returns SESSION_EXPIRED.\n\n"
}

// mintSessionHandle creates an explicit session handle in the session store and
// returns it with its RFC3339 expiry. It returns empty strings (and mints
// nothing) when handles are disabled or no session store is configured, so the
// caller can omit the fields for a byte-identical legacy response.
func (p *Platform) mintSessionHandle(ctx context.Context, persona string) (id, expiresAt string) {
	store := p.sessions.SessionStore()
	if !p.config.Sessions.Handles.IsEnabled() || store == nil {
		return "", ""
	}
	userID := ""
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		userID = pc.UserID
	}
	sess, err := session.MintHandle(ctx, store, userID, persona, p.config.Sessions.Handles.HandleTTL())
	if err != nil {
		slog.ErrorContext(ctx, "platform_info: failed to mint session handle", "error", err)
		return "", ""
	}
	return sess.ID, sess.ExpiresAt.UTC().Format(time.RFC3339)
}
