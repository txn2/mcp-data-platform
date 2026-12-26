package promptedit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// What a change of several prompts does.
const (
	ActionOwner      = "owner"
	ActionPeople     = "people"
	ActionCollection = "collection"
	ActionOff        = "off"
	ActionOn         = "on"
	ActionOutdated   = "outdated"
	ActionReplace    = "replace"
	ActionAgain      = "again"
	ActionApprove    = "approve"
	ActionDelete     = "delete"
)

// Args are what an action needs.
type Args struct {
	// Owner is the new owner, for owner, and KeepAccess shares the personal
	// prompts among them with the owner they had.
	Owner      string `json:"owner,omitempty" example:"lena@example.com"`
	KeepAccess bool   `json:"keep_access,omitempty"`
	// Scope and Personas are who can use them, for people.
	Scope    string   `json:"scope,omitempty" enums:"personal,persona,global" example:"persona"`
	Personas []string `json:"personas,omitempty" example:"store-managers"`
	// CollectionID is where they go, for collection; empty is out of one.
	CollectionID string `json:"collection_id,omitempty" example:"3f0c9e52-7a55-4f1c-b5a0-0d1a3f1f7e21"`
	// By is the prompt that takes their place, for replace.
	By string `json:"by,omitempty" example:"0b7c4f3e-6f57-4f0e-9f4e-2f1f3c9d7a11"`
	// Versions is the base_version of each prompt as the person read it, by its
	// id. What puts a text in use, or gives it to others, needs it: approve,
	// again, and people for a personal prompt.
	Versions map[string]string `json:"versions,omitempty"`
}

// Changed is what became of each prompt.
type Changed struct {
	bulkroute.Result
	// Undo takes back what was applied, absent where that cannot be done.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// atOnce bounds how many prompts one change works on beside each other.
const atOnce = 8

// changer is one action with its checked arguments. An error refuses the prompt
// it was asked for.
type changer struct {
	// member is an action a person may do to their own prompts.
	member bool
	change func(ctx context.Context, before, after *prompt.Prompt) error
	args   Args
	// versions is what the person read, by the ids as they are compared, and
	// alone a change of one prompt.
	versions map[string]string
	alone    bool
}

// Change carries an action out on each prompt of ids. When only one is changed
// and it is not as the person read it, the error is the refusal of basedon.
func (s *Service) Change(ctx context.Context, a Actor, action string, ids []string, args Args) (*Changed, error) {
	ids = distinct(ids)
	if len(ids) == 0 || len(ids) > bulkroute.MaxItems {
		return nil, refuse(http.StatusBadRequest, "ids", "Select between 1 and %d prompts.", bulkroute.MaxItems)
	}
	c, err := s.changer(ctx, a, action, args, len(ids) == 1)
	if err != nil {
		return nil, err
	}
	c.alone, c.versions = len(ids) == 1, byComparedID(args.Versions)
	reasons, before := make([]string, len(ids)), make([]*state, len(ids))
	var g errgroup.Group
	g.SetLimit(atOnce)
	for i, id := range ids {
		g.Go(func() (err error) {
			before[i], reasons[i], err = s.one(ctx, a, action, id, c)
			return err
		})
	}
	failure := g.Wait()
	out := &Changed{Action: action, Requested: len(ids), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	var kept []state
	for i, id := range ids {
		switch {
		case reasons[i] != "":
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: reasons[i]})
		case before[i] != nil:
			out.Applied = append(out.Applied, id)
			kept = append(kept, *before[i])
		}
	}
	if failure != nil && len(out.Applied) == 0 {
		return nil, fmt.Errorf("changing prompts: %w", failure)
	}
	out.Undo = s.keep(ctx, a, action, kept)
	return out, nil
}

func byComparedID(versions map[string]string) map[string]string {
	out := make(map[string]string, len(versions))
	for id, version := range versions {
		out[strings.ToLower(strings.TrimSpace(id))] = version
	}
	return out
}

func distinct(ids []string) []string {
	out, seen := make([]string, 0, len(ids)), map[string]bool{}
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// one changes the prompt id. A refusal becomes its reason; what the database
// failed at does too, so the others are told what happened to them.
func (s *Service) one(ctx context.Context, a Actor, action, id string, c *changer) (was *state, reason string, err error) {
	was, err = s.apply(ctx, a, action, id, c)
	if err == nil {
		return was, "", nil
	}
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		if refused.Status == http.StatusNotFound {
			return nil, bulkroute.ReasonHidden, nil
		}
		return nil, refused.Msg, nil
	}
	if msg := notAsRead(err); msg != "" {
		if c.alone {
			return nil, "", err
		}
		return nil, msg, nil
	}
	slog.ErrorContext(ctx, "changing a prompt failed", "action", logsan.SanitizeForLog(action), "prompt", logsan.SanitizeForLog(id), "error", logsan.SanitizeForLog(err.Error()))
	return nil, "The change could not be saved. Try again.", err
}

