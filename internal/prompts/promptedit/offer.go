package promptedit

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Offer is the request of an owner to give a prompt to others.
type Offer struct {
	// Scope is global for everyone, or persona.
	Scope    string   `json:"scope" enums:"persona,global" example:"persona"`
	Personas []string `json:"personas,omitempty" example:"store-managers"`
	Message  string   `json:"message,omitempty" example:"All store managers ask me for this list."`
}

// Offer asks an administrator to put the actor's prompt in the library.
func (s *Service) Offer(ctx context.Context, a Actor, id string, in Offer) (*prompt.Prompt, error) {
	pr, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if err := offerable(a, pr); err != nil {
		return nil, err
	}
	if err := s.checkOffer(in); err != nil {
		return nil, err
	}
	if err := s.reachable(ctx, pr, in.Scope, in.Personas, "scope"); err != nil {
		return nil, err
	}
	err = s.Store.ChangeRequest(ctx, id, func(pr *prompt.Prompt) error {
		if err := offerable(a, pr); err != nil {
			return err
		}
		if err := pr.ApplyPromotionRequest(in.Scope, in.Personas); err != nil {
			return refuse(http.StatusConflict, "", "%s", err.Error())
		}
		pr.RequestMessage, pr.RequestedBy = strings.TrimSpace(in.Message), a.Email
		return nil
	})
	if err != nil {
		return nil, failed(err, "sending the request")
	}
	return s.fresh(ctx, id)
}

func (s *Service) checkOffer(in Offer) error {
	switch in.Scope {
	case prompt.ScopeGlobal:
	case prompt.ScopePersona:
		if err := s.checkPersonas("personas", in.Personas); err != nil {
			return err
		}
	default:
		return refuse(http.StatusBadRequest, "scope", "Select who should have access.")
	}
	if err := prompt.Within("Message", in.Message, prompt.MaxRequestWords); err != nil {
		return failed(err, "")
	}
	return nil
}

func offerable(a Actor, pr *prompt.Prompt) error {
	switch {
	case !a.owns(pr):
		return refuse(http.StatusForbidden, "", "Only the owner can request to share this prompt.")
	case pr.Scope != prompt.ScopePersonal:
		return refuse(http.StatusConflict, "", "This prompt is already in the library.")
	case pr.ReviewRequested:
		return refuse(http.StatusConflict, "", "A request is already pending. Withdraw it to make changes.")
	case pr.Status == prompt.StatusDeprecated || pr.Status == prompt.StatusSuperseded:
		return refuse(http.StatusConflict, "", "This prompt is deprecated and cannot be shared.")
	}
	return nil
}

// TakeBack ends the actor's own request.
func (s *Service) TakeBack(ctx context.Context, a Actor, id string) (*prompt.Prompt, error) {
	pr, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if !a.owns(pr) {
		return nil, refuse(http.StatusForbidden, "", "Only the owner can withdraw the request.")
	}
	err = s.Store.ChangeRequest(ctx, id, func(pr *prompt.Prompt) error {
		if !pr.ReviewRequested {
			return answered(pr.ApprovedBy, pr.ApprovedAt, pr.RefusedBy, pr.RefusedAt)
		}
		pr.RejectPromotion()
		return nil
	})
	if err != nil {
		return nil, failed(err, "taking the request back")
	}
	return s.fresh(ctx, id)
}

// DecidedError is a request that somebody else answered first.
type DecidedError struct {
	By string
	At time.Time
	// Approved is what they decided.
	Approved bool
}

func (e *DecidedError) Error() string {
	if e.By == "" {
		return "This request is no longer pending."
	}
	if e.Approved {
		return e.By + " has already approved this request."
	}
	return e.By + " has already declined this request."
}

// answered is the later of the last approval and the last refusal.
func answered(approvedBy string, approvedAt *time.Time, refusedBy string, refusedAt *time.Time) error {
	out := &DecidedError{}
	if approvedAt != nil {
		out = &DecidedError{By: approvedBy, At: *approvedAt, Approved: true}
	}
	if refusedAt != nil && refusedAt.After(out.At) {
		out = &DecidedError{By: refusedBy, At: *refusedAt}
	}
	return out
}

// Decision is an administrator's answer to a request.
type Decision struct {
	Approve bool `json:"approve"`
	// Reason is needed to refuse.
	Reason string `json:"reason,omitempty" example:"Name the table it reads, then ask again."`
	// Version is the new text that was read, when the request is for one.
	Version int `json:"version,omitempty" example:"5"`
}

