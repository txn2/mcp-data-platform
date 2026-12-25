package promptedit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/prompt/attachserve"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Input is a new prompt, or a change to one. A field that is left out stays as
// it is, and an empty one is emptied.
type Input struct {
	Name        *string            `json:"name,omitempty" example:"weekly-sales-summary"`
	DisplayName *string            `json:"display_name,omitempty" example:"Weekly sales summary"`
	Description *string            `json:"description,omitempty" example:"Sums up the sales of last week for one district."`
	Content     *string            `json:"content,omitempty" example:"Sum up the sales of last week for {{district}}."`
	Arguments   *[]prompt.Argument `json:"arguments,omitempty"`
	Category    *string            `json:"category,omitempty" example:"reporting"`
	Tags        *[]string          `json:"tags,omitempty" example:"weekly,sales"`
	// CollectionID is empty for no collection.
	CollectionID *string `json:"collection_id,omitempty" example:"3f0c9e52-7a55-4f1c-b5a0-0d1a3f1f7e21"`
	// Files are the resources to attach to a new prompt.
	Files []string `json:"files,omitempty" example:"res_a1b2c3d4"`
	// Note is what the change was, for the list of versions.
	Note string `json:"note,omitempty" example:"Asks for the length"`
}

// AdminInput is what an administrator can say besides.
type AdminInput struct {
	Input
	Scope    *string   `json:"scope,omitempty" enums:"personal,persona,global" example:"persona"`
	Personas *[]string `json:"personas,omitempty" example:"store-managers"`
	Owner    *string   `json:"owner,omitempty" example:"sam@example.com"`
	// KeepAccess shares a personal prompt with the owner it had.
	KeepAccess bool  `json:"keep_access,omitempty"`
	Enabled    *bool `json:"enabled,omitempty"`
	// ApproveText puts the new text of a prompt of the library in use at once.
	ApproveText bool `json:"approve_text,omitempty"`
}

// Saved is a prompt after a change.
type Saved struct {
	Prompt *prompt.Prompt `json:"prompt"`
	// PendingVersion is the version that waits for an administrator; people get
	// the text there was until then.
	PendingVersion int `json:"pending_version,omitempty" example:"5"`
	// Waits names what waits: text, values.
	Waits []string `json:"waits,omitempty" example:"text"`
	// Approved is a new text that this change put in use.
	Approved bool `json:"approved,omitempty"`
}

// Create makes a prompt with its collection and its files. An administrator's
// prompt for others is approved by them.
func (s *Service) Create(ctx context.Context, a Actor, in AdminInput) (*prompt.Prompt, error) {
	pr := &prompt.Prompt{
		OwnerEmail: a.Email, Scope: prompt.ScopePersonal, Source: prompt.SourceOperator, Status: prompt.StatusDraft, Enabled: true,
		Personas: []string{}, Tags: []string{}, Arguments: []prompt.Argument{},
	}
	if a.Email == "" {
		return nil, refuse(http.StatusForbidden, "", "Sign in with an account that has an address to write a prompt.")
	}
	if err := s.fill(ctx, a, pr, in); err != nil {
		return nil, err
	}
	if err := complete(pr); err != nil {
		return nil, err
	}
	if err := s.nameFree(ctx, a, pr); err != nil {
		return nil, err
	}
	files, err := s.attachable(ctx, a, pr, in.Files)
	if err != nil {
		return nil, err
	}
	if a.Admin {
		pr.ApproveOnAdminCreate(a.Email, now())
	}
	if err := s.Store.Create(ctx, pr); err != nil {
		return nil, failed(err, "saving the prompt")
	}
	for _, id := range files {
		if err := s.Attachments.Attach(ctx, prompt.Attachment{PromptID: pr.ID, ResourceID: id, AttachedBy: a.Email}); err != nil {
			// A prompt without the files it was made with is not the one that
			// was asked for, and trying again would find its name taken.
			undone := s.Store.DeleteByID(context.WithoutCancel(ctx), pr.ID)
			return nil, fmt.Errorf("making a prompt: %w", errors.Join(failed(err, "attaching the files"), undone))
		}
	}
	s.serve(nil, pr)
	return s.fresh(ctx, pr.ID)
}

func complete(pr *prompt.Prompt) error {
	switch {
	case strings.TrimSpace(pr.DisplayName) == "":
		return refuse(http.StatusBadRequest, "display_name", "Type a name.")
	case pr.Name == "":
		return refuse(http.StatusBadRequest, "name", "Type a name for assistants.")
	case strings.TrimSpace(pr.Content) == "":
		return refuse(http.StatusBadRequest, "content", "Write what the assistant should do.")
	}
	return nil
}