// notAsRead is the reason of a prompt that was changed since it was read, or
// that the person does not say they read; "" for any other error.
func notAsRead(err error) string {
	if stale, ok := errors.AsType[*basedon.StaleError](err); ok {
		if stale.By == "" {
			return "The prompt has been changed since you opened it. Reload and review it first."
		}
		return stale.By + " has changed the prompt since you opened it. Reload and review it first."
	}
	if _, ok := errors.AsType[*basedon.NewerError](err); ok {
		return "Review it first."
	}
	return ""
}

// tries is how often a change is made again on what somebody saved meanwhile.
const tries = 3

// again makes a change that reads a prompt and writes it whole. The write is
// refused when somebody else saved in between, so that theirs is not lost. The
// change is then made on what they saved, unless the person named the version
// it is for.
func again[T any](ctx context.Context, change func() (T, error)) (out T, err error) {
	_, named := basedon.Version(ctx)
	for range tries {
		out, err = change()
		if _, stale := errors.AsType[*basedon.StaleError](err); !stale || named {
			break
		}
	}
	return out, err
}

// asRead is ctx for the write of a change, which is refused when the prompt is
// no longer before. A change that approves a prompt, or gives it to others, is
// only made for somebody who names the version they read.
func asRead(ctx context.Context, before, after *prompt.Prompt) (context.Context, error) {
	if _, named := basedon.Version(ctx); named {
		return ctx, nil
	}
	toOthers := before.Scope == prompt.ScopePersonal && after.Scope != prompt.ScopePersonal
	if toOthers || before.Status != prompt.StatusApproved && after.Status == prompt.StatusApproved {
		return nil, prompt.Unread(before)
	}
	return basedon.With(ctx, before.BaseVersion()), nil
}

func (s *Service) apply(ctx context.Context, a Actor, action, id string, c *changer) (*state, error) {
	if version, ok := c.versions[id]; ok {
		ctx = basedon.With(ctx, version)
	}
	return again(ctx, func() (*state, error) { return s.applyOnce(ctx, a, action, id, c) })
}

func (s *Service) applyOnce(ctx context.Context, a Actor, action, id string, c *changer) (*state, error) {
	before, err := s.changeable(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if action == ActionDelete {
		if err := s.Store.DeleteByID(ctx, id); err != nil {
			return nil, fmt.Errorf("deleting the prompt: %w", err)
		}
		s.serve(before, nil)
		return &state{}, nil
	}
	after := *before
	if err := c.change(ctx, before, &after); err != nil {
		return nil, err
	}
	write, err := asRead(ctx, before, &after)
	if err != nil {
		return nil, err
	}
	was := stateOf(before)
	if was.ShareID, err = s.keepAccess(ctx, a, c.args.KeepAccess, before, &after); err != nil {
		return nil, err
	}
	if err := s.Store.Update(write, &after); err != nil {
		s.unshare(ctx, was.ShareID)
		return nil, failed(err, "changing the prompt")
	}
	was.After = after.UpdatedAt
	now, err := s.fresh(ctx, id)
	if err != nil {
		return nil, err
	}
	s.serve(before, now)
	return was, nil
}

// changer checks the arguments of an action, once for all prompts.
func (s *Service) changer(ctx context.Context, a Actor, action string, args Args, alone bool) (*changer, error) {
	c, err := s.action(ctx, a, action, args, alone)
	if err != nil {
		return nil, err
	}
	if !a.Admin && !c.member {
		return nil, refuse(http.StatusForbidden, "", "Only an administrator can do this.")
	}
	return c, nil
}

func (s *Service) action(ctx context.Context, a Actor, action string, args Args, alone bool) (*changer, error) {
	c := &changer{args: args}
	var err error
	switch action {
	case ActionCollection:
		c.member = true
		err = s.collectionThere(ctx, &args.CollectionID)
		c.change = toCollection(args.CollectionID)
	case ActionOwner:
		var owner string
		owner, err = s.person(ctx, "owner", args.Owner)
		c.change = s.toOwner(a, owner)
	case ActionPeople:
		err = s.checkPeople(args)
		c.change = s.toPeople(a, args, alone)
	case ActionReplace:
		if args.By == "" {
			err = refuse(http.StatusBadRequest, "by", "Select a prompt.")
		}
		c.change = s.replacedBy(args.By)
	case ActionDelete:
		c.member = true
	default:
		if c.change = s.simple(a, action); c.change == nil {
			err = refuse(http.StatusBadRequest, "action", "The action “%s” does not exist.", action)
		}
	}
	return c, err
}

// simple is the actions without arguments, nil for one that does not exist.
func (*Service) simple(a Actor, action string) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	switch action {
	case ActionOff, ActionOn:
		on := action == ActionOn
		return func(_ context.Context, before, after *prompt.Prompt) error {
			if after.Enabled = on; before.Enabled == on {
				return refuse(http.StatusConflict, "", "It is already %s.", action)
			}
			return nil
		}
	case ActionOutdated:
		return a.to(prompt.StatusDeprecated, prompt.StatusApproved)
	case ActionAgain:
		return a.to(prompt.StatusApproved, prompt.StatusDeprecated, prompt.StatusSuperseded)
	case ActionApprove:
		approve := a.to(prompt.StatusApproved, prompt.StatusDraft)
		return func(ctx context.Context, before, after *prompt.Prompt) error {
			if before.ReviewRequested {
				return refuse(http.StatusConflict, "", "It has a pending request. Review the request first.")
			}
			return approve(ctx, before, after)
		}
	}
	return nil
}

