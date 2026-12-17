package search

import (
	"context"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// includeParts marks a fetch of a dataset as reading only the parts include
// names (#3111), returning the refusal a caller is shown when include is given
// for another kind of reference or names a part a dataset record does not have.
func includeParts(ctx context.Context, ref string, include []string) (scoped context.Context, refusal string) {
	if len(include) == 0 {
		return ctx, ""
	}
	if r, err := catalog.ParseRef(ref); err != nil || r.Kind != catalog.KindDataset {
		return ctx, "include reads parts of a dataset record: give it with an mcp:dataset:(kind,connection,path) reference, or leave it out"
	}
	ctx, err := knowledge.WithDatasetParts(ctx, include)
	if refused, ok := knowledge.AsRefused(err); ok {
		return ctx, refused.Msg
	}
	return ctx, ""
}
