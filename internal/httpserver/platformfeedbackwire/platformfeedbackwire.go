// Package platformfeedbackwire assembles platform feedback (#2820) from the
// platform: the settings section, the content secret check over the
// deployment's own secret values, the embedder that folds a repeat, and the
// notification channels a post is sent to. It binds the service to
// manage_feedback's action=report and mounts the admin routes.
package platformfeedbackwire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/platform/instructions"
	portaltoolkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// portalKind is the kind of the toolkit that registers manage_feedback.
const portalKind = "portal"

// Service builds platform feedback over the platform, nil without a database.
// notify may be nil, in which case a post is stored and sent nowhere.
func Service(p *platform.Platform, notify *notifydelivery.Handle) *platformfeedback.Service {
	if p.DB() == nil {
		return nil
	}
	d := platformfeedback.Deps{
		DB:       p.DB(),
		Section:  settingsjson.New[platformfeedback.Settings](p.DB(), platformfeedback.SectionName),
		Detector: secretscan.Detector{Known: KnownValues(p)},
		ServiceAccount: func(name string) bool {
			if reg := p.PersonaRegistry(); reg != nil {
				if per, ok := reg.Get(name); ok {
					return per.ServiceAccount
				}
			}
			return false
		},
		KnownPersona: func(name string) bool {
			reg := p.PersonaRegistry()
			if reg == nil {
				return false
			}
			_, ok := reg.Get(name)
			return ok
		},
		PortalURL: p.Config().Portal.PublicBaseURL,
	}
	if emb := p.EmbeddingProvider(); embedding.IsConfigured(emb) {
		d.Embed = emb.Embed
	}
	if notify != nil {
		d.Channels, d.Sender = notify.Channels(), notify.Enqueuer()
		if alerts := notify.AlertChannels(); alerts != nil {
			d.Tell = alerts.Tell
		}
	}
	return platformfeedback.New(d)
}

// KnownValues is the deployment's own secret values for one scan: every
// stored secret, and every connection configuration value the encryption
// layer seals at rest (fieldcrypt's key sets, the one list of what is a
// secret in a connection's configuration).
func KnownValues(p *platform.Platform) secretscan.Known {
	return func(ctx context.Context) ([]string, error) {
		values, err := secretstore.NewStore(p.DB(), p.RestEncryptor()).Values(ctx)
		if err != nil {
			return nil, err //nolint:wrapcheck // names the read
		}
		store := p.ConnectionStore()
		if store == nil {
			return values, nil
		}
		conns, err := store.List(ctx)
		if err != nil {
			return nil, err //nolint:wrapcheck // names the read
		}
		for _, c := range conns {
			values = append(values, sealedValues(c.Config)...)
		}
		return values, nil
	}
}

// sealedValues is a connection configuration's values under the keys the
// encryption layer seals, nested maps' inner values included.
func sealedValues(cfg map[string]any) []string {
	var out []string
	for _, k := range fieldcrypt.SensitiveConfigKeyList() {
		if s, ok := cfg[k].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	for _, k := range fieldcrypt.SensitiveNestedMapKeyList() {
		out = append(out, nestedValues(cfg[k])...)
	}
	return out
}

// nestedValues is a nested map's non-empty string values, as a configuration
// decoded from JSON or written in Go holds them.
func nestedValues(v any) []string {
	var out []string
	switch m := v.(type) {
	case map[string]any:
		for _, inner := range m {
			if s, ok := inner.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case map[string]string:
		for _, s := range m {
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// Bind hands the service to every portal toolkit, so manage_feedback's
// action=report posts to it, and installs the check every prompt to post is
// given under (#2885): the refusal sentences and pattern lines
// (internal/feedbackprompt) and the two-loops note a session starts with
// (pkg/platform/instructions), each only for a persona that may post now.
func Bind(p *platform.Platform, svc *platformfeedback.Service) {
	if svc == nil {
		return
	}
	told := func(ctx context.Context, name string) bool {
		return reachesFeedback(p.PersonaRegistry(), name) && svc.MayPost(ctx, name)
	}
	feedbackprompt.SetGate(told)
	instructions.SetCallerNote(func(ctx context.Context, name string) string {
		if told(ctx, name) {
			return instructions.TwoLoopsNote
		}
		return ""
	})
	if p.ToolkitRegistry() == nil {
		return
	}
	for _, tk := range p.ToolkitRegistry().GetByKind(portalKind) {
		if b, ok := tk.(interface {
			SetPlatformFeedback(portaltoolkit.PlatformFeedback)
		}); ok {
			b.SetPlatformFeedback(svc)
		}
	}
}

// reachesFeedback reports whether the persona's tool rules let it call
// manage_feedback, which every prompt to post names. With no registry no
// persona filtering is in effect; a name the registry does not know reaches
// nothing, as the tool filter fails closed.
func reachesFeedback(reg *persona.Registry, name string) bool {
	if reg == nil {
		return true
	}
	p, ok := reg.Get(name)
	if !ok {
		return false
	}
	return len(persona.NewToolFilter(reg).FilterTools(p, []string{feedbackTool})) == 1
}

// feedbackTool is the tool every prompt to post names.
const feedbackTool = "manage_feedback"

// Mount registers the admin routes behind adminWrap, when the admin API is on.
func Mount(mux *http.ServeMux, svc *platformfeedback.Service, adminWrap func(http.Handler) http.Handler, author func(*http.Request) string) {
	if svc == nil || adminWrap == nil {
		return
	}
	platformfeedback.Register(mux, adminWrap, svc, author)
}
