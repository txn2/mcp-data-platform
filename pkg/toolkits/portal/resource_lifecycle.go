package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ResourceHolds counts the records still pointing at a managed resource
// (#1665); resourcebatch.Holds says what each count is.
type ResourceHolds = resourcebatch.Holds

// ResourceHoldReader answers what still points at a managed resource, so a
// delete can say what it would break before it breaks it.
//
// It is a capability the toolkit asks for rather than one it implements: the
// two reverse lookups live in two different layers, and the toolkit must not
// learn what either of them is.
type ResourceHoldReader interface {
	ResourceHolds(ctx context.Context, resourceID string) (ResourceHolds, error)
}

// SetResourceHolds binds the reader behind the delete warning. Called by the
// composition root once the asset and prompt layers exist. Without it a delete
// cannot establish what depends on the file, and says so rather than reporting
// that nothing does.
func (t *Toolkit) SetResourceHolds(r ResourceHoldReader) {
	t.resourceHolds = r
}

// resourceDeleteOutput is what action=delete reports, whether it deleted or
// refused.
type resourceDeleteOutput struct {
	ResourceID string `json:"resource_id"`
	URI        string `json:"uri"`
	Filename   string `json:"filename"`
	Deleted    bool   `json:"deleted"`
	// Holds is what pointed at the file. It is reported on a refusal, which is
	// what the refusal is about, and on a forced delete, which is what the
	// caller chose to break.
	Holds *ResourceHolds `json:"holds,omitempty"`
	// TableRegistrations are the query-engine tables registered over the file,
	// in the shape and under the key manage_table action=list reports (#1666).
	// They are named where the other holders are counted because the caller
	// already reaches them through manage_table, and a caller deciding whether
	// to force the delete is deciding about those registrations.
	TableRegistrations []TableRegistration `json:"table_registrations,omitempty"`
	resourcebatch.Fate
	Message string `json:"message"`
}

// handleGetResource answers what is filed at an address, or at a reference.
//
// It is the lookup `search` is not: search is relevance-ranked and capped, so a
// file it does not return is not a file that is not there. A caller landing one
// rolling file per source needs the second question answered, and answering it
// by remembering an id is what fails the moment the memory is cleared.
func (t *Toolkit) handleGetResource(
	ctx context.Context, input manageResourceInput,
) (*mcp.CallToolResult, any, error) {
	claims := t.fileClaims(ctx)
	if ref := strings.TrimSpace(input.Reference); ref != "" {
		id, err := parseResourceReference(ref)
		if err != nil {
			return toolkit.ErrorResult(err.Error()), nil, nil
		}
		res, err := t.resourceWriter.Get(ctx, id, claims)
		// A reference that names nothing the caller can see is an absent file,
		// not a failed call, and it is the same absence an empty address
		// reports (#1690). A script holding a reference in its state and
		// calling get to choose between replace_content and create reads a
		// deleted file as a clean answer; told the call failed, it would file a
		// second copy or stop. A store that could not answer stays an error, so
		// "gone" and "the lookup broke" remain two answers.
		if errors.Is(err, resource.ErrNoSuchResource) {
			return toolkit.JSONResultTyped(resourcebatch.GetAnswer{
				Reference: ref,
				Message: "Nothing is filed under " + ref + ". The file may have been deleted, or it may be " +
					"outside what you can see. Create it with action=create, addressing it by path and filename.",
			})
		}
		if err != nil {
			return toolkit.ErrorResult(err.Error()), nil, nil
		}
		return toolkit.JSONResultTyped(foundAnswer(ctx, res,
			"This is the file "+ref+" names. Its content is not here: read it with fetch."))
	}

	if err := resourcebatch.RequireAddress(input.Path, input.Filename); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	res, uri, err := t.resourceWriter.Locate(ctx, addressOf(input), claims)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if res == nil {
		return toolkit.JSONResultTyped(resourcebatch.GetAnswer{
			URI: uri,
			Message: "Nothing is filed at " + uri + ". Create it with action=create, or pass " +
				"if_exists=replace on a create to write there whether or not a file is already at that address.",
		})
	}
	return toolkit.JSONResultTyped(foundAnswer(ctx, res,
		"This is the file at that address. Its content is not here: read it with fetch, replace it "+
			"with action=replace_content, and delete it with action=delete."))
}

// foundAnswer is what every get that finds a file answers, however the file
// was named (#3247): a caller that looks a file up by its address and creates
// it when absent reads the same top-level reference in both cases.
func foundAnswer(ctx context.Context, res *resource.Resource, message string) resourcebatch.GetAnswer {
	return resourcebatch.GetAnswer{
		Found: true, URI: res.URI, Reference: refscheme.Resource + res.ID, Resource: openedRecord(ctx, res),
		Message: message,
	}
}

// openedRecord is a file as get reports it, with its attributes (#3157).
func openedRecord(ctx context.Context, res *resource.Resource) *resourcebatch.Record {
	r := resourcebatch.RecordOf(res)
	r.Attributes = linkfilter.HeldBy(ctx, linkfilter.KindResource, res.ID)
	return r
}

