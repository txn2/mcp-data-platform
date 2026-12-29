package memory

import "maps"

// platformKeys are the metadata keys that only the platform writes: where a
// review stands, who decided it, which administrator changed it, and what the
// platform noted about a record.
var platformKeys = []string{
	MetaKeyInsightStatus, MetaKeyLegacyStatus, MetaKeySessionID, MetaKeySentAt, MetaKeyStillRight,
	MetaKeyRecallCheck, MetaKeySimilarExisting, MetaKeyAdminChangedBy, MetaKeyAdminChangedAt,
	"reviewed_by", "reviewed_at", "review_notes", "applied_by", "applied_at", "changeset_ref", "declined_before",
}

// OwnMetadata is what the owner of a record may write into its metadata. The
// platform's own keys are left out: a reviewed insight is knowledge for
// everyone, and only a review makes it one.
func OwnMetadata(given map[string]any) map[string]any {
	if given == nil {
		return nil
	}
	own := maps.Clone(given)
	for _, key := range platformKeys {
		delete(own, key)
	}
	return own
}
