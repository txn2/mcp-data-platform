package scripthandler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/sourcerule"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// setWebhook runs the script for a webhook source: each event the source
// stores enqueues one run. Naming a source is reading every event it stores,
// so the source rule decides: an administrator any source, anyone else only
// the source made for a form whose script they own. Adding a handler for a
// source the script already runs for turns that handler on; naming the
// handler changes nothing, since its source does not change and turning it on
// is handler_enable's.
func (s *Service) setWebhook(ctx context.Context, req SetRequest) (map[string]any, error) {
	held, err := s.webhooksFor(ctx, req)
	if err != nil {
		return nil, err
	}
	existing, err := heldWebhook(held, req)
	if err != nil {
		return nil, err
	}
	sc := req.Script
	if err := s.checkEnvironment(ctx, sc, req.Environment); err != nil {
		return nil, err
	}
	if err := s.checkEventRun(ctx, sc, webhookEnvironment(existing, req)); err != nil {
		return nil, err
	}
	if existing != nil && req.Handler != "" && (req.Environment == "" || req.Environment == existing.Environment) {
		return webhookOut(sc, *existing, fmt.Sprintf("Webhook handler %s already runs %s for source %s; nothing changed.",
			existing.ID, sc.Name, existing.Source)), nil
	}
	if existing == nil && len(held) >= MaxPerKind {
		return nil, fmt.Errorf("script %s already has %d webhook handlers, the most a script may hold: %w", sc.Name, len(held), ErrNotAllowed)
	}
	w, created, err := s.Webhooks.AddHandler(ctx, sc.ID, req.EventSource, req.Email)
	if err != nil {
		return nil, storeErr(err)
	}
	if err := s.setWebhookEnvironment(ctx, &w, req); err != nil {
		return nil, err
	}
	message := fmt.Sprintf("%s already runs for source %s; the handler is on.", sc.Name, w.Source)
	if created {
		message = fmt.Sprintf("Each event source %s stores enqueues one run of %s, reading run.event.", w.Source, sc.Name)
	}
	message = strings.TrimSpace(message + " " + s.environmentNote(ctx, sc, w.Environment))
	return webhookOut(sc, w, message), nil
}

// webhookEnvironment is the environment the handler req sets runs in: the one
// it names, else the one the handler already has.
func webhookEnvironment(existing *scriptevents.Handler, req SetRequest) string {
	if req.Environment == "" && existing != nil {
		return existing.Environment
	}
	return req.Environment
}

// checkEventRun refuses a webhook handler no event could start a run for
// (#3193), in the words the handler would keep after the first one: the
// script may not run, or it has a parameter an event gives no value. An
// environment with no release that holds the script refuses nothing, because
// a release can reach it later; the handler says so until then.
func (s *Service) checkEventRun(ctx context.Context, sc *script.Script, env string) error {
	if err := script.RefuseRun(sc); err != nil {
		return invalid(err)
	}
	if s.Saved == nil {
		return nil
	}
	version, err := schedulefire.Version(ctx, s.Environments, sc, env)
	if unreleased(err) {
		return nil
	}
	if err == nil {
		_, _, err = s.events().At(ctx, sc, version)
	}
	switch {
	case err == nil:
		return nil
	case schedulefire.Refused(err) != nil:
		return invalid(err)
	}
	return storeErr(err)
}

// unreleased reports whether an environment has no release that holds the
// script, rather than one that could not be read.
func unreleased(err error) bool { return schedulefire.Refused(err) != nil }

// events resolves what an event run executes, as the enqueuer does.
func (s *Service) events() scriptevents.Reader {
	return scriptevents.Reader{Environments: s.Environments, Saved: s.Saved}
}

// withEvent adds to a webhook handler's fields what its next event does.
func (s *Service) withEvent(ctx context.Context, out map[string]any, sc *script.Script, env string) map[string]any {
	if s.Saved == nil {
		return s.withRun(ctx, out, sc, env)
	}
	v, _, err := s.events().Resolve(ctx, sc, env)
	if err != nil {
		return withOutcome(ctx, out, 0, err)
	}
	return withOutcome(ctx, out, v.Version, nil)
}

// webhooksFor is the webhook handlers req's script holds, once the caller
// may run it for req's source.
func (s *Service) webhooksFor(ctx context.Context, req SetRequest) ([]scriptevents.Handler, error) {
	if s.Webhooks == nil || s.Sources == nil {
		return nil, errNoSources
	}
	if err := s.checkSource(ctx, req.EventSource, req.Caller); err != nil {
		return nil, err
	}
	held, err := s.Webhooks.Handlers(ctx, scriptevents.HandlerFilter{ScriptIDs: []string{req.Script.ID}})
	if err != nil {
		return nil, storeErr(err)
	}
	return held, nil
}

