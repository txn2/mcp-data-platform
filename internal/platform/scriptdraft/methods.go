package scriptdraft

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// ToolkitLister is the live toolkit registry. The resolver below asks it at the
// moment it classifies a call rather than holding a toolkit resolved at
// assembly: connections are added, reloaded and removed while the platform
// runs, and a barrier reading a snapshot would classify against a catalog that
// has moved on. It is the same reason a provenance capture takes the registry.
type ToolkitLister interface {
	All() []registry.Toolkit
}

// apiMethodLookup is the half of the api gateway toolkit a write barrier needs:
// what HTTP method an operation id sends. It is declared here rather than
// imported so this package does not depend on a toolkit to name one method of
// it; pkg/toolkits/apigateway implements it.
type apiMethodLookup interface {
	MethodForOperation(connection, spec, operationID string) (method string, ok bool)
}

// ClassifierOver builds the classifier a draft's write barrier decides with,
// over the deployment's live toolkits (#1664).
//
// It exists here, rather than at each composition root, because both surfaces
// that reach a draft need it and exactly one of them may decide what it is: the
// manage_script tool an agent calls and the editor its owner works in.
//
// A deployment with no api gateway resolves nothing through it, and a call
// addressed by operation id is then classified as a write like anything else
// the table cannot read.
func ClassifierOver(toolkits ToolkitLister) toolwrite.Classifier {
	if toolkits == nil {
		return toolwrite.Classifier{}
	}
	return toolwrite.Classifier{
		ResolveMethod: func(connection, spec, operationID string) (string, bool) {
			for _, tk := range toolkits.All() {
				lookup, ok := tk.(apiMethodLookup)
				if !ok {
					continue
				}
				if method, resolved := lookup.MethodForOperation(connection, spec, operationID); resolved {
					return method, true
				}
			}
			return "", false
		},
	}
}

// apiOperations is the half of the api gateway toolkit that resolves what an
// api_invoke_endpoint call sends.
type apiOperations interface {
	ResolveOperationID(ctx context.Context, connection, method, path string) string
	ResolveOperationRequest(ctx context.Context, connection, operationID, spec string, pathParams map[string]string) (method, path string, ok bool)
}

// WithReadOperations returns the Runner whose drafts make the api operations
// an administrator marked as only reading (#2921). It follows WithToolkits.
func (r *Runner) WithReadOperations(marks *apireadop.Store, toolkits ToolkitLister) *Runner {
	if r == nil || marks == nil || marks.DB == nil || toolkits == nil {
		return r
	}
	r.classifier.OnlyReads = func(args map[string]any) bool {
		ctx := context.Background()
		ops := apiToolkit(toolkits)
		method, path, ok := requestOf(ctx, ops, args)
		if !ok {
			return false
		}
		var name apireadop.Namer
		if ops != nil {
			name = ops.ResolveOperationID
		}
		return marks.Reads(ctx, name, text(args["connection"]), method, path)
	}
	return r
}

// apiToolkit is the live api gateway toolkit, nil with none.
func apiToolkit(toolkits ToolkitLister) apiOperations {
	for _, tk := range toolkits.All() {
		if ops, ok := tk.(apiOperations); ok {
			return ops
		}
	}
	return nil
}

// requestOf is the method and path a call sends, however it addresses them.
func requestOf(ctx context.Context, ops apiOperations, args map[string]any) (method, path string, ok bool) {
	id := text(args["operation_id"])
	method, path = strings.TrimSpace(text(args["method"])), text(args["path"])
	if id == "" {
		return method, path, method != "" && path != ""
	}
	if ops == nil || method != "" || path != "" {
		return "", "", false
	}
	params := map[string]string{}
	given, _ := args["path_params"].(map[string]any)
	for k, v := range given {
		s, isText := v.(string)
		if !isText {
			return "", "", false
		}
		params[k] = s
	}
	return ops.ResolveOperationRequest(ctx, text(args["connection"]), id, text(args["spec"]), params)
}

func text(v any) string {
	s, _ := v.(string)
	return s
}