// to changes the status of a prompt that has one of from.
func (a Actor) to(status string, from ...string) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	return func(_ context.Context, before, after *prompt.Prompt) error {
		if !slices.Contains(from, before.Status) {
			return refuse(http.StatusConflict, "", "It is %s.", statusWord(before.Status))
		}
		return failedTransition(after.ApplyStatusTransition(status, "", a.Email, true, now()))
	}
}

func failedTransition(err error) error {
	if err == nil {
		return nil
	}
	return refuse(http.StatusConflict, "", "%s", err.Error())
}

func statusWord(status string) string {
	switch status {
	case prompt.StatusApproved:
		return "already approved"
	case prompt.StatusDeprecated:
		return "outdated"
	case prompt.StatusSuperseded:
		return "replaced"
	}
	return "a draft"
}

func toCollection(id string) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	return func(_ context.Context, before, after *prompt.Prompt) error {
		if after.CollectionID = id; before.CollectionID == id {
			if id == "" {
				return refuse(http.StatusConflict, "", "It is not in a collection.")
			}
			return refuse(http.StatusConflict, "", "It is already in this collection.")
		}
		return nil
	}
}

func (s *Service) toOwner(a Actor, owner string) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	return func(ctx context.Context, before, after *prompt.Prompt) error {
		if strings.EqualFold(before.OwnerEmail, owner) {
			return refuse(http.StatusConflict, "", "This person is already the owner.")
		}
		if after.OwnerEmail = owner; after.Scope != prompt.ScopePersonal {
			return nil
		}
		reason, err := s.Available(ctx, a, after)
		if err == nil && reason != "" {
			err = refuse(http.StatusConflict, "owner", "This person already has a prompt with the same name. Rename one of them first.")
		}
		return err
	}
}

func (s *Service) checkPeople(args Args) error {
	if prompt.ValidateScope(args.Scope) != nil {
		return refuse(http.StatusBadRequest, "scope", "Select who can use the prompts.")
	}
	if args.Scope == prompt.ScopePersona {
		return s.checkPersonas("personas", args.Personas)
	}
	return nil
}

func (s *Service) toPeople(a Actor, args Args, alone bool) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	return func(ctx context.Context, before, after *prompt.Prompt) error {
		after.Scope, after.Personas = args.Scope, []string{}
		if args.Scope == prompt.ScopePersona {
			after.Personas = args.Personas
		}
		if before.Scope == after.Scope && sameSet(before.Personas, after.Personas) {
			return refuse(http.StatusConflict, "", "It is already available to these people.")
		}
		if after.Scope != prompt.ScopePersonal && before.Status == prompt.StatusDraft && !alone {
			return refuse(http.StatusConflict, "", "It is a draft. Review it first.")
		}
		if after.Scope != prompt.ScopePersonal && before.Scope == prompt.ScopePersonal && !alone {
			return refuse(http.StatusConflict, "", "Only the owner has access. Review it first.")
		}
		return s.placed(ctx, a, before, after)
	}
}

func (s *Service) replacedBy(by string) func(context.Context, *prompt.Prompt, *prompt.Prompt) error {
	return func(ctx context.Context, before, after *prompt.Prompt) error {
		if err := after.ApplyStatusTransition(prompt.StatusSuperseded, by, "", true, now()); err != nil {
			return failedTransition(err)
		}
		if before.Status == prompt.StatusSuperseded {
			return refuse(http.StatusConflict, "", "It has been replaced.")
		}
		err := prompt.LinkSuccessor(ctx, s.Store, before, after)
		if errors.Is(err, prompt.ErrNoSuccessor) {
			return refuse(http.StatusBadRequest, "by", "%s", strings.TrimSuffix(err.Error(), ": "+prompt.ErrNoSuccessor.Error()))
		}
		if err != nil {
			return fmt.Errorf("reading the replacing prompt: %w", err)
		}
		after.RejectPromotion()
		return nil
	}
}

// newShare is a share of a prompt with one person who only reads it.
func newShare(promptID, with, by string) (*portaldomain.Share, error) {
	share, err := portaldomain.BuildShare(portaldomain.ShareTarget{PromptID: promptID}, by, portaldomain.ShareSpec{RecipientEmail: with})
	if err != nil {
		return nil, fmt.Errorf("sharing the prompt: %w", err)
	}
	return &share, nil
}