// handleListResources answers what is filed under a folder.
func (t *Toolkit) handleListResources(
	ctx context.Context, input manageResourceInput,
) (*mcp.CallToolResult, any, error) {
	// Clamped here as well as in the writer, so the offset the result reports
	// is the one the page was actually taken from: a caller told it paged from
	// -3 would ask for the next page from the wrong place.
	offset := max(input.Offset, 0)
	// nil narrows nothing (#3157).
	ids, _, err := input.IDs(ctx, linkfilter.KindResource)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	claims := t.fileClaims(ctx)
	found, total, err := t.resourceWriter.List(ctx, toolkit.ResourceQuery{
		Scope: input.Scope, ScopeID: input.ScopeID, Path: input.Path, IDs: ids,
		Limit: input.Limit, Offset: offset,
	}, claims)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	records := make([]resourcebatch.Record, 0, len(found))
	for i := range found {
		records = append(records, *resourcebatch.RecordOf(&found[i]))
	}
	out := resourcebatch.ListAnswer{
		Path: input.Path, Resources: records, Total: total, Offset: offset,
		Message: fmt.Sprintf("%d of %d files, newest first.", len(records), total),
	}
	if input.Scope != "" {
		out.Attributes = resourcebatch.FolderAttributes(ctx, libraryOf(input, claims), input.Path)
	}
	if out.Path == "" {
		out.Message += " The listing is rooted at the whole library; pass a path to narrow it to one folder."
	} else {
		out.Message += " The listing is rooted at " + out.Path + " and includes everything beneath it."
	}
	if len(records)+offset < total {
		out.Message += fmt.Sprintf(" Pass offset=%d for the next page.", offset+len(records))
	}
	return toolkit.JSONResultTyped(out)
}

// handleDeleteResource removes a file, or refuses while something still points
// at it.
//
// The refusal is the point of the action rather than an obstacle to it: nothing
// in the database stops the delete -- an asset reference and a prompt
// attachment both deliberately outlive the file so the thing that depended on
// it reports the material as missing -- so what would break has to be put to
// whoever is deleting, before the delete.
func (t *Toolkit) handleDeleteResource(
	ctx context.Context, input manageResourceInput,
) (*mcp.CallToolResult, any, error) {
	if wantsBatchDelete(input) {
		return t.handleBatchDeleteResources(ctx, input)
	}
	claims := t.fileClaims(ctx)
	res, errResult := t.resolveResourceTarget(ctx, input, claims)
	if errResult != nil {
		gone, there, err := t.purgeTrashed(ctx, resourcebatch.ForGood(ctx, input.Permanent), input.Reference, claims)
		switch {
		case err != nil:
			return toolkit.ErrorResult(err.Error()), nil, nil
		case !there:
			return errResult, nil, nil
		}
		return deletedFile(resourceDeleteOutput{ResourceID: gone.ID, URI: gone.URI, Filename: gone.Filename, Fate: t.fate(true)})
	}

	reference := knowledgepage.EntityRef{
		TargetType: knowledgepage.RefTargetResource, ResourceID: res.ID,
	}.URN()
	if !input.Force {
		refusal, refused, err := t.refuseDelete(ctx, res, reference)
		if err != nil {
			return toolkit.ErrorResult(err.Error()), nil, nil
		}
		if refused {
			return toolkit.JSONResultTyped(refusal)
		}
	}

	out := resourceDeleteOutput{
		ResourceID: res.ID, URI: res.URI, Filename: res.Filename, Fate: t.fate(resourcebatch.ForGood(ctx, input.Permanent)),
	}
	if input.Force {
		// What the caller chose to break, gathered before the file goes: after
		// the delete the counts are the same rows and there is nothing left to
		// name them against.
		out.Holds, out.TableRegistrations = t.resourceHoldings(ctx, res.ID, reference)
	}
	if err := t.deleteFile(ctx, res.ID, claims, resourcebatch.ForGood(ctx, input.Permanent)); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return deletedFile(out)
}

// deleteFile moves a file to Trash, and with permanent out of it again for
// good, so a content that cannot be removed leaves a file to try again on.
func (t *Toolkit) deleteFile(ctx context.Context, id string, claims resource.Claims, permanent bool) error {
	if _, err := t.resourceWriter.Delete(ctx, id, claims); err != nil {
		return err
	}
	t.dropResourceTables(ctx, id)
	if !permanent {
		return nil
	}
	if _, _, err := t.resourceWriter.Purge(ctx, id, claims); err != nil {
		return fmt.Errorf("the file is in Trash and not yet deleted for good; call this again with permanent=true and its reference: %w", err)
	}
	return nil
}

// purgeTrashed deletes for good the file in Trash a permanent delete names by
// reference, and reports whether it names one the caller may delete.
func (t *Toolkit) purgeTrashed(
	ctx context.Context, permanent bool, reference string, claims resource.Claims,
) (gone *resource.Resource, there bool, err error) {
	id, refErr := parseResourceReference(strings.TrimSpace(reference))
	if !permanent || refErr != nil {
		return nil, false, nil
	}
	return t.resourceWriter.Purge(ctx, id, claims)
}

