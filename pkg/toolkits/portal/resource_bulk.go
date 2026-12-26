package portal

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Deleting several files in one manage_resource call (#3081): the list is
// checked, and each file found and its message written, by resourcebatch;
// each file is deleted here as its own call would be, with its own permission
// check and audit event, never decided from the folder or the first entry.

// resourceDeleted is one file a batch delete removed.
type resourceDeleted struct {
	ResourceID string `json:"resource_id"`
	Reference  string `json:"reference"`
	URI        string `json:"uri"`
	Filename   string `json:"filename"`
	// Holds and TableRegistrations are what a forced delete broke.
	Holds              *ResourceHolds      `json:"holds,omitempty"`
	TableRegistrations []TableRegistration `json:"table_registrations,omitempty"`
}

// resourceSkipped is one file a batch delete left, named as the call named it.
type resourceSkipped struct {
	resourcebatch.Skipped
	// Holds is what points at a file skipped for it.
	Holds *ResourceHolds `json:"holds,omitempty"`
}

// resourceBatchDeleteOutput is what a delete naming several files reports.
type resourceBatchDeleteOutput struct {
	Action    string            `json:"action"`
	Requested int               `json:"requested"`
	Applied   []resourceDeleted `json:"applied"`
	Skipped   []resourceSkipped `json:"skipped"`
	resourcebatch.Fate
	Message string `json:"message"`
}

// wantsBatchDelete reports whether a delete names several files.
func wantsBatchDelete(input manageResourceInput) bool {
	return len(input.References) > 0 || len(input.Filenames) > 0
}

// handleBatchDeleteResources deletes every file the call names.
func (t *Toolkit) handleBatchDeleteResources(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	single := strings.TrimSpace(input.Reference) != "" || strings.TrimSpace(input.Filename) != ""
	targets, refusal := resourcebatch.Targets(input.References, input.Filenames, single)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	claims := t.fileClaims(ctx)
	out := resourceBatchDeleteOutput{
		Action: resourceActionDelete, Requested: len(targets), Applied: []resourceDeleted{}, Skipped: []resourceSkipped{},
	}
	fate, forced := t.fate(resourcebatch.ForGood(ctx, input.Permanent)), 0
	for _, target := range targets {
		deleted, skipped := t.deleteTarget(ctx, input, claims, target)
		if skipped != nil {
			out.Skipped = append(out.Skipped, *skipped)
			continue
		}
		if deleted.Holds != nil || len(deleted.TableRegistrations) > 0 {
			forced++
		}
		out.Applied = append(out.Applied, *deleted)
	}
	if len(out.Applied) > 0 { // nothing deleted is nowhere, and has no day it goes
		out.Fate = fate
	}
	out.Message = resourcebatch.Message(fate, out.Requested, len(out.Applied), len(out.Skipped), forced)
	return toolkit.JSONResultTyped(out)
}

// deleteTarget deletes one file of a batch as its own call would, returning
// what was deleted or why it was skipped.
func (t *Toolkit) deleteTarget(
	ctx context.Context, input manageResourceInput, claims resource.Claims, target resourcebatch.Target,
) (*resourceDeleted, *resourceSkipped) {
	skip := func(reason string) *resourceSkipped {
		return &resourceSkipped{Reference: target.Reference, Filename: target.Filename, Reason: reason}
	}
	lookup := resourcebatch.Lookup{
		Finder:   t.resourceWriter,
		Folder:   toolkit.ResourceAddress{Scope: input.Scope, ScopeID: input.ScopeID, Path: input.Path},
		ParseRef: parseResourceReference,
	}
	res, reason := lookup.Find(ctx, claims, target)
	if res == nil {
		gone, there, err := t.purgeTrashed(ctx, resourcebatch.ForGood(ctx, input.Permanent), target.Reference, claims)
		if err != nil {
			return nil, skip(err.Error())
		}
		if !there {
			return nil, skip(reason)
		}
		return &resourceDeleted{ResourceID: gone.ID, Reference: target.Reference, URI: gone.URI, Filename: gone.Filename}, nil
	}
	reference := knowledgepage.EntityRef{TargetType: knowledgepage.RefTargetResource, ResourceID: res.ID}.URN()
	deleted := &resourceDeleted{ResourceID: res.ID, Reference: reference, URI: res.URI, Filename: res.Filename}
	if input.Force {
		deleted.Holds, deleted.TableRegistrations = t.resourceHoldings(ctx, res.ID, reference)
	} else {
		refusal, refused, err := t.refuseDelete(ctx, res, reference)
		switch {
		case err != nil:
			return nil, skip(err.Error())
		case refused:
			s := skip(refusal.Message)
			s.Holds = refusal.Holds
			return nil, s
		}
	}
	if err := t.deleteFile(ctx, res.ID, claims, resourcebatch.ForGood(ctx, input.Permanent)); err != nil {
		return nil, skip(err.Error())
	}
	return deleted, nil
}
