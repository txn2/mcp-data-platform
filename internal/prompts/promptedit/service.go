// Package promptedit writes prompts for the portal and its administration
// (#3428, #3429, #3451): a new prompt and a change to one with all it is made
// of in one request, a request to offer one to others and its answer, an
// earlier text used again, and a change to several prompts at once.
package promptedit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/prompt/attachserve"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Actor is who makes a change.
type Actor struct {
	UserID, Email string
	// Persona is their personas as resolved, joined when there are several.
	Persona string
	Admin   bool
	// Claims decide which files they may attach.
	Claims resource.Claims
}

// Store is the prompt store with its versions and requests.
type Store interface {
	prompt.Store
	prompt.VersionStore
	prompt.RequestStore
}

// Shares is the part of the share store a change of owner uses.
type Shares interface {
	Insert(ctx context.Context, share *portaldomain.Share) error
	Revoke(ctx context.Context, id string) error
}

// Registrar keeps the names of the prompts that are served.
type Registrar interface {
	RegisterRuntimePrompt(p *prompt.Prompt)
	UnregisterRuntimePrompt(name string)
}

// Service carries the changes out.
type Service struct {
	DB          *sql.DB
	Store       Store
	Collections prompt.CollectionStore
	Attachments prompt.AttachmentStore
	// Files reads a file that goes with a prompt.
	Files     resource.Store
	Shares    Shares
	Registrar Registrar
	Steps     *undo.Steps
	// PersonaExists reports whether a persona is one of the platform's.
	PersonaExists func(name string) bool
	// IsAdmin reports whether the person who takes a change back is still an
	// administrator.
	IsAdmin func(ctx context.Context) bool
}

// RefusedError is a change that is not made, in words for the person who asked.
type RefusedError struct {
	Status int
	// Field is the field of the request it is about.
	Field string
	Msg   string
}

func (e *RefusedError) Error() string { return e.Msg }

func refuse(status int, field, format string, args ...any) error {
	return &RefusedError{Status: status, Field: field, Msg: fmt.Sprintf(format, args...)}
}

// ErrNotFound is a prompt that is not there, or that the person cannot open.
var ErrNotFound = &RefusedError{Status: http.StatusNotFound, Msg: "This prompt no longer exists or you do not have access to it."}

const noAccessAnyMore = "You no longer have permission to edit this prompt."

// load is the prompt id, when the actor may open it.
func (s *Service) load(ctx context.Context, a Actor, id string) (*prompt.Prompt, error) {
	pr, err := s.Store.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the prompt: %w", err)
	}
	if pr == nil || !a.opens(pr) {
		return nil, ErrNotFound
	}
	return pr, nil
}

func (a Actor) owns(pr *prompt.Prompt) bool {
	return pr.OwnedBy(a.Email) && pr.Source != prompt.SourceSystem
}

func (a Actor) opens(pr *prompt.Prompt) bool {
	if a.Admin || a.owns(pr) {
		return true
	}
	return pr.Enabled && (pr.Scope == prompt.ScopeGlobal || pr.Scope == prompt.ScopePersona && personaname.HoldsAny(a.Persona, pr.Personas))
}

// changeable is the prompt id, when the actor may change it: their own, or any
// for an administrator. A prompt of the library is an administrator's to
// change, also for its owner.
func (s *Service) changeable(ctx context.Context, a Actor, id string) (*prompt.Prompt, error) {
	pr, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	switch {
	case pr.Source == prompt.SourceSystem:
		return nil, refuse(http.StatusForbidden, "", "This prompt is defined in the server configuration and cannot be edited here.")
	case a.Admin, a.owns(pr) && pr.Scope == prompt.ScopePersonal:
		return pr, nil
	case a.owns(pr):
		return nil, refuse(http.StatusForbidden, "", "Only an administrator can edit prompts in the library.")
	}
	return nil, refuse(http.StatusForbidden, "", noAccessAnyMore)
}

// wellNamed reports whether name follows the rule for names, which Available
// says in full to whoever chose it.
func wellNamed(name string) bool { return prompt.ValidateName(name) == nil }