// refuseDelete gathers what points at the file and builds the refusal.
//
// refused says whether there was anything to refuse, which is what the caller
// acts on: nothing pointing at the file is an answer rather than an absent
// refusal, and it is the ordinary case.
func (t *Toolkit) refuseDelete(
	ctx context.Context, res *resource.Resource, reference string,
) (out resourceDeleteOutput, refused bool, err error) {
	if t.resourceHolds == nil {
		return out, false, errors.New("this deployment cannot establish what depends on a managed resource, " +
			"so a delete cannot say what it would break. Pass force=true to delete anyway. Nothing was deleted")
	}
	holds, err := t.resourceHolds.ResourceHolds(ctx, res.ID)
	if err != nil {
		// Reported rather than absorbed: an empty count would read as "nothing
		// depends on this file", which is the one wrong answer somebody about
		// to delete it must not act on.
		return out, false, fmt.Errorf("could not establish what depends on this file, so it was not deleted. "+
			"Try again, or pass force=true to delete without the check: %w", err)
	}
	regs := t.resourceTables(ctx, reference)
	if !holds.Any() && len(regs) == 0 {
		return out, false, nil
	}

	out = resourceDeleteOutput{
		ResourceID: res.ID, URI: res.URI, Filename: res.Filename,
		Holds: &holds, TableRegistrations: regs,
		Message: resourcebatch.Refusal(reference, holds, queryTableNames(regs)),
	}
	return out, true, nil
}

// resourceHoldings reads both halves of what points at the file, tolerating a
// failed read. It is what a FORCED delete records: the caller has already
// decided, so a count that could not be gathered must not stop them.
func (t *Toolkit) resourceHoldings(
	ctx context.Context, resourceID, reference string,
) (holds *ResourceHolds, regs []TableRegistration) {
	if t.resourceHolds != nil {
		if h, err := t.resourceHolds.ResourceHolds(ctx, resourceID); err == nil && h.Any() {
			holds = &h
		}
	}
	return holds, t.resourceTables(ctx, reference)
}

// resourceTables reads the query-engine tables registered over the file. A
// deployment that cannot register tables has none.
func (t *Toolkit) resourceTables(ctx context.Context, reference string) []TableRegistration {
	if t.tables == nil {
		return nil
	}
	regs, err := t.tables.Tables(ctx, reference)
	if err != nil {
		return nil
	}
	return regs
}

// queryTableNames is the registrations as a sentence lists them: the qualified
// name a query writes, in the order they were reported.
func queryTableNames(regs []TableRegistration) []string {
	names := make([]string, 0, len(regs))
	for _, reg := range regs {
		names = append(names, reg.QueryTable)
	}
	return names
}

// dropResourceTables takes down the tables registered over a deleted file. A
// table over a file that is gone answers queries from a location nothing owns,
// which is the state the drop exists to prevent; it is best-effort by contract,
// because the file is already gone and an unrelated query-engine outage must
// not read as a broken delete.
func (t *Toolkit) dropResourceTables(ctx context.Context, resourceID string) {
	if t.tables == nil {
		return
	}
	t.tables.DropResourceTables(ctx, resourceID)
}

// resolveResourceTarget settles which file an action names, by reference or by
// address, and reports the first thing wrong in the caller's own vocabulary.
func (t *Toolkit) resolveResourceTarget(
	ctx context.Context, input manageResourceInput, claims resource.Claims,
) (*resource.Resource, *mcp.CallToolResult) {
	if ref := strings.TrimSpace(input.Reference); ref != "" {
		id, err := parseResourceReference(ref)
		if err != nil {
			return nil, toolkit.ErrorResult(err.Error())
		}
		res, err := t.resourceWriter.Get(ctx, id, claims)
		if err != nil {
			return nil, toolkit.ErrorResult(err.Error())
		}
		return res, nil
	}
	if err := resourcebatch.RequireAddress(input.Path, input.Filename); err != nil {
		return nil, toolkit.ErrorResult(err.Error())
	}
	res, uri, err := t.resourceWriter.Locate(ctx, addressOf(input), claims)
	if err != nil {
		return nil, toolkit.ErrorResult(err.Error())
	}
	if res == nil {
		return nil, toolkit.ErrorResult("there is no managed resource at " + uri +
			" that you can see. Nothing was deleted.")
	}
	return res, nil
}

// deletedFile answers a delete that was made, saying what it took with it.
func deletedFile(out resourceDeleteOutput) (*mcp.CallToolResult, any, error) {
	var broke []string
	if out.Holds != nil {
		broke = out.Holds.Describe()
	}
	out.Deleted, out.Message = true, resourcebatch.Deleted(out.Fate, out.URI, out.ResourceID, broke, queryTableNames(out.TableRegistrations))
	return toolkit.JSONResultTyped(out)
}

// addressOf reads the address half of the tool's input.
func addressOf(input manageResourceInput) toolkit.ResourceAddress {
	return toolkit.ResourceAddress{
		Scope: input.Scope, ScopeID: input.ScopeID, Path: input.Path, Filename: input.Filename,
	}
}
