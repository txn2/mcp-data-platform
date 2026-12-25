package pathtemplate

import "github.com/getkin/kin-openapi/openapi3"

// Methods are the methods of an operation, in the one order every reader of a
// path goes through them.
var Methods = []struct {
	Method string
	Get    func(*openapi3.PathItem) *openapi3.Operation
}{
	{"GET", func(p *openapi3.PathItem) *openapi3.Operation { return p.Get }},
	{"POST", func(p *openapi3.PathItem) *openapi3.Operation { return p.Post }},
	{"PUT", func(p *openapi3.PathItem) *openapi3.Operation { return p.Put }},
	{"DELETE", func(p *openapi3.PathItem) *openapi3.Operation { return p.Delete }},
	{"PATCH", func(p *openapi3.PathItem) *openapi3.Operation { return p.Patch }},
	{"HEAD", func(p *openapi3.PathItem) *openapi3.Operation { return p.Head }},
}

// SynthesizedID is the ID of an operation that declares none. method is in
// upper case and rawPath as the document has it. The ID api_discover lists and
// the label of a metric are both made here, so they are the same.
func SynthesizedID(method, rawPath string) string {
	return method + " " + rawPath
}

// OperationID is the ID op declares, or its SynthesizedID.
func OperationID(op *openapi3.Operation, method, rawPath string) string {
	if op.OperationID != "" {
		return op.OperationID
	}
	return SynthesizedID(method, rawPath)
}

// Listable reports whether m, in upper case, is one of Methods. A router also
// matches OPTIONS, TRACE and CONNECT, and an ID made for one of those would be
// a metric label that no operation in a list has.
func Listable(m string) bool {
	for _, pm := range Methods {
		if pm.Method == m {
			return true
		}
	}
	return false
}

// Walk calls fn for every operation of doc.
func Walk(doc *openapi3.T, fn func(method, path string, op *openapi3.Operation)) {
	if doc == nil || doc.Paths == nil {
		return
	}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		for _, m := range Methods {
			if op := m.Get(item); op != nil {
				fn(m.Method, path, withPathParameters(op, item.Parameters))
			}
		}
	}
}

// withPathParameters is op with the parameters its path declares for all of
// its operations. One the operation declares itself wins (#3425).
func withPathParameters(op *openapi3.Operation, shared openapi3.Parameters) *openapi3.Operation {
	if len(shared) == 0 {
		return op
	}
	merged := *op
	merged.Parameters = append(openapi3.Parameters{}, op.Parameters...)
	for _, p := range shared {
		if p != nil && p.Value != nil && op.Parameters.GetByInAndName(p.Value.In, p.Value.Name) == nil {
			merged.Parameters = append(merged.Parameters, p)
		}
	}
	return &merged
}
