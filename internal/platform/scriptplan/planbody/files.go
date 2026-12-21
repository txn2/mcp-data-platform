package planbody

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptout"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/tooloutput"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// What a file's token is followed by, for each name writing it gives it.
const (
	tokenAsset    = "-asset"
	tokenResource = "-resource"
	tokenURI      = "-uri"
	tokenKey      = "-key"
)

// FileOf is a file the run would write, serialized as the run writes it.
func FileOf(req scriptrun.ExportRequest) (Effect, error) {
	data, ident, err := scriptrun.FormatOutput(req)
	if err != nil {
		return Effect{}, err
	}
	o := &Output{
		Name: req.Name, Format: req.Format, Destination: req.Destination, Key: req.Key, Library: req.Library, Index: req.Index,
		Tags: req.Tags, Metadata: req.Metadata, Document: req.Body != nil, Rows: req.RowCount(), Data: data, Identity: ident,
	}
	return Effect{Kind: kindOutput, Operation: req.Name, Connection: req.Destination.Name, Items: max(o.Rows, 1), Output: o}, nil
}

// RefreshOf is a publish_data payload the run would write.
func RefreshOf(req scriptrun.PublishRequest) (Effect, error) {
	data, err := scriptrun.FormatDataPayload(req.Name, req.Data)
	if err != nil {
		return Effect{}, err
	}
	o := &Output{
		Name: req.Name, Format: scriptrun.PublishFormat, Destination: script.PortalDestination(),
		Rows: scriptrun.PublishRowCount(req.Data), Data: data, Refresh: true,
	}
	return Effect{Kind: kindOutput, Operation: req.Name, Connection: o.Destination.Name, Items: max(o.Rows, 1), Output: o}, nil
}

// Export is the export that writes o's bytes as they were serialized.
func (o *Output) Export() scriptrun.ExportRequest {
	req := scriptrun.ExportRequest{
		Name: o.Name, Format: o.Format, Destination: o.Destination, Key: o.Key, Library: o.Library, Index: o.Index,
		Tags: o.Tags, Metadata: o.Metadata, Spooled: scriptout.Stored(o.Name, o.Format, o.Data, o.Rows, o.Identity),
	}
	if o.Document {
		// Its text is in Spooled; that it is a document is what is said here.
		req.Body = new(string)
	}
	return req
}

// Publish is the publish_data payload o holds.
func (o *Output) Publish() (scriptrun.PublishRequest, error) {
	var data any
	if err := Decode(o.Data, &data); err != nil {
		return scriptrun.PublishRequest{}, err
	}
	return scriptrun.PublishRequest{Name: o.Name, Data: data}, nil
}

// Names maps the token a script was handed for a file it had not yet written
// to what writing the file named it.
type Names map[string]string

// Written adds what writing o named it to the names later effects use.
func (n Names) Written(o *Output, res *scriptrun.ExportResult) {
	n[o.Token+tokenAsset] = res.AssetID
	n[o.Token+tokenResource] = res.ResourceID
	n[o.Token+tokenURI] = res.ResourceURI
	n[o.Token+tokenKey] = res.Key
}

// Record is what a run says of a file it wrote from a plan.
func (o *Output) Record(res *scriptrun.ExportResult) scriptrun.ExportRecord {
	return scriptrun.ExportRecord{
		Name: o.Name, Destination: o.Destination.Name, Format: o.Format, RowCount: o.Rows, Document: o.Document, Refresh: o.Refresh,
		Bytes: res.Bytes, AssetID: res.AssetID, AssetVersion: res.AssetVersion, Bucket: res.Bucket, Key: res.Key,
		ResourceID: res.ResourceID, ResourceRef: res.ResourceRef, ResourceURI: res.ResourceURI, ResourceVersion: res.ResourceVersion,
		Scope: res.Scope, ScopeID: res.ScopeID, TableChanges: res.TableChanges,
	}
}

// Arguments are a recorded call's, with the real names of the files written
// before it. A tool's keep every value as the script wrote it; a statement's
// are read, since its values are bound.
func (e *Effect) Arguments(n Names) (map[string]any, error) {
	raw := n.In(e.Args)
	if e.Kind == KindDatabase {
		var args map[string]any
		if err := Decode(raw, &args); err != nil {
			return nil, err
		}
		bound, _ := plain(args).(map[string]any)
		return bound, nil
	}
	var fields map[string]json.RawMessage
	if err := Decode(raw, &fields); err != nil {
		return nil, err
	}
	args := make(map[string]any, len(fields))
	for k, v := range fields {
		args[k] = v
	}
	return args, nil
}

// plain reads each number as a script's own: a whole one as an integer, any
// other as a float.
func plain(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		for k, e := range t {
			t[k] = plain(e)
		}
	case []any:
		for i, e := range t {
			t[i] = plain(e)
		}
	}
	return v
}

// Wrote is the file a tool that writes one of its own reports in its answer
// to e.
func (e *Effect) Wrote(args, answer map[string]any) (script.RunOutput, bool) {
	return tooloutput.Of(e.Tool, args, answer)
}

// In puts the real names into one effect's arguments.
func (n Names) In(raw []byte) []byte {
	for token, name := range n {
		if !bytes.Contains(raw, []byte(token)) {
			continue
		}
		quoted, err := json.Marshal(name)
		if err != nil {
			continue
		}
		raw = bytes.ReplaceAll(raw, []byte(token), quoted[1:len(quoted)-1])
	}
	return raw
}

// InValue puts the real names into a value, by way of its JSON.
func InValue[T any](n Names, v *T) (*T, error) {
	if v == nil || len(n) == 0 {
		return v, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding what the plan saves: %w", err)
	}
	out := new(T)
	if err := Decode(n.In(raw), out); err != nil {
		return nil, err
	}
	return out, nil
}
