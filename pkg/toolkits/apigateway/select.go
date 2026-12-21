package apigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/bodyfind"
	"github.com/txn2/mcp-data-platform/internal/bodyselect"
)

// metaSelectedPerItem is the _meta key a result carries InvokeOutput's
// selectedPerItem under, from the call to FitResult.
const metaSelectedPerItem = "api_selected_per_item"

// selectedNoNext is why a cut selection has no next_arguments.
const selectedNoNext = "What select gives is not one value for each item of the response's list, so paging does not read on from it: " +
	"select fewer fields, or ask the upstream for a smaller page."

// selectNotApplied ends the hint of a body the read cap cut.
const selectNotApplied = ". select was not applied: it reads the whole response, so ask the upstream for a smaller page to use it"

// compileSelect compiles a call's select, or returns nil when it sends none.
func compileSelect(ctx context.Context, in InvokeInput) (*bodyselect.Selector, error) {
	selector, err := bodyselect.New(ctx, in.Select)
	if err != nil {
		return nil, err
	}
	if selector != nil && in.Decode == DecodeText {
		return nil, errors.New(bodyselect.ErrorPrefix + "it reads a parsed body, and decode \"text\" asks for the body unparsed; send one of them")
	}
	return selector, nil
}

// compileReads compiles what a call reads its response with: its select, and
// its find or pattern. Each is nil when it sends none.
func compileReads(ctx context.Context, in InvokeInput) (*bodyselect.Selector, *bodyfind.Finder, error) {
	selector, err := compileSelect(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	finder, err := bodyfind.New(ctx, in.Find, in.Pattern)
	if err != nil {
		return nil, nil, err
	}
	return selector, finder, nil
}

// rawRefusal is why a call cannot run on the raw passthrough route, which
// streams the body unread, or empty when it can.
func rawRefusal(in InvokeInput) string {
	switch {
	case in.Paginate != nil:
		return "paginate is not available on the raw passthrough route; call api_invoke_endpoint through the enveloped route or api_export"
	case in.Select != "":
		return bodyselect.ErrorPrefix + "not available on the raw passthrough route, which streams the body unread; use the enveloped route or api_export"
	case in.Find != "" || in.Pattern != "":
		return bodyfind.ErrorPrefix + "not available on the raw passthrough route, which streams the body unread; use the enveloped route"
	}
	return ""
}

// selectable is the body select is applied to: the XML tree the decoder read,
// or the JSON of the body, whatever type the upstream gave it. Numbers are as
// written.
func selectable(dec decoded, raw []byte) (any, error) {
	if dec.xml {
		return dec.body, nil
	}
	return bodyselect.Parse(raw)
}

// applySelect puts what the call's select gives in place of the body. An
// answer that is not a 2xx, a soap:Fault and an empty body are left as they
// are: they are the upstream's account of what happened.
func (p execParams) applySelect(out *InvokeOutput, dec decoded, raw []byte) error {
	if p.selector == nil || !successful(out.Status) || dec.fault != "" || len(raw) == 0 {
		return nil
	}
	body, err := selectable(dec, raw)
	if err != nil {
		return afterAnswer(out.Status, err)
	}
	got, err := p.selector.Body(p.req.Context(), body, bodyselect.Size{Read: int64(len(raw)), Most: readLimit(p.maxBytes)})
	if err != nil {
		return afterAnswer(out.Status, err)
	}
	out.Body, out.SelectedBytes, out.selectedPerItem = got.Value, &got.Bytes, got.PerItem
	if got.Value == nil {
		out.Body = json.RawMessage("null") // a field that holds null is answered, not left out (#3122)
	}
	// The empty-result hint says a missing name gives null; where every name
	// select read is in the response, the null is the field's own.
	if out.SelectNote = p.selector.MissingNote(); out.SelectNote != "" {
		out.Hint = got.Note()
	}
	return nil
}

// applyFind puts the matches of the call's find or pattern in place of the
// body (#3118), before the answer is fitted, so the cut cannot lose one.
func applyFind(out *InvokeOutput, finder *bodyfind.Finder) {
	if finder == nil || out.Binary != nil { // a body left out was not searched
		return
	}
	found := finder.Search(out.Body)
	out.Body = nil
	out.Matches, out.MatchesTotal, out.MatchesNote = found.Matches, found.Total, found.Note()
}

// afterAnswer says that the call select failed on was made: sending it again
// repeats whatever it did.
func afterAnswer(status int, err error) error {
	return fmt.Errorf("the upstream answered %d, so the request was made, and its response is not returned: %w", status, err)
}

// selectPage is the walk's side of select: what it gives for one page. nil
// when the call sends none.
func selectPage(inv invocation, read *int64) func(context.Context, []byte) ([]json.RawMessage, error) {
	if inv.selector == nil {
		return nil
	}
	return func(ctx context.Context, body []byte) ([]json.RawMessage, error) {
		if read != nil {
			*read += int64(len(body))
		}
		return inv.selector.Page(ctx, body, readLimit(inv.cfg.MaxResponseBytes))
	}
}

// selected is the response an export writes and its declared type: what
// select gives for it, as JSON, or the response as it is when the call sends
// no select or the upstream did not answer with a 2xx. A selected response is
// read whole, under the connection's read cap and the memory budget.
func (a runExportArgs) selected(ctx context.Context, resp *http.Response) (contentType string, body io.Reader, err error) {
	declared := resp.Header.Get(headerContentType)
	if a.selector == nil || !successful(resp.StatusCode) {
		return declared, resp.Body, nil
	}
	readCap := readLimit(a.cfg.MaxResponseBytes)
	reserved, ok := reserveBodyBudget(a.budget, resp.ContentLength, readCap)
	if !ok {
		return "", nil, &budgetError{
			limit: a.budget.Max(), requested: reserved, inUse: a.budget.InUse(),
			connection: a.cfg.ConnectionName, path: a.in.Path,
		}
	}
	defer a.budget.Release(reserved)
	raw, truncated, err := readBody(resp.Body, readCap)
	if err != nil {
		return "", nil, fmt.Errorf("reading upstream response: %s", scrubTransportError(ctx, err))
	}
	if truncated {
		return "", nil, afterAnswer(resp.StatusCode, fmt.Errorf(bodyselect.ErrorPrefix+
			"it reads the whole response, and this one is past the connection's max_response_bytes (%d); export it without select, or ask the upstream for less", readCap))
	}
	tree, err := selectable(newResponseDecoder(exportInvokeInput(a.in), a.specs).decode(declared, raw), raw)
	if err != nil {
		return "", nil, afterAnswer(resp.StatusCode, err)
	}
	doc, err := a.selector.Document(ctx, tree, bodyselect.Size{Read: int64(len(raw)), Most: readCap})
	if err != nil {
		return "", nil, afterAnswer(resp.StatusCode, err)
	}
	return applicationJSON, bytes.NewReader(doc), nil
}
