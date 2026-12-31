// Package callsent is what a recorded request to an API sent: the values the
// person who publishes it is shown, and that are kept with the example when
// they say so.
package callsent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Values are what a call sends.
type Values struct {
	Path    map[string]string `json:"path_params,omitempty"`
	Query   map[string]any    `json:"query_params,omitempty"`
	Headers map[string]any    `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty" swaggertype:"object"`
}

// Reader reads what recorded calls sent from the audit log.
type Reader struct{ DB *sql.DB }

// The time narrows the log to the few hours a record and its event are apart.
const sentQuery = `
SELECT a.parameters
  FROM call_records r JOIN audit_logs a ON a.id = r.event_id AND a.timestamp BETWEEN r.created_at - INTERVAL '1 day' AND r.created_at + INTERVAL '1 day'
 WHERE r.id::text = $1 AND r.kind = 'api' AND NOT r.arguments_not_kept AND a.parameters IS NOT NULL`

// Of is what a call sent, without its credentials: the values of its path are
// read with template, "" when it is not known. It is nil for a call that sent
// none, or whose arguments are not kept, or not any more.
func (s Reader) Of(ctx context.Context, id, template string) (*Values, error) {
	raw, args := []byte("{}"), map[string]any{}
	err := s.DB.QueryRowContext(ctx, sentQuery, id).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading what a call sent: %w", err)
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("reading what a call sent: %w", err)
	}
	return of(args, template), nil
}

// kept is what an example keeps: the values, the call they are of, and the path
// template of the operation it called when its request had a path.
type kept struct {
	Call     string  `json:"call"`
	Template string  `json:"template,omitempty"`
	Values   *Values `json:"values"`
}

// Keep is the path the example of a call has, and what it keeps. template is
// the one path fits, "" when none is known.
func (s Reader) Keep(ctx context.Context, id, path, template string) (published string, sent json.RawMessage, err error) {
	v, err := s.Of(ctx, id, template)
	if err != nil {
		return "", nil, err
	}
	if v == nil {
		v = &Values{}
	}
	out, err := json.Marshal(kept{Call: id, Template: template, Values: v})
	if err != nil {
		return "", nil, fmt.Errorf("keeping what a call sent: %w", err)
	}
	return v.published(path, template), out, nil
}

// published is path without its query, and none for a path that has something v
// leaves out, as a credential, or that does not fit the template.
func (v *Values) published(path, template string) string {
	path = pathtemplate.ReadAddress(path).Path
	values, fits := pathValues(template, path)
	if !fits {
		return ""
	}
	for name, value := range values {
		if shown, ok := v.Path[name]; !ok || shown != value && shown != unescaped(value) {
			return ""
		}
	}
	return path
}

// unescaped is a value as a path parameter gives it, read back out of a path.
func unescaped(value string) string {
	out, err := url.PathUnescape(value)
	if err != nil {
		return value
	}
	return out
}

// Kept reads what Keep made for the example of a call, whose operation has the
// path template now. It is nil for an example that keeps nothing, for one that
// another call replaced since, and for one of another operation.
func Kept(raw json.RawMessage, call, template string) *Values {
	var k kept
	if len(raw) == 0 || json.Unmarshal(raw, &k) != nil || k.Call != call || k.Values == nil {
		return nil
	}
	if k.Template != "" && k.Template != template {
		return nil
	}
	for name := range k.Values.Path {
		if !strings.Contains(template, "{"+name+"}") {
			return nil
		}
	}
	return k.Values.orNone()
}

func (v *Values) orNone() *Values {
	if len(v.Path) == 0 && len(v.Query) == 0 && len(v.Headers) == 0 && v.Body == nil {
		return nil
	}
	return v
}

// of is what the arguments of a call hold. A credential is left out with its
// name: the audit log keeps none, and what an older release kept passes the
// same rule here.
func of(args map[string]any, template string) *Values {
	args = audit.SanitizeParameters(args)
	path, _ := args["path"].(string)
	at := pathtemplate.ReadAddress(path)
	out := &Values{Path: map[string]string{}, Query: known(pathtemplate.QueryValues(at.Query)), Headers: known(args["headers"])}
	maps.Copy(out.Query, known(args["query_params"]))
	for name, v := range known(args["path_params"]) {
		out.Path[name] = fmt.Sprint(v)
	}
	if at.Path != "" && len(out.Path) == 0 {
		out.Path = shownInPath(template, at.Path)
	}
	if out.Body = withoutHidden(args["body"]); out.Body == hidden {
		out.Body = nil
	}
	return out.orNone()
}

// hidden stands in the audit log where a secret was.
const hidden = "[REDACTED]"

// known is a map without the values that were hidden.
func known(v any) map[string]any {
	m, _ := withoutHidden(v).(map[string]any)
	return m
}

func withoutHidden(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, inner := range v {
			if text, ok := inner.(string); ok && strings.Contains(text, hidden) {
				continue
			}
			out[name] = withoutHidden(inner)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, inner := range v {
			out[i] = withoutHidden(inner)
		}
		return out
	case string:
		if strings.Contains(v, hidden) {
			return hidden
		}
	}
	return v
}

// shownInPath is the values of a path by the rule of every other one: a
// credential is left out.
func shownInPath(template, path string) map[string]string {
	values, _ := pathValues(template, path)
	named := make(map[string]any, len(values))
	for name, v := range values {
		named[name] = v
	}
	out := map[string]string{}
	for name, v := range known(audit.SanitizeParameters(named)) {
		out[name] = fmt.Sprint(v)
	}
	return out
}

// pathValues are the values a path has where the template has a name, and
// whether it fits the template.
func pathValues(template, path string) (values map[string]string, fits bool) {
	names, parts := strings.Split(template, "/"), strings.Split(path, "/")
	if len(names) != len(parts) {
		return nil, false
	}
	values = map[string]string{}
	for i, n := range names {
		name, ok := strings.CutPrefix(n, "{")
		if !ok || !strings.HasSuffix(name, "}") {
			if n != parts[i] {
				return nil, false
			}
			continue
		}
		values[strings.TrimSuffix(name, "}")] = parts[i]
	}
	return values, true
}