// Decide answers the request that waits for a prompt.
func (s *Service) Decide(ctx context.Context, a Actor, id string, in Decision) (*prompt.Prompt, error) {
	if !a.Admin {
		return nil, ErrNotFound
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !in.Approve && in.Reason == "" {
		return nil, refuse(http.StatusBadRequest, "reason", "Enter a reason.")
	}
	if err := prompt.Within("Reason", in.Reason, prompt.MaxRefusal); err != nil {
		return nil, failed(err, "")
	}
	pr, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	before := *pr
	if in.Version > 0 {
		err = s.decideText(ctx, a, pr, in)
	} else {
		err = s.decideOffer(ctx, a, pr, in)
	}
	if err != nil {
		return nil, err
	}
	after, err := s.fresh(ctx, id)
	if err != nil {
		return nil, err
	}
	s.serve(&before, after)
	return after, nil
}

func (s *Service) decideOffer(ctx context.Context, a Actor, pr *prompt.Prompt, in Decision) error {
	if !pr.ReviewRequested {
		return answered(pr.ApprovedBy, pr.ApprovedAt, pr.RefusedBy, pr.RefusedAt)
	}
	if !in.Approve {
		return failed(s.answerOffer(ctx, pr, func(pr *prompt.Prompt) error {
			pr.RefusePromotion(a.Email, in.Reason, now())
			return nil
		}), "refusing the request")
	}
	if err := s.reachable(ctx, pr, pr.RequestedScope, pr.RequestedPersonas, ""); err != nil {
		return err
	}
	approved := *pr
	if err := approve(a, &approved); err != nil {
		return err
	}
	if err := s.nameFree(ctx, a, &approved); err != nil {
		return err
	}
	return failed(s.answerOffer(ctx, pr, func(pr *prompt.Prompt) error { return approve(a, pr) }), "approving the request")
}

func approve(a Actor, pr *prompt.Prompt) error {
	if err := pr.ApprovePromotion(a.Email, now()); err != nil {
		return refuse(http.StatusConflict, "", "%s", err.Error())
	}
	return nil
}

// answerOffer writes the answer when the request is still the one that was
// checked, read. The store approves it only for an administrator who names the
// version they read (prompt.ApprovesRequest).
func (s *Service) answerOffer(ctx context.Context, read *prompt.Prompt, answer func(pr *prompt.Prompt) error) error {
	err := s.Store.ChangeRequest(ctx, read.ID, func(pr *prompt.Prompt) error {
		if !pr.ReviewRequested {
			return answered(pr.ApprovedBy, pr.ApprovedAt, pr.RefusedBy, pr.RefusedAt)
		}
		if pr.Name != read.Name || pr.RequestedScope != read.RequestedScope || !slices.Equal(pr.RequestedPersonas, read.RequestedPersonas) {
			return refuse(http.StatusConflict, "", "The request was changed in the meantime. Your decision was not saved. Review the request again.")
		}
		return answer(pr)
	})
	if err != nil {
		return fmt.Errorf("saving the answer: %w", err)
	}
	return nil
}

func (s *Service) decideText(ctx context.Context, a Actor, pr *prompt.Prompt, in Decision) error {
	v, err := s.Store.GetVersion(ctx, pr.ID, in.Version)
	if err != nil {
		return fmt.Errorf("reading the version: %w", err)
	}
	if v == nil {
		return refuse(http.StatusNotFound, "", "This version does not exist.")
	}
	if v.Status != prompt.VersionStatusDraft {
		return answered(v.ApprovedBy, v.ApprovedAt, v.RefusedBy, v.RefusedAt)
	}
	if !in.Approve {
		return failed(s.Store.RejectVersion(ctx, pr.ID, in.Version, a.Email, in.Reason), "refusing the new text")
	}
	_, err = s.Store.ApproveVersion(ctx, pr.ID, in.Version, a.Email)
	return failed(err, "approving the new text")
}

// UseAgain makes the text and the values of an earlier version the newest ones.
func (s *Service) UseAgain(ctx context.Context, a Actor, id string, version int) (*Saved, error) {
	if _, err := s.changeable(ctx, a, id); err != nil {
		return nil, err
	}
	v, err := s.Store.GetVersion(ctx, id, version)
	if err != nil {
		return nil, fmt.Errorf("reading the version: %w", err)
	}
	if v == nil {
		return nil, refuse(http.StatusNotFound, "", "This version does not exist.")
	}
	args := v.Arguments
	return s.Save(ctx, a, id, AdminInput{Content: &v.Content, Arguments: &args, Note: fmt.Sprintf("Text of version %d", version)})
}

// keepAccess shares a personal prompt with the owner it had, when that is asked
// for. The id is empty when there was nothing to keep. It comes before the
// change of the owner, so that nobody loses a prompt by a share that failed.
func (s *Service) keepAccess(ctx context.Context, a Actor, asked bool, before, after *prompt.Prompt) (shareID string, err error) {
	if !asked || after.Scope != prompt.ScopePersonal || strings.EqualFold(before.OwnerEmail, after.OwnerEmail) || before.OwnerEmail == "" || s.Shares == nil {
		return "", nil
	}
	share, err := newShare(before.ID, before.OwnerEmail, a.Email)
	if err != nil {
		return "", err
	}
	if err := s.Shares.Insert(basedon.Without(ctx), share); err != nil {
		return "", fmt.Errorf("sharing the prompt with the owner it had: %w", err)
	}
	return share.ID, nil
}
