package apigateway

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/inlinefit"
	"github.com/txn2/mcp-data-platform/internal/listcut"
	"github.com/txn2/mcp-data-platform/internal/pagenext"
	"github.com/txn2/mcp-data-platform/internal/pagewalk"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// fitToBudget holds a result to a model client's context budget and
// returns the rendering to hand back, or false when no cut fits and the
// result is left whole. Re-encoding compactly is tried first (#1606), then a
// list cut on its items (#1915), then a prefix cut (#1587). A walk's merged
// body already stopped at the budget, so it is only re-encoded.
func fitToBudget(out *InvokeOutput, in InvokeInput, budget int, hasExport bool, plan *pagenext.Plan) ([]byte, bool) {
	text, ok := inlinefit.RenderWithin(out, budget)
	if ok || out.WalkStats != nil || out.Body == nil {
		return text, ok
	}
	if text, ok := fitList(out, in, budget, hasExport, plan); ok {
		return text, true
	}
	if text, ok := fitInner(out, in, budget, hasExport); ok {
		return text, true
	}
	return fitPrefix(out, in, budget, hasExport)
}

// fitList cuts a list body on its items. It reports false, leaving out as
// it found it, when the body carries no list or not even one item fits.
func fitList(out *InvokeOutput, in InvokeInput, budget int, hasExport bool, plan *pagenext.Plan) ([]byte, bool) {
	whole := *out
	var text []byte
	render := func(c listcut.Cut) bool {
		applyCut(out, in, c, budget, hasExport)
		var fits bool
		text, fits = inlinefit.RenderWithin(out, budget)
		return fits
	}
	request, paging := pagedBy(in, plan)
	if out.SelectedBytes != nil && !out.selectedPerItem {
		paging = nil
	}
	if _, ok := listcut.Fit(whole.Body, request, paging, render); !ok {
		*out = whole
		return nil, false
	}
	return text, true
}

// pagedBy is the parameters a plan advances, as the caller sent them: the
// query, or the fields of the body (#3004). A body that is no JSON object has
// none to advance, so there is no plan for it. A {{secret:<name>}} in either
// is as written: the value is filled in on a copy, when the request is sent.
func pagedBy(in InvokeInput, plan *pagenext.Plan) (map[string]any, *pagenext.Plan) {
	if plan == nil || !plan.InBody {
		return pathtemplate.AllParams(in.rawQuery, in.Query), plan
	}
	body, ok := pagewalk.BodyObject(in.Body)
	if !ok && in.Body != nil {
		return pathtemplate.AllParams(in.rawQuery, in.Query), nil
	}
	return body, plan
}

// written is the call with its path as the caller wrote it, the query back
// after it.
func (in InvokeInput) written() InvokeInput {
	in.Path, in.rawQuery = in.writtenPath(), ""
	return in
}

// fitInner cuts the list a list body's first item holds, when not even that
// item fits (#3015). It reports false, leaving out as it found it, when there
// is no such list or not even one of its elements fits.
func fitInner(out *InvokeOutput, in InvokeInput, budget int, hasExport bool) ([]byte, bool) {
	whole, exportTool := *out, ""
	if hasExport {
		exportTool = exportToolName
	}
	var text []byte
	if _, ok := listcut.FitInner(whole.Body, func(c listcut.Cut, inner listcut.Inner) bool {
		*out = whole
		applyCut(out, in, c, budget, hasExport)
		out.Hint = inner.Hint(c.Shown, budget, exportTool)
		var fits bool
		text, fits = inlinefit.RenderWithin(out, budget)
		return fits
	}); !ok {
		*out = whole
		return nil, false
	}
	return text, true
}

