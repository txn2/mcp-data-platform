package audit

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// attributesKey is the argument a tool sets or filters an item's attributes
// with (#3156), an object or a string of JSON holding one.
const attributesKey = "attributes"

// workItemsKey is the list of work items a manage_project call makes or
// changes, each with attributes of its own (#3711): a list, or a string of JSON
// holding one.
const workItemsKey = "work_items"

// A call through an API connection names the operation by one of these.
const (
	pathKey      = "path"
	operationKey = "operation_id"
)

// attributeRoutes are the platform's own routes whose request carries
// attribute values, as a call through an API connection names them.
var attributeRoutes = []string{"/item-attributes", "/attribute-value-id", "/attribute-matches", "/attribute-work", "/portal/projects", "/portal/work", "/portal/search"}

// attributeValueKeys are what those routes carry a value under, beside
// attributes: a value to name, and a filter written in the query.
var attributeValueKeys = map[string]bool{"value": true, "attr": true}

// attributeName is the form of a group's or an attribute's key, and of the two
// joined.
var attributeName = regexp.MustCompile(`^[a-z0-9-]{1,90}(\.[a-z0-9-]{1,90})?$`)

// withoutAttributeValues keeps the names of the attributes a call sets or
// filters by and none of the values (#3156): an email address, a phone number
// or a rate is read from the item, by whoever may, and never from the log.
func withoutAttributeValues(params map[string]any) map[string]any {
	if v, sent := params[attributesKey]; sent {
		params[attributesKey] = attributeNames(v)
	}
	if v, sent := params[workItemsKey]; sent {
		params[workItemsKey] = withoutValuesInEach(v)
	}
	if !namesRoute(params, attributeRoutes) {
		return params
	}
	for k, v := range params {
		if k != pathKey && k != operationKey {
			params[k] = withoutValuesIn(v)
		}
	}
	if path, ok := params[pathKey].(string); ok {
		params[pathKey], _, _ = strings.Cut(path, "?")
	}
	return params
}

// withoutValuesInEach is a list of work items without the attribute values in
// them. Text that is no list of JSON is replaced whole: a value may be in it.
func withoutValuesInEach(v any) any {
	if text, isText := v.(string); isText {
		var doc []any
		if json.Unmarshal([]byte(text), &doc) != nil {
			return redactedSentinel
		}
		v = doc
	}
	entries, ok := v.([]any)
	if !ok {
		return withoutValuesIn(v)
	}
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = withoutValuesIn(e)
	}
	return out
}

// namesRoute reports whether a call through an API connection is to one of the
// platform's own routes, by its path or its operation, in any spelling the
// platform answers. A {} in a route stands for whatever is written there.
func namesRoute(params map[string]any, routes []string) bool {
	for _, key := range []string{pathKey, operationKey} {
		written, _ := params[key].(string)
		path := pathtemplate.ReadAddress(written).Path
		for _, spelled := range append(pathtemplate.Readings(path), path, written) {
			if slices.ContainsFunc(routes, func(r string) bool { return holdsRoute(spelled, r) }) {
				return true
			}
		}
	}
	return false
}

func holdsRoute(path, route string) bool {
	for part := range strings.SplitSeq(route, "{}") {
		_, rest, found := strings.Cut(path, part)
		if !found {
			return false
		}
		path = rest
	}
	return true
}

// withoutValuesIn is a request's body or query, an object or a string of
// JSON, without the attribute values in it.
func withoutValuesIn(v any) any {
	if text, isText := v.(string); isText {
		var doc map[string]any
		if json.Unmarshal([]byte(text), &doc) != nil {
			return v
		}
		v = doc
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, inner := range m {
		switch {
		case k == attributesKey:
			out[k] = attributeNames(inner)
		case attributeValueKeys[k]:
			out[k] = redactedSentinel
		default:
			out[k] = inner
		}
	}
	return out
}

// attributeNames is what a call sends as attributes with every value
// replaced: {"client-project": {"email": "[REDACTED]"}}. Anything not in the
// form the argument takes is replaced whole.
func attributeNames(v any) any {
	if text, isText := v.(string); isText {
		var doc any
		if json.Unmarshal([]byte(text), &doc) != nil {
			return redactedSentinel
		}
		v = doc
	}
	groups, ok := v.(map[string]any)
	if !ok {
		return redactedSentinel
	}
	out := make(map[string]any, len(groups))
	for k, inner := range groups {
		out[nameOrNothing(k)] = redactedSentinel
		of, isMap := inner.(map[string]any)
		if !isMap {
			continue
		}
		names := make(map[string]any, len(of))
		for name := range of {
			names[nameOrNothing(name)] = redactedSentinel
		}
		out[nameOrNothing(k)] = names
	}
	return out
}

// nameOrNothing is a key when it has an attribute name's form: anything else
// may be a value sent in a name's place.
func nameOrNothing(k string) string {
	if attributeName.MatchString(k) {
		return k
	}
	return redactedSentinel
}