// Available reports whether the name of pr for assistants is free: among its
// owner's prompts, or in the library. The id of a new prompt is empty. The save
// refuses with the same sentence.
func (s *Service) Available(ctx context.Context, a Actor, pr *prompt.Prompt) (reason string, err error) {
	if !wellNamed(pr.Name) {
		return "Use up to 128 lowercase letters, numbers, - and _. Start with a letter or number.", nil
	}
	library := pr.Scope != prompt.ScopePersonal
	var dup *prompt.Prompt
	if library {
		dup, err = s.Store.Get(ctx, pr.Name)
	} else {
		dup, err = s.Store.GetPersonal(ctx, pr.OwnerEmail, pr.Name)
	}
	switch {
	case err != nil:
		return "", fmt.Errorf("checking the name of a prompt: %w", err)
	case dup == nil || dup.ID == pr.ID:
		return "", nil
	case library:
		return "The library already has a prompt with this name. Enter another name.", nil
	case strings.EqualFold(pr.OwnerEmail, a.Email):
		return "You already have a prompt with this name. Enter another name.", nil
	}
	return "A prompt with this name already exists. Enter another name.", nil
}

func (s *Service) nameFree(ctx context.Context, a Actor, pr *prompt.Prompt) error {
	reason, err := s.Available(ctx, a, pr)
	if err != nil || reason == "" {
		return err
	}
	return refuse(http.StatusConflict, "name", "%s", reason)
}

// Blocked is the files of a prompt that not everyone could open if it were
// offered to scope and personas.
func (s *Service) Blocked(ctx context.Context, promptID, scope string, personas []string) ([]string, error) {
	out := []string{}
	if scope == prompt.ScopePersonal || s.Attachments == nil {
		return out, nil
	}
	links, err := s.Attachments.ListByPrompt(ctx, promptID)
	if err != nil {
		return nil, fmt.Errorf("reading the files of a prompt: %w", err)
	}
	for _, l := range links {
		res, err := s.Files.Get(ctx, l.ResourceID)
		if resource.IsNotFound(err) || err == nil && res == nil {
			continue // a deleted file stands in nobody's way
		}
		if err != nil {
			return nil, fmt.Errorf("reading the files of a prompt: %w", err)
		}
		if at := attachserve.ScopeOf(res); prompt.CheckAttachScope(scope, personas, at) != nil {
			out = append(out, at.DisplayName)
		}
	}
	return out, nil
}

// reachable refuses a prompt for people who could not open one of its files.
func (s *Service) reachable(ctx context.Context, pr *prompt.Prompt, scope string, personas []string, field string) error {
	files, err := s.Blocked(ctx, pr.ID, scope, personas)
	if err != nil || len(files) == 0 {
		return err
	}
	return refuse(http.StatusConflict, field, "The attached file “%s” is not available to everyone with access to the prompt. Remove it or give more people access.", files[0])
}

func (s *Service) checkPersonas(field string, personas []string) error {
	if len(personas) == 0 {
		return refuse(http.StatusBadRequest, field, "Select at least one persona.")
	}
	for _, p := range personas {
		if s.PersonaExists != nil && !s.PersonaExists(p) {
			return refuse(http.StatusBadRequest, field, "The persona “%s” does not exist.", p)
		}
	}
	return nil
}

// person is the address a prompt is given to: someone who signed in before.
func (s *Service) person(ctx context.Context, field, email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", refuse(http.StatusBadRequest, field, "Select a person.")
	}
	var found string
	err := s.DB.QueryRowContext(ctx, `SELECT u.email FROM users u
		WHERE u.email = COALESCE((SELECT a.email FROM user_aliases a WHERE a.alias = $1), $1) AND NOT u.no_access`, email).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return "", refuse(http.StatusBadRequest, field, "There is no active account with this address. Select another person.")
	}
	if err != nil {
		return "", fmt.Errorf("reading a person: %w", err)
	}
	return found, nil
}

// serve brings the names assistants find prompts by up to date with a change.
func (s *Service) serve(before, after *prompt.Prompt) {
	if s.Registrar == nil {
		return
	}
	if before != nil && before.Scope != prompt.ScopePersonal {
		s.Registrar.UnregisterRuntimePrompt(before.Name)
	}
	if after != nil && after.Enabled {
		s.Registrar.RegisterRuntimePrompt(after)
	}
}

// failed is a store's error as the person reads it.
func failed(err error, doing string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, prompt.ErrLimit):
		return refuse(http.StatusBadRequest, "", "%s", err.Error())
	case errors.Is(err, prompt.ErrNameTaken):
		return refuse(http.StatusConflict, "name", "A prompt with this name already exists. Enter another name.")
	case errors.Is(err, prompt.ErrAttachmentScope), errors.Is(err, prompt.ErrVersionConflict):
		return refuse(http.StatusConflict, "", "%s", err.Error())
	}
	return fmt.Errorf(doing+": %w", err)
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func now() time.Time { return time.Now().UTC() }
