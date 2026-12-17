package apigateway

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bodydecode"
	"github.com/txn2/mcp-data-platform/internal/soap"
)

// Decode modes a caller may ask for on api_invoke_endpoint. They are the
// values of the `decode` input and the values the tool schema enumerates.
const (
	// DecodeAuto is the default: JSON when the response says JSON, a
	// parsed XML tree when the catalog declares an XML response for the
	// operation, and the raw text otherwise.
	DecodeAuto = "auto"
	// DecodeJSON parses the body as JSON whatever it claims to be.
	DecodeJSON = "json"
	// DecodeXML parses the body as XML whatever it claims to be.
	DecodeXML = "xml"
	// DecodeText returns the body as a string, parsing nothing.
	DecodeText = "text"
)

// A mode outside this set never reaches the toolkit: `decode` is declared as an
// enum on the tool's input schema (internal/apischema) and the SDK refuses an unknown
// value against it, naming the four. There is deliberately no second check
// here, and no REST shim path around it -- gatewayhttp's invokeRequest carries
// a fixed subset of the input that does not include decode.

// responseDecoder turns a response body into the value the tool returns.
//
// It carries the two facts the decision needs beyond the body itself: what the
// caller asked for, and what the catalog says the operation answers with. The
// response Content-Type arrives per call because only the response has it.
type responseDecoder struct {
	// mode is the caller's `decode` input, empty meaning auto.
	mode string
	// declaredXML records that the resolved operation declares an XML
	// media type on a success response. It is what lets auto mode decode a
	// SOAP or WebDAV answer without the caller passing anything, while a
	// catalog-less connection keeps returning the raw text it always has.
	declaredXML bool
	// soapOperation records that the operation is a SOAP one. It does two
	// things: it makes auto mode read an XML response without the catalog
	// having declared one, because a SOAP operation answers XML by
	// definition, and it makes the decoded tree worth checking for a
	// soap:Fault. Both are confined to auto and the XML branch, so a caller
	// who pinned decode=text gets the text they asked for.
	soapOperation bool
}

// newResponseDecoder resolves what this call's response will be read as.
//
// The catalog is consulted only for a caller that did not pin the mode: a
// declared media type cannot change what an explicit decode asked for, and
// resolving it is a path match against every spec of the connection on a call
// whose answer is already known.
func newResponseDecoder(in InvokeInput, specs map[string]*specState) responseDecoder {
	d := responseDecoder{
		mode:          in.Decode,
		soapOperation: resolveSOAPOperation(specs, in.Method, in.Path) != nil,
	}
	if in.Decode == "" || in.Decode == DecodeAuto {
		d.declaredXML = resolveDeclaresXMLResponse(specs, in.Method, in.Path)
	}
	return d
}

// decoded is the outcome of one decode: the body value, whether it came back
// as JSON (which is the only shape the pagination probe understands), and the
// note to put on the output when a decode the caller asked for did not work.
type decoded struct {
	body any
	json bool
	xml  bool // body is an XML tree
	note string
	// fault is a soap:Fault's own message, empty when the response is not
	// one. It becomes InvokeOutput.Error, which is what the audit record
	// and the caller read the failure by.
	fault string
}

// decode parses a response body according to the mode, the response
// Content-Type and the catalog.
//
// A parse failure never loses the body: the raw text is returned and the
// reason is carried as a note, because a caller that asked for XML and got an
// HTML error page is better served by seeing the page than by an empty tree.
func (d responseDecoder) decode(contentType string, body []byte) decoded {
	if len(body) == 0 {
		return decoded{}
	}
	switch d.effectiveMode(contentType) {
	case DecodeJSON:
		v, ok, note := bodydecode.JSON(body, d.mode == DecodeJSON)
		return decoded{body: v, json: ok, note: note}
	case DecodeXML:
		v, root, note := bodydecode.XML(body)
		out := decoded{body: v, xml: root != nil, note: note}
		if d.soapOperation && root != nil {
			if fault, isFault := soap.FaultFromTree(root); isFault {
				out.fault = fault.Message()
			}
		}
		return out
	default:
		return decoded{body: string(body)}
	}
}

// effectiveMode resolves auto against the response and the catalog. An
// explicit mode is returned unchanged, so a caller can always overrule both.
//
// Auto reads JSON exactly where it always did — the response says JSON — and
// reads XML only where the catalog declared it, never on the Content-Type
// alone. A connection with no catalog, and every WebDAV route the gateway
// already serves, therefore returns the same string body it returned before
// this existed; opting in is a catalog entry or the `decode` input.
func (d responseDecoder) effectiveMode(contentType string) string {
	if d.mode != "" && d.mode != DecodeAuto {
		return d.mode
	}
	mediaType := bodydecode.MediaType(contentType)
	if strings.Contains(mediaType, "json") {
		return DecodeJSON
	}
	if (d.declaredXML || d.soapOperation) && (mediaType == "" || bodydecode.IsXML(mediaType)) {
		return DecodeXML
	}
	return DecodeText
}

// resolveDeclaresXMLResponse reports whether the catalog operation this
// request resolves to declares an XML media type on a success response.
//
// It is the response-side twin of resolveDeclaredContentTypes and matches the
// operation the same way, through the same path index and the same WebDAV
// route table, so the media type the decoder acts on and the operation_id the
// metrics label always come from one operation.
func resolveDeclaresXMLResponse(specs map[string]*specState, method, path string) bool {
	if len(specs) == 0 {
		return false
	}
	path = stripQueryAndFragment(path)
	upperMethod := strings.ToUpper(method)
	for _, st := range specs {
		for _, ct := range successResponseContentTypes(st, upperMethod, path) {
			if bodydecode.IsXML(strings.ToLower(ct)) {
				return true
			}
		}
	}
	return false
}

// successResponseContentTypes returns the media types one spec declares for
// the operation's success responses.
func successResponseContentTypes(st *specState, method, path string) []string {
	if st == nil || st.doc == nil || st.doc.Paths == nil {
		return nil
	}
	item := findMostSpecificPathMatch(st, path)
	if item == nil {
		return nil
	}
	op := operationForMethod(item, method)
	if op == nil || op.Responses == nil {
		return nil
	}
	return bodydecode.SuccessContentTypes(op.Responses)
}
