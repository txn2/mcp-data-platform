package settingswire

import (
	"cmp"
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/admin/refusedapi/refusedlist"
	"github.com/txn2/mcp-data-platform/internal/admin/settingsections"
	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/maps"
	"github.com/txn2/mcp-data-platform/internal/platform/connalert"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcelimits"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbgdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/embedhosts"
	"github.com/txn2/mcp-data-platform/internal/portal/generalfeedback"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const admin = "/api/v1/admin/"

// telling are the sections about who is told what.
func (w *wire) telling() []settingsections.Section {
	nobody := notification.Routing{}.Normalized()
	noChanges, noFailures := apichange.Settings{Recipients: nobody}, scriptalert.Settings{Recipients: nobody}
	signedOut := connalert.DefaultSettings()
	signedOut.Recipients = nobody
	knowledge, approvals := reviewalert.KnowledgeTarget().DefaultSettings(), reviewalert.ApprovalsTarget().DefaultSettings()
	return []settingsections.Section{
		{ID: "email", Name: "Email", Key: smtp.SettingsSection, Path: admin + "settings/smtp", Facts: of(w.facts.Email), Attention: w.notSent},
		{ID: "channels", Name: "Channels", Key: "channel/", Path: admin + "notification-channels", Facts: of(w.channels)},
		{
			ID: "general-feedback", Name: "General feedback", Key: generalfeedback.SettingsSection, Path: admin + "settings/general-feedback",
			Alert: true, Usual: w.feedbackSeed(true), Builtin: w.feedbackSeed(false), Facts: of(w.facts.Posts), Attention: w.reachesNobody,
		},
		{
			ID: "platform-feedback", Name: "Platform feedback", Key: platformfeedback.SectionName, Path: admin + "settings/platform-feedback",
			Alert: true, Usual: platformfeedback.DefaultSettings(), Builtin: platformfeedback.DefaultSettings(), Facts: of(w.facts.Reports),
		},
		{
			ID: "api-changes", Name: "API changes", Key: apichange.SettingsSection, Path: admin + "settings/api-changes",
			Alert: true, Usual: noChanges, Builtin: noChanges, Facts: of(w.facts.Catalogs),
		},
		{
			ID: "application-databases", Name: "Application databases", Key: appdbwatch.SettingsSection, Path: admin + "appdb-health/settings",
			Alert: true, Usual: appdbwatch.Defaults(), Builtin: appdbwatch.Defaults(), Facts: of(w.databases),
		},
		{
			ID: "approvals-queue", Name: "Approvals", Key: "approval_queue_alert", Path: admin + "settings/approval-queue-alert",
			Alert: true, Usual: approvals, Builtin: approvals, Facts: of(w.facts.Approvals),
		},
		{
			ID: "connection-revocations", Name: "Connection sign-in", Key: connalert.SettingsSection, Path: admin + "settings/connection-alert",
			Alert: true, Usual: signedOut, Builtin: signedOut, Facts: of(w.facts.SignedOut), AlsoTold: "the person who signed in to the connection",
		},
		{
			ID: "knowledge-review", Name: "Knowledge review", Key: "review_queue_alert", Path: admin + "settings/review-queue-alert",
			Alert: true, Usual: knowledge, Builtin: knowledge, Facts: w.insights(),
		},
		{
			ID: "run-failures", Name: "Failed runs", Key: scriptalert.SettingsSection, Path: admin + "settings/script-run-alert",
			Alert: true, Usual: noFailures, Builtin: noFailures, Facts: of(w.facts.Failures), AlsoTold: "the owner of the automation",
		},
		{
			ID: "storage", Name: "Storage", Key: storagecap.SettingsSection, Path: admin + "settings/storage",
			Alert: true, Usual: storagecap.Defaults(), Builtin: storagecap.Defaults(), Facts: of(w.storage),
		},
		{
			ID: "webhooks", Name: "Webhooks", Key: whalert.SettingsSection, Path: admin + "settings/webhook-alert",
			Alert: true, Usual: whalert.Defaults(), Builtin: whalert.Defaults(), Facts: of(w.webhooks),
		},
	}
}

// deployment are the sections about what the platform serves.
func (w *wire) deployment() []settingsections.Section {
	cfg := w.p.Config()
	return []settingsections.Section{
		{
			ID: "maps", Name: "Maps", Key: maps.SettingsSection, Path: admin + "settings/maps",
			Usual: maps.DefaultSettings(), Builtin: maps.DefaultSettings(), Attention: w.notFetched,
		},
		{
			ID: "sites", Name: "Sites", Key: siteconfig.SettingsSection, Path: admin + "settings/sites",
			Usual: cfg.Sites.Settings(), Builtin: siteconfig.Config{}.Settings(), Facts: of(w.facts.Sites), Attention: w.cleanup,
		},
		{
			ID: "embed-hosts", Name: "Embedded content", Key: embedhosts.SettingsSection, Path: admin + "settings/embed-hosts",
			Usual: embedhosts.Settings{Hosts: cfg.Portal.Embeds.Configured()}, Builtin: embedhosts.Settings{Hosts: embedhosts.Defaults()},
			Facts: w.embeds(),
		},
		{ID: "attributes", Name: "Attributes", Key: "attribute_group/", Except: "attribute_group/log/", Path: admin + "attribute-groups"},
		{ID: "logs", Name: "Logs", Key: "attribute_group/log/", Path: admin + "logs"},
		{
			ID: "resources", Name: "Resources", Key: resourcelimits.Section, Path: admin + "settings/resources",
			Usual: cfg.Resources.Managed.Limits().Settings(), Builtin: resourcelimits.Config{}.Settings(),
		},
		{ID: "bot-checks", Name: "Bot protection", Key: "bot_check/", Path: admin + "bot-checks", Facts: of(w.facts.BotChecks)},
		{ID: "integrations", Name: "Integrations", Key: "integration/", Path: admin + "integrations", Attention: w.runFailed},
		{ID: "references", Name: "Link format", Fixed: true, Facts: of(w.references)},
		{
			ID: "file-scanner", Name: "Virus scanner", Key: filescan.SettingsSection, Path: admin + "settings/file-scan",
			Usual: cfg.FileScan.Settings(), Builtin: filescan.Config{}.Settings(), Facts: of(w.facts.Scanning),
		},
		{
			ID: "refused-addresses", Name: "Blocked addresses", Fixed: true,
			Facts: func(context.Context) (any, error) { return refusedlist.Now(), nil },
		},
	}
}

// access are the sections about what people may do.
func (w *wire) access() []settingsections.Section {
	combine := func(mode string) any { return map[string]string{"combine": cmp.Or(mode, persona.CombinePriority)} }
	drafts := scriptbgdraft.Limits{Personas: []scriptbgdraft.PersonaLimit{}}
	return []settingsections.Section{
		{
			ID: "personas", Name: "Personas", Key: "personas", Path: admin + "settings/personas",
			Usual: combine(w.p.Config().Personas.Combine), Builtin: combine(""),
		},
		{
			ID: "access-requests", Name: "Access requests", Key: accessreq.SettingsSection, Path: admin + "settings/access-requests",
			Usual: accessreq.Defaults(), Builtin: accessreq.Defaults(), Facts: of(w.accessRequests),
		},
		{
			ID: "draft-limits", Name: "Draft limits", Key: scriptbgdraft.SettingsSection, Path: admin + "settings/draft-limits",
			Usual: drafts, Builtin: drafts,
		},
	}
}

// References is the word every reference starts with.
type References struct {
	Scheme string `json:"scheme" example:"mcp"`
	// Canonical is the word that always works too.
	Canonical string `json:"canonical" example:"mcp"`
}

func (*wire) references(context.Context) (References, error) {
	return References{Scheme: refscheme.Scheme(), Canonical: refscheme.Canonical}, nil
}

// insights reads the suggestions, nil where none are kept.
func (w *wire) insights() func(context.Context) (any, error) {
	store := w.p.KnowledgeInsightStore()
	if store == nil {
		return nil
	}
	return func(ctx context.Context) (any, error) {
		q, err := w.facts.Knowledge(ctx, store)
		if err != nil {
			return nil, fmt.Errorf("the suggestions: %w", err)
		}
		return q, nil
	}
}