// applyCut sets the output to a list cut: the body, the count, the call
// that reads on, the export call, and the hint naming them. The response's
// own pagination signal points past the whole page, so following it would
// skip the items cut; it is dropped, and next_arguments is the way on.
func applyCut(out *InvokeOutput, in InvokeInput, c listcut.Cut, budget int, hasExport bool) {
	out.Body = c.Body
	out.BodyTruncated = true
	out.Pagination = nil
	out.BodyItems = &listcut.Count{Shown: c.Shown, Total: c.Total}
	out.NextArguments = nil
	if c.Next != nil {
		next := in.written()
		if c.InBody {
			next.Body = c.Next
		} else {
			next = in
			next.rawQuery, next.Query = pathtemplate.SplitParams(in.rawQuery, c.Next)
			next = next.written()
		}
		out.NextArguments = &next
	}
	out.ExportArguments = nil
	exportTool := ""
	if hasExport {
		out.ExportArguments = exportArguments(in, out)
		exportTool = exportToolName
	}
	steer := c
	if out.SelectedBytes != nil && !out.selectedPerItem {
		steer.NoNext = selectedNoNext
	}
	out.Hint = listcut.Hint(steer, budget, ToolInvokeEndpoint, exportTool)
}

// fitPrefix cuts any other body to the longest prefix of its text that
// fits, flags it, and steers to api_export (#1587, #1606).
func fitPrefix(out *InvokeOutput, in InvokeInput, budget int, hasExport bool) ([]byte, bool) {
	body := inlinefit.BodyText(out.Body)
	setBody := func(s string) { out.Body = s }
	if !out.BodyTruncated {
		out.BodyTruncated = true
		size := out.BodyBytes
		if out.SelectedBytes != nil {
			size = *out.SelectedBytes
		}
		out.Hint = contextBudgetHint(budget, size)
	}
	steerToExport(out, in, hasExport)
	text := inlinefit.Fit(out, budget, body, setBody)
	// What is left past the budget is not the body -- an echoed request
	// body, say -- so there is no cut of this shape that fits.
	return text, len(text) <= budget
}

// contextBudgetHint is the steer on a body cut to a prefix by a model
// client's context budget. The budget bounds the rendered tool result, so
// the hint does not quote it as a count of body bytes returned (#1606).
func contextBudgetHint(budget int, bodyBytes int64) string {
	return fmt.Sprintf("response of %d bytes exceeded this client's context budget on a tool result (%d, tools.result_budget); "+
		"the body is cut to fit it. Use api_export with export_arguments plus a name to stream the whole response into a "+
		"portal asset (no model-context cost)", bodyBytes, budget)
}

// exportArguments is the api_export call that streams the same call into
// an asset, in the form the caller used (operation_id or method+path); the
// inline timeout is dropped because api_export has its own. A select that was
// not applied to out is dropped too: the body was past what select reads, or
// the answer was not a success, and an export would meet the same.
func exportArguments(in InvokeInput, out *InvokeOutput) *InvokeInput {
	in = in.written()
	if in.OperationID != "" {
		in.Method, in.Path = "", ""
	}
	in.TimeoutSeconds = 0
	if out.SelectedBytes == nil {
		in.Select = ""
	}
	return &in
}

// pagingPlan is how the operation a call invoked continues after a cut,
// read from the query parameters its spec declares, or from the fields of its
// JSON request body when it pages by those. nil when the
// connection has no spec for it, or it declares no paging the gateway can
// advance.
func (t *Toolkit) pagingPlan(in InvokeInput, resolvedPath string) *pagenext.Plan {
	c, ok := t.lookup(in.Connection)
	if !ok || len(c.specs) == 0 {
		return nil
	}
	method, path := in.Method, in.Path
	if in.OperationID != "" {
		match, _ := resolveOperation(c.specs, in.OperationID, in.Spec)
		if match == nil {
			return nil
		}
		method, path = match.method, resolvedPath
	}
	return declaredPaging(c.specs, strings.ToUpper(method), stripQueryAndFragment(path))
}

// declaredPaging is the paging the operation at method and path declares: in
// its query parameters, its path item's included, else in its JSON body. nil
// when it declares neither.
func declaredPaging(specs map[string]*specState, method, path string) *pagenext.Plan {
	for _, st := range specs {
		if st == nil || st.doc == nil || st.doc.Paths == nil {
			continue
		}
		item := findMostSpecificPathMatch(st, path)
		if item == nil {
			continue
		}
		if op := operationForMethod(item, method); op != nil {
			plan, ok := pagenext.Detect(pagenext.FromOpenAPI(item.Parameters, op.Parameters))
			if !ok {
				plan, ok = pagenext.DetectBody(pagenext.FromRequestBody(op.RequestBody))
			}
			if !ok {
				return nil
			}
			return &plan
		}
	}
	return nil
}
