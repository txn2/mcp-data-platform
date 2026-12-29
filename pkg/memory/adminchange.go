package memory

import (
	"context"
	"errors"
	"maps"
	"time"
)

// What the platform keeps of the last change that an administrator made to a
// record of somebody else (#3703): who it was, and when.
const (
	MetaKeyAdminChangedBy = "admin_changed_by"
	MetaKeyAdminChangedAt = "admin_changed_at"
)

type adminChangeKey struct{}

// ByAdministrator is ctx for changes that the administrator by makes to a
// record of somebody else. Update, Delete and Supersede write who it was and
// when beside the record, in the same statement as the change. The record stays
// its author's.
func ByAdministrator(ctx context.Context, by string) context.Context {
	return context.WithValue(ctx, adminChangeKey{}, by)
}

// adminChange is what ctx says to keep beside a record that is changed now, nil
// for a change that no administrator makes.
func adminChange(ctx context.Context) map[string]any {
	by, _ := ctx.Value(adminChangeKey{}).(string)
	if by == "" {
		return nil
	}
	return map[string]any{MetaKeyAdminChangedBy: by, MetaKeyAdminChangedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

// withAdminChange is given with what adminChange keeps, and given itself when
// there is nothing.
func withAdminChange(ctx context.Context, given map[string]any) map[string]any {
	change := adminChange(ctx)
	if change == nil {
		return given
	}
	out := maps.Clone(given)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, change)
	return out
}

// AdminChange is who changed the record last as an administrator, and when, and
// whether one did.
func (r *Record) AdminChange() (by string, at time.Time, ok bool) {
	at, err := time.Parse(time.RFC3339Nano, r.said(MetaKeyAdminChangedAt))
	if by = r.said(MetaKeyAdminChangedBy); err != nil || by == "" {
		return "", time.Time{}, false
	}
	return by, at, true
}

// ErrReviewed refuses a change of what an approved or applied insight says.
var ErrReviewed = errors.New("this insight was approved, and what was approved stays as it is. " +
	"Capture the correction with memory_capture, so that it is reviewed too")

// CheckUpdate refuses an update that changes what a reviewer said yes to,
// whoever asks for it.
func (r *Record) CheckUpdate(u RecordUpdate) error {
	switch InsightStatusOf(*r) {
	case InsightStatusApproved, InsightStatusApplied:
	default:
		return nil
	}
	if u.Content != "" && u.Content != r.Content || u.Dimension != "" && u.Dimension != r.Dimension || u.Metadata[MetaKeySuggestedActions] != nil {
		return ErrReviewed
	}
	return nil
}
