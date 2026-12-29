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
// the source made for a form whose script they own. Inside an application a
// script holds one handler for each source and environment (#3255): setting
// one again for the same source and environment answers that one, and a
// handler named by id with another environment moves there unless one is
// there already. With no environment named, the one handler for the source
// is meant when there is exactly one, else the last environment's.
func (s *Service) setWebhook(ctx context.Context, req SetRequest) (map[string]any, error) {
	held, err := s.webhooksFor(ctx, req)
	if err != nil {
		return nil, err
	}
	at, err := heldWebhook(held, req)
	if err != nil {
		return nil, err
	}
	sc := req.Script
	if err := s.checkEnvironment(ctx, sc, req.Environment); err != nil {
		return nil, err
	}
	env, err := s.normalEnvironment(ctx, sc, req.Environment)
	if err != nil {
		return nil, err
	}
	if at >= 0 {
		return s.setNamedWebhook(ctx, req, held, held[at], env)
	}
	return s.addWebhook(ctx, req, held, env)
}

// addWebhook is handler_set naming no handler: the one the script holds for
// the source in env, on or off as req says or as it was, or a new one.
func (s *Service) addWebhook(ctx context.Context, req SetRequest, held []scriptevents.Handler, env string) (map[string]any, error) {
	sc := req.Script
	existing := webhookFor(held, req.EventSource, env, req.Environment != "")
	if existing != nil {
		env = existing.Environment
	}
	if err := s.checkEventRun(ctx, sc, env); err != nil {
		return nil, err
	}
	if existing == nil && len(held) >= MaxPerKind {
		return nil, fmt.Errorf("script %s already has %d webhook handlers, the most a script may hold: %w", sc.Name, len(held), ErrNotAllowed)
	}
	w, created, err := s.Webhooks.AddHandler(ctx, scriptevents.NewHandler{ScriptID: sc.ID, Source: req.EventSource, Environment: env, Actor: req.Email, Enabled: req.Enabled})
	if err != nil {
		return nil, storeErr(err)
	}
	message := fmt.Sprintf("%s already runs for source %s; the handler is %s.", sc.Name, w.Source, onOrOff(w.Enabled))
	if created {
		message = fmt.Sprintf("Each event source %s stores enqueues one run of %s, reading run.event.", w.Source, sc.Name) + offNote(w.Enabled)
	}
	message = strings.TrimSpace(message + " " + s.environmentNote(ctx, sc, w.Environment))
	return webhookOut(sc, w, message), nil
}

// setNamedWebhook is handler_set naming a handler by id: unchanged when it
// names no other environment, else the handler moves to env.
func (s *Service) setNamedWebhook(ctx context.Context, req SetRequest, held []scriptevents.Handler, w scriptevents.Handler, env string) (map[string]any, error) {
	sc := req.Script
	if req.Environment == "" || env == w.Environment {
		if err := s.checkEventRun(ctx, sc, w.Environment); err != nil {
			return nil, err
		}
		if req.Enabled != nil && *req.Enabled != w.Enabled {
			if err := s.Webhooks.EnableHandler(ctx, w.ID, *req.Enabled, req.Email); err != nil {
				return nil, storeOr(err)
			}
			w.Enabled = *req.Enabled
			return webhookOut(sc, w, fmt.Sprintf("Webhook handler %s is now %s.", w.ID, onOrOff(w.Enabled))), nil
		}
		return webhookOut(sc, w, fmt.Sprintf("Webhook handler %s already runs %s for source %s; nothing changed.",
			w.ID, sc.Name, w.Source)), nil
	}
	if err := s.checkEventRun(ctx, sc, env); err != nil {
		return nil, err
	}
	if other := webhookFor(held, w.Source, env, true); other != nil {
		return nil, takenError(req.Environment, w.Source)
	}
	if err := s.moveWebhook(ctx, &w, env, req); err != nil {
		return nil, err
	}
	message := fmt.Sprintf("Webhook handler %s now runs %s for source %s in %s.", w.ID, sc.Name, w.Source, req.Environment)
	return webhookOut(sc, w, strings.TrimSpace(message+" "+s.environmentNote(ctx, sc, w.Environment))), nil
}

// webhookFor is the handler in held for source in env, nil for none. When
// the request named no environment (named false), the one handler for the
// source is meant when there is exactly one.
func webhookFor(held []scriptevents.Handler, source, env string, named bool) *scriptevents.Handler {
	var only *scriptevents.Handler
	count := 0
	for i := range held {
		h := &held[i]
		if h.Source != source {
			continue
		}
		if h.Environment == env {
			return h
		}
		only = h
		count++
	}
	if !named && count == 1 {
		return only
	}
	return nil
}

// takenError refuses a handler moved onto an environment where the script
// already has one for the source.
func takenError(env, source string) error {
	return fmt.Errorf("the handler was not moved: %s already has a handler for %s. Delete or move that one first: %w",
		env, source, ErrInvalid)
}

// normalEnvironment is env as handlers keep it: the application's last
// environment, named, is "" (#3255), so its two spellings never make two
// handlers. Any other name is kept as written; one that cannot be read is an
// error, rather than a second handler for the last environment under its name.
func (s *Service) normalEnvironment(ctx context.Context, sc *script.Script, env string) (string, error) {
	if env == "" || s.Environments == nil {
		return env, nil
	}
	res, err := s.Environments.ForScript(ctx, sc.ID, env)
	if err != nil {
		return "", fmt.Errorf("reading environment %s: %w", env, err)
	}
	if res != nil && res.OK && res.Last {
		return "", nil
	}
	return env, nil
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

// heldWebhook is where in held the handler req names by id is, -1 when it
// names none. A handler req names that runs for another source is refused: a
// handler's source does not change.
func heldWebhook(held []scriptevents.Handler, req SetRequest) (int, error) {
	if req.Handler == "" {
		return -1, nil
	}
	for i := range held {
		h := &held[i]
		if h.ID != req.Handler {
			continue
		}
		if h.Source != req.EventSource {
			return -1, fmt.Errorf("webhook handler %s runs for %s, and a handler's source does not change: "+
				"add a handler for %s and delete this one: %w", h.ID, h.Source, req.EventSource, ErrInvalid)
		}
		return i, nil
	}
	return -1, nil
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
	SetHandlerEnvironment(ctx context.Context, id, env, actor string, enabled *bool) error
}

// moveWebhook points w at env, the environment req names (#2696), and turns it
// on or off when req says so, refused when the script already has a handler for w's source there
// (#3255).
func (s *Service) moveWebhook(ctx context.Context, w *scriptevents.Handler, env string, req SetRequest) error {
	we, ok := s.Webhooks.(webhookEnvironments)
	if !ok {
		return fmt.Errorf("this deployment's webhook handlers run in no environment: %w", ErrInvalid)
	}
	err := we.SetHandlerEnvironment(ctx, w.ID, env, req.Email, req.Enabled)
	if errors.Is(err, scriptevents.ErrHandlerTaken) {
		return takenError(req.Environment, w.Source)
	}
	if err != nil {
		return storeErr(err)
	}
	w.Environment = env
	if req.Enabled != nil {
		w.Enabled = *req.Enabled
	}
	return nil
}

func onOrOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// offNote is what an answer about a new handler adds when it was set turned off.
func offNote(on bool) string {
	if on {
		return ""
	}
	return " It is off, and starts nothing until it is turned on with handler_enable."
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