// Save changes a prompt. The text and the values of a prompt of the library
// wait for an administrator, everything else changes at once (#3429).
func (s *Service) Save(ctx context.Context, a Actor, id string, in AdminInput) (*Saved, error) {
	return again(ctx, func() (*Saved, error) { return s.saveOnce(ctx, a, id, in) })
}

func (s *Service) saveOnce(ctx context.Context, a Actor, id string, in AdminInput) (*Saved, error) {
	before, err := s.changeable(ctx, a, id)
	if err != nil {
		return nil, err
	}
	after, err := s.edited(ctx, a, before, in)
	if err != nil {
		return nil, err
	}
	write, err := asRead(ctx, before, &after)
	if err != nil {
		return nil, err
	}
	text, values := after.Content != before.Content, !slices.Equal(after.Arguments, before.Arguments)
	share, err := s.keepAccess(ctx, a, in.KeepAccess, before, &after)
	if err != nil {
		return nil, err
	}
	outcome, err := prompt.ApplyEdit(write, s.Store, before, &after, a.Email)
	if err != nil {
		s.unshare(ctx, share)
		return nil, failed(err, "saving the prompt")
	}
	out := &Saved{PendingVersion: outcome.PendingVersion}
	if out.PendingVersion > 0 {
		out.Waits = waits(text, values)
		if err := s.approveOwn(ctx, a, id, in, out); err != nil {
			return nil, err
		}
	}
	if out.Prompt, err = s.fresh(ctx, id); err != nil {
		return nil, err
	}
	s.serve(before, out.Prompt)
	return out, nil
}

// approveOwn puts the text that waits in use when the administrator who wrote
// it asked for that.
func (s *Service) approveOwn(ctx context.Context, a Actor, id string, in AdminInput, out *Saved) error {
	if !a.Admin || !in.ApproveText {
		return nil
	}
	if _, err := s.Store.ApproveVersion(basedon.Without(ctx), id, out.PendingVersion, a.Email); err != nil {
		return failed(err, "approving the new text")
	}
	out.PendingVersion, out.Waits, out.Approved = 0, nil, true
	return nil
}

// edited is before with the fields that were sent and the note on them, at a
// place where it may be.
func (s *Service) edited(ctx context.Context, a Actor, before *prompt.Prompt, in AdminInput) (prompt.Prompt, error) {
	after := *before
	if len(in.Files) > 0 {
		return after, refuse(http.StatusBadRequest, fieldFiles, "Attach files on the page of the prompt.")
	}
	if err := s.fill(ctx, a, &after, in); err != nil {
		return after, err
	}
	if err := prompt.Within("What did you change?", in.Note, prompt.MaxNote); err != nil {
		return after, failed(err, "")
	}
	after.Note = strings.TrimSpace(in.Note)
	err := s.placed(ctx, a, before, &after)
	return after, err
}

func waits(text, values bool) []string {
	out := []string{}
	if text {
		out = append(out, "text")
	}
	if values {
		out = append(out, "values")
	}
	return out
}

// placed checks a change of the name, the owner or the people a prompt is for,
// and approves what an administrator puts in the library.
func (s *Service) placed(ctx context.Context, a Actor, before, after *prompt.Prompt) error {
	if err := complete(after); err != nil && complete(before) == nil {
		return err
	}
	moved := after.Scope != before.Scope || !strings.EqualFold(after.OwnerEmail, before.OwnerEmail)
	if after.Name != before.Name || moved {
		if err := s.nameFree(ctx, a, after); err != nil {
			return err
		}
	}
	return s.forOthers(ctx, a, before, after)
}

// forOthers checks a change of the people a prompt is for: everyone who gets
// it has to be able to open its files.
func (s *Service) forOthers(ctx context.Context, a Actor, before, after *prompt.Prompt) error {
	if after.Scope == before.Scope && sameSet(after.Personas, before.Personas) {
		return nil
	}
	if err := s.reachable(ctx, after, after.Scope, after.Personas, "scope"); err != nil {
		return err
	}
	if before.Scope == prompt.ScopePersonal && after.Scope != prompt.ScopePersonal {
		after.RejectPromotion() // what was asked for is done
		// An approved one too: its owner may have changed the text since, and
		// this administrator read it as it is.
		if after.Status == prompt.StatusDraft || after.Status == prompt.StatusApproved {
			after.ApproveOnAdminCreate(a.Email, now())
		}
	}
	return nil
}

