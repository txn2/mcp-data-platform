package portal

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// unlimitedContentRef bounds a stored file read as content on a deployment that
// sets no content size.
const unlimitedContentRef = 64 << 20

// ContentFiles reads a managed resource as text, as the caller (#2962). A file
// the caller cannot read answers as one that does not exist.
type ContentFiles func(ctx context.Context, ref string, limit int64) (string, error)

// SetContentFiles binds what content_ref is read through; nil is a deployment
// with no resource library.
func (t *Toolkit) SetContentFiles(f ContentFiles) { t.contentFiles = f }

// contentFrom is the content a write carries: its own, or the file content_ref
// names.
//
// A file's text is read in the canonical reference form, as content sent in
// the call is (#2995): the tool-call middleware rewrites the deployment's
// display scheme in a call's arguments to mcp:, but bytes PUT to an upload
// link are stored as sent, so a file written with <scheme>:// references would
// otherwise be saved naming references the declared ones never match.
func (t *Toolkit) contentFrom(ctx context.Context, content, ref string, structured bool) (string, error) {
	switch {
	case ref == "":
		return content, nil
	case content != "" || structured:
		return "", errors.New("pass content or content_ref, not both")
	case t.contentFiles == nil:
		return "", errors.New("this deployment has no resource library to read content_ref from; send content")
	}
	limit := int64(t.maxContentSize)
	if limit <= 0 {
		limit = unlimitedContentRef
	}
	text, err := t.contentFiles(ctx, ref, limit)
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", errors.New("the file content_ref names is empty")
	}
	return refscheme.Canon(text), nil
}

// saveAssetFrom is save_asset: handleSaveAsset once the content is in hand.
func (t *Toolkit) saveAssetFrom(ctx context.Context, req *mcp.CallToolRequest, input saveAssetInput) (*mcp.CallToolResult, any, error) {
	text, err := t.contentFrom(ctx, input.Content, input.ContentRef, input.contentStructured)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	input.Content = text
	return t.handleSaveAsset(ctx, req, input)
}

// updateFrom is manage_asset's update: handleUpdate once the content is in hand.
func (t *Toolkit) updateFrom(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	text, err := t.contentFrom(ctx, input.Content, input.ContentRef, input.contentStructured)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	input.Content = text
	return t.handleUpdate(ctx, input)
}
