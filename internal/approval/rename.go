package approval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// RenameStamp names one rename exactly (#2875): the subject, the name it
// has, the name asked for, and when the subject last changed. Renaming
// changes the subject, so an approved rename is never carried out a second
// time by a later request for the same names; an edit between the request and
// the decision makes the approval no longer fit, and the agent asks again.
func RenameStamp(subjectID, from, to string, changed time.Time) string {
	sum := sha256.Sum256([]byte(subjectID + "\x00" + from + "\x00" + to + "\x00" + changed.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:])
}

// SubmitRename asks for an application or a script to be renamed.
type SubmitRename struct {
	// Purpose is PurposeApplicationRename or PurposeScriptRename.
	Purpose string
	// SubjectID is the application's or the script's id.
	SubjectID string
	From, To  string
	// Stamp is RenameStamp of the rename.
	Stamp  string
	Reason string
}

// subjectOfRename is the subject kind a rename purpose names, "" for a
// purpose that is no rename.
func subjectOfRename(purpose string) string {
	switch purpose {
	case PurposeApplicationRename:
		return SubjectApplication
	case PurposeScriptRename:
		return SubjectScript
	}
	return ""
}

// SubmitRename files the request, or returns the one already waiting for the
// same rename. A request waiting for another name is withdrawn first: the
// agent asked again for something else, and the person decides what is asked
// now.
func (s *Service) SubmitRename(ctx context.Context, actor Actor, in SubmitRename) (*Request, error) {
	subject := subjectOfRename(in.Purpose)
	if subject == "" || in.SubjectID == "" || in.To == "" {
		return nil, refused("a rename names its purpose, its subject and the name asked for")
	}
	reason, err := requesterReason(actor, in.Reason)
	if err != nil {
		return nil, err
	}
	r := &Request{
		ID: NewID(), SubjectKind: subject, Purpose: in.Purpose, SourceSHA256: in.Stamp, Target: in.To,
		RequesterEmail: actor.Email, RequesterPersona: actor.Persona, Reason: reason,
	}
	if subject == SubjectApplication {
		r.ApplicationID = in.SubjectID
	} else {
		r.ScriptID = in.SubjectID
	}
	// Rendering keeps the name the subject had when asked: the list reads
	// the subject's live name, which is the new one once it is renamed.
	r.Rendering = in.From
	if prior, err := s.pendingRename(ctx, in); err == nil {
		if prior.SourceSHA256 == in.Stamp {
			return prior, nil
		}
		s.withdraw(ctx, actor.Email, prior, fmt.Sprintf("Replaced by a request to rename it to %s", in.To))
	}
	return s.file(ctx, actor, r, func() (*Request, error) { return s.pendingRename(ctx, in) })
}

func (s *Service) pendingRename(ctx context.Context, in SubmitRename) (*Request, error) {
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, Purpose: in.Purpose, SubjectID: in.SubjectID})
	if err != nil {
		return nil, fmt.Errorf("reading the waiting requests: %w", err)
	}
	for i := range pending {
		if pending[i].ApplicationID == in.SubjectID || pending[i].ScriptID == in.SubjectID {
			return &pending[i], nil
		}
	}
	return nil, ErrPending
}

// withdraw withdraws a pending request with a comment, dropping its
// approvers' notices not sent yet. A failure is logged: the new request is
// filed either way, and the one-pending index refuses it while the old one
// waits, which the caller then reports.
func (s *Service) withdraw(ctx context.Context, by string, r *Request, comment string) {
	done, err := s.Store.Decide(ctx, r.ID, Decision{Status: StatusWithdrawn, By: by, Comment: comment + ".", At: s.now()})
	if err != nil {
		if !errors.Is(err, ErrDecided) {
			slog.WarnContext(ctx, "approvals: withdrawing a rename request failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
		return
	}
	if s.Notifier != nil {
		s.Notifier.Withdraw(ctx, done)
	}
}

// RenameApproved reports whether a rename is approved at the stamp. A
// failure to read is logged and reads as not approved, which renames nothing.
func (s *Service) RenameApproved(ctx context.Context, purpose, subjectID, stamp string) bool {
	if s == nil || s.Store == nil {
		return false
	}
	reader, ok := s.Store.(interface {
		RenameApproved(ctx context.Context, purpose, subjectID, stamp string) (bool, error)
	})
	if !ok {
		return false
	}
	found, err := reader.RenameApproved(ctx, purpose, subjectID, stamp)
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading a rename's approval failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return false
	}
	return found
}

// RenameApproved reports whether a rename is approved at the stamp (#2875).
func (p *PostgresStore) RenameApproved(ctx context.Context, purpose, subjectID, stamp string) (bool, error) {
	var found bool
	err := p.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_requests
		                WHERE purpose = $1 AND (application_id = $2 OR script_id::text = $2)
		                  AND source_sha256 = $3 AND status = 'approved')`,
		purpose, subjectID, stamp).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("reading the rename's approval: %w", err)
	}
	return found, nil
}