// heldWebhook is the handler in held for req's source, nil for none. A
// handler req names that runs for another source is refused: a handler's
// source does not change.
func heldWebhook(held []scriptevents.Handler, req SetRequest) (*scriptevents.Handler, error) {
	var found *scriptevents.Handler
	for i := range held {
		h := &held[i]
		if h.ID == req.Handler && h.Source != req.EventSource {
			return nil, fmt.Errorf("webhook handler %s runs for %s, and a handler's source does not change: "+
				"add a handler for %s and delete this one: %w", h.ID, h.Source, req.EventSource, ErrInvalid)
		}
		if h.Source == req.EventSource {
			found = h
		}
	}
	return found, nil
}

// webhookOut is w as handler_set reports it, with the sentence saying what
// changed.
func webhookOut(sc *script.Script, w scriptevents.Handler, message string) map[string]any {
	out := webhookFields(sc, w)
	out["message"] = message
	return out
}

// webhookFields is one webhook handler as the commands report it. It holds
// the source's name only: a source's secrets are never read here.
func webhookFields(sc *script.Script, w scriptevents.Handler) map[string]any {
	out := map[string]any{
		fieldHandler: w.ID, fieldKind: KindWebhook, fieldName: sc.Name, "event_source": w.Source,
		fieldEnabled: w.Enabled, fieldCreatedBy: w.CreatedBy, "created_at": w.CreatedAt,
		"updated_by": w.UpdatedBy, "updated_at": w.UpdatedAt, fieldEnvironment: w.Environment,
	}
	if w.NotRun != nil {
		out["events_not_run"] = w.NotRun
	}
	return out
}

// webhookEnvironments sets the environment a webhook handler's runs execute
// in (scriptevents.PostgresStore).
type webhookEnvironments interface {
	SetHandlerEnvironment(ctx context.Context, id, env, actor string) error
}

// setWebhookEnvironment points w at the environment req names, when it
// names one other than w's (#2696).
func (s *Service) setWebhookEnvironment(ctx context.Context, w *scriptevents.Handler, req SetRequest) error {
	if req.Environment == "" || req.Environment == w.Environment {
		return nil
	}
	we, ok := s.Webhooks.(webhookEnvironments)
	if !ok {
		return fmt.Errorf("this deployment's webhook handlers run in no environment: %w", ErrInvalid)
	}
	if err := we.SetHandlerEnvironment(ctx, w.ID, req.Environment, req.Email); err != nil {
		return storeErr(err)
	}
	w.Environment = req.Environment
	return nil
}

// errNoSources is a deployment with no webhook sources.
var errNoSources = fmt.Errorf("this deployment has no webhook sources for a script to run for: %w", ErrInvalid)

// SourceRule is who may run a script for which webhook source
// (sourcerule.Rule).
type SourceRule interface {
	Check(ctx context.Context, source, callerEmail string, admin bool) error
}

// checkSource is the source rule's answer for the caller naming source: its
// refusal as the caller reads it, and a source it could not read as the
// store's failure, so no database text reaches the caller.
func (s *Service) checkSource(ctx context.Context, source string, c Caller) error {
	err := s.Sources.Check(ctx, source, c.Email, c.Admin)
	if err == nil || errors.Is(err, sourcerule.ErrSourceRefused) {
		return err
	}
	return storeErr(err)
}

// SourceLister lists the deployment's webhook sources (whsource.Store, read
// with no decryptor: only names and forms are read).
type SourceLister interface {
	List(ctx context.Context) ([]whsource.Source, error)
}

// SourceNames is the webhook sources the caller may run a script for: every
// one for an administrator, and anyone else the sources made for forms whose
// scripts they own.
func (s *Service) SourceNames(ctx context.Context, c Caller) ([]string, error) {
	out := []string{}
	if s.SourceList == nil {
		return out, nil
	}
	all, err := s.SourceList.List(ctx)
	if err != nil {
		return nil, storeErr(err)
	}
	for _, src := range all {
		if c.Admin {
			out = append(out, src.Name)
			continue
		}
		if !src.IsForm() || src.Config.Form == nil {
			continue
		}
		if sc, err := s.Scripts.GetByID(ctx, src.Config.Form.ScriptID); err == nil && sc != nil && sc.OwnedBy(c.Email) {
			out = append(out, src.Name)
		}
	}
	return out, nil
}