// fill puts the fields that were sent into pr.
func (s *Service) fill(ctx context.Context, a Actor, pr *prompt.Prompt, in AdminInput) error {
	set(&pr.Name, in.Name)
	set(&pr.DisplayName, in.DisplayName)
	set(&pr.Description, in.Description)
	set(&pr.Category, in.Category)
	set(&pr.CollectionID, in.CollectionID)
	set(&pr.Tags, in.Tags)
	set(&pr.Arguments, in.Arguments)
	if in.Content != nil {
		pr.Content = *in.Content
	}
	pr.DisplayName, pr.Category = strings.TrimSpace(pr.DisplayName), strings.TrimSpace(pr.Category)
	if in.Name != nil {
		if err := prompt.ValidateName(pr.Name); err != nil {
			return refuse(http.StatusBadRequest, "name", "Use small letters, numbers, - and _ only, up to 128, and start with a letter or a number.")
		}
	}
	if err := prompt.ValidateTags(pr.Tags); err != nil {
		return refuse(http.StatusBadRequest, "tags", "%s", err.Error())
	}
	if err := s.collectionThere(ctx, in.CollectionID); err != nil {
		return err
	}
	if !a.Admin {
		return nil
	}
	return s.fillPeople(ctx, pr, in)
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// fillPeople puts in who has a prompt, which an administrator decides.
func (s *Service) fillPeople(ctx context.Context, pr *prompt.Prompt, in AdminInput) error {
	set(&pr.Enabled, in.Enabled)
	if in.Owner != nil && !strings.EqualFold(*in.Owner, pr.OwnerEmail) {
		owner, err := s.person(ctx, "owner", *in.Owner)
		if err != nil {
			return err
		}
		pr.OwnerEmail = owner
	}
	if in.Scope != nil {
		if err := prompt.ValidateScope(*in.Scope); err != nil {
			return refuse(http.StatusBadRequest, "scope", "Choose who can use it.")
		}
		pr.Scope = *in.Scope
	}
	set(&pr.Personas, in.Personas)
	if pr.Scope != prompt.ScopePersona {
		pr.Personas = []string{}
		return nil
	}
	if in.Scope == nil && in.Personas == nil {
		return nil
	}
	return s.checkPersonas("personas", pr.Personas)
}

func (s *Service) collectionThere(ctx context.Context, id *string) error {
	if id == nil || *id == "" {
		return nil
	}
	c, err := s.Collections.GetCollection(ctx, *id)
	if err != nil {
		return fmt.Errorf("reading the collection: %w", err)
	}
	if c == nil {
		return refuse(http.StatusBadRequest, "collection_id", "This collection does not exist any more. Choose another one.")
	}
	return nil
}

// fieldFiles is the field a refusal of a file names.
const fieldFiles = "files"

// attachable checks the files of a new prompt by the rules of attaching one on
// its page: the person may read it, and so may everyone who gets the prompt.
func (s *Service) attachable(ctx context.Context, a Actor, pr *prompt.Prompt, ids []string) ([]string, error) {
	out := []string{}
	if len(ids) > 0 && (s.Files == nil || s.Attachments == nil) {
		return nil, refuse(http.StatusBadRequest, fieldFiles, "Files are not kept on this portal.")
	}
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		res, err := s.readable(ctx, a, id)
		if err != nil {
			return nil, err
		}
		at := attachserve.ScopeOf(res)
		if err := prompt.CheckAttachScope(pr.Scope, pr.Personas, at); err != nil {
			return nil, refuse(http.StatusConflict, fieldFiles, "Not everyone who gets the prompt can open the file “%s”.", at.DisplayName)
		}
		if err := prompt.CheckAttachOwnership(a.Claims.Sub, a.Claims.Email, pr.OwnerEmail, at); err != nil {
			return nil, refuse(http.StatusConflict, fieldFiles, "%s", err.Error())
		}
		out = append(out, id)
	}
	return out, nil
}

// readable is a file the person can open. One they cannot is refused like one
// that is not there.
func (s *Service) readable(ctx context.Context, a Actor, id string) (*resource.Resource, error) {
	res, err := s.Files.Get(ctx, id)
	if err != nil && !resource.IsNotFound(err) {
		return nil, fmt.Errorf("reading a file: %w", err)
	}
	if err != nil || res == nil || !resource.CanReadResource(a.Claims, res) && !resource.CanWriteScope(a.Claims, res.Scope, res.ScopeID) {
		return nil, refuse(http.StatusBadRequest, fieldFiles, "One of the files does not exist any more, or you cannot open it.")
	}
	return res, nil
}

func (s *Service) fresh(ctx context.Context, id string) (*prompt.Prompt, error) {
	pr, err := s.Store.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the prompt: %w", err)
	}
	if pr == nil {
		return nil, ErrNotFound
	}
	return pr, nil
}
