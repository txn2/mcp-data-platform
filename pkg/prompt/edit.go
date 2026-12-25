package prompt

import (
	"context"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// EditOutcome reports how ApplyEdit landed an edit: applied to the live prompt
// row, or deferred as a pending draft version awaiting admin approval.
type EditOutcome struct {
	// Applied is true when the live row was updated (the edit is being served).
	Applied bool `json:"applied"`
	// PendingVersion is the draft version number when the edit was deferred
	// for review; zero when Applied.
	PendingVersion int `json:"pending_version,omitempty"`
	// RestApplied is true when the text waits and what else the edit changed,
	// such as the name or the tags, is in use already (#3429).
	RestApplied bool `json:"rest_applied,omitempty"`
}

// RequiresReview reports whether an edit must go through admin review before
// being served: a change to the prompt's substance (content or arguments) when
// the pre-edit prompt is an approved shared (global or persona) prompt.
// Personal prompts version silently (the owner is the only consumer), a
// prompt that was never approved has no approved snapshot to protect, and
// system rows are read-only config mirrors that are never versioned or
// reviewed (their content is owned by server configuration and re-ingested at
// startup).
func RequiresReview(before, after *Prompt) bool {
	if before.Status != StatusApproved || before.Source == SourceSystem {
		return false
	}
	if before.Scope != ScopeGlobal && before.Scope != ScopePersona {
		return false
	}
	// Nobody else gets the text of a prompt that leaves the library (#3451).
	if after.Scope == ScopePersonal {
		return false
	}
	return before.Content != after.Content || !slices.Equal(before.Arguments, after.Arguments)
}

// SnapshotChanged reports whether any versioned snapshot field (content,
// display name, description, arguments, tags) differs between the two states.
func SnapshotChanged(before, after *Prompt) bool {
	return before.Content != after.Content ||
		before.DisplayName != after.DisplayName ||
		before.Description != after.Description ||
		!slices.Equal(before.Arguments, after.Arguments) ||
		!slices.Equal(before.Tags, after.Tags)
}

// unversionedFieldsChanged reports whether the edit touches fields a version
// snapshot cannot carry.
func unversionedFieldsChanged(before, after *Prompt) bool {
	return identityFieldsChanged(before, after) || lifecycleFieldsChanged(before, after)
}

// identityFieldsChanged covers the fields naming and placing the prompt.
func identityFieldsChanged(before, after *Prompt) bool {
	return before.Name != after.Name ||
		before.Category != after.Category ||
		before.CollectionID != after.CollectionID ||
		before.Scope != after.Scope ||
		!slices.Equal(before.Personas, after.Personas) ||
		before.OwnerEmail != after.OwnerEmail ||
		before.Source != after.Source
}

// lifecycleFieldsChanged covers the availability and lifecycle fields.
func lifecycleFieldsChanged(before, after *Prompt) bool {
	return before.Enabled != after.Enabled ||
		before.Status != after.Status ||
		before.SupersededBy != after.SupersededBy ||
		before.ReviewRequested != after.ReviewRequested ||
		before.RequestedScope != after.RequestedScope ||
		!slices.Equal(before.RequestedPersonas, after.RequestedPersonas)
}

// ApplyEdit lands a prompt edit through the one shared review gate used by
// every mutation surface (manage_prompt tool, admin REST, portal REST).
// before must be the persisted pre-edit state and after the fully mutated
// copy, which holds what is in use when it returns; author is the actor
// recorded on any version produced.
//
// The text and the values of a review-gated edit (RequiresReview) become a
// pending draft version, so other users keep being served the approved text
// until an admin approves the draft, and everything else the edit changes
// applies at once (#3429). Every other edit is applied via UpdateWithVersion,
// which snapshots a new applied version when a versioned field changed. The
// versioning capability is asserted from the store itself; a store without it
// (no-DB deployments, plain test stores) degrades to a plain unversioned
// update.
func ApplyEdit(ctx context.Context, store Store, before, after *Prompt, author string) (EditOutcome, error) {
	if after.Source != SourceSystem {
		after.Content = Braced(after.Content, after.Arguments)
	}
	if err := CheckLimits(before, after); err != nil {
		return EditOutcome{}, err
	}
	ctx = basedOnRead(ctx, before, after)
	versions, _ := store.(VersionStore)
	if versions == nil {
		if err := store.Update(ctx, after); err != nil {
			return EditOutcome{}, fmt.Errorf("updating prompt: %w", err)
		}
		return EditOutcome{Applied: true}, nil
	}
	if !RequiresReview(before, after) {
		if err := versions.UpdateWithVersion(ctx, after, author); err != nil {
			return EditOutcome{}, fmt.Errorf("updating prompt: %w", err)
		}
		return EditOutcome{Applied: true}, nil
	}
	return applyGated(ctx, versions, before, after, author)
}

// basedOnRead has a store refuse the edit when somebody else changed the prompt
// since before was read, whose change the whole row would undo. An edit that
// approves a request goes without: nobody has said they read it.
func basedOnRead(ctx context.Context, before, after *Prompt) context.Context {
	if _, ok := basedon.Version(ctx); ok || ApprovesRequest(before, after) || before.UpdatedAt.IsZero() {
		return ctx
	}
	return basedon.With(ctx, before.BaseVersion())
}

// applyGated applies what needs no review and leaves the text as a draft.
func applyGated(ctx context.Context, versions VersionStore, before, after *Prompt, author string) (EditOutcome, error) {
	proposed := *after
	after.Content, after.Arguments, after.Note = before.Content, before.Arguments, ""
	out := EditOutcome{RestApplied: SnapshotChanged(before, after) || unversionedFieldsChanged(before, after)}
	if out.RestApplied {
		if err := versions.UpdateWithVersion(ctx, after, author); err != nil {
			return EditOutcome{}, fmt.Errorf("updating prompt: %w", err)
		}
		ctx = basedon.Without(ctx)
	}
	n, err := versions.CreateDraftVersion(ctx, before.ID, &proposed, author)
	if err != nil {
		return EditOutcome{}, fmt.Errorf("creating draft version: %w", err)
	}
	out.PendingVersion = n
	return out, nil
}
